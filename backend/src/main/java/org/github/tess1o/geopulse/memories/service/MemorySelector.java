package org.github.tess1o.geopulse.memories.service;

import org.github.tess1o.geopulse.memories.model.HiddenMemoryEntity;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryKind;
import org.github.tess1o.geopulse.memories.model.dto.MemoryActionDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryBadgeDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryCardDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryCardDto.MemorySubject;
import org.github.tess1o.geopulse.memories.model.dto.MemoryCardDto.MemoryType;
import org.github.tess1o.geopulse.memories.model.dto.MemoryFactsDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryHideTargetDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryNoteDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryPhotoWindowDto;
import org.github.tess1o.geopulse.memories.service.MemoryCandidate.Kind;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.EnumMap;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;

/**
 * Clusters candidates that describe the same event, applies the user's hide rules to whole clusters, ranks them and
 * picks at most {@link #MAX_CARDS} (section 7 of docs/design/memory-inbox.md). Pure: no database, no clock.
 */
final class MemorySelector {

    static final int MAX_CARDS = 5;
    static final Duration MAX_EVENT_SPAN = Duration.ofDays(31);
    static final Duration LEAD_CITY_VISIT = Duration.ofHours(4);

    /** Headline precedence: the earlier kind names the card. */
    private static final List<Kind> HEADLINE_ORDER = List.of(Kind.NAMED_TRIP, Kind.LABEL, Kind.JOURNEY,
            Kind.CITY_VISIT, Kind.LONG_TRIP, Kind.NOTE, Kind.FIRST_COUNTRY, Kind.FIRST_CITY, Kind.REDISCOVER, Kind.WEEK);

    private MemorySelector() {
    }

    /** Cards chosen, and how many clusters the hide rules filtered out. */
    record Selection(List<MemoryCardDto> cards, int hiddenCount) {
    }

    static final class Cluster {
        final List<MemoryCandidate> parts = new ArrayList<>();
        MemoryCandidate head;

        Cluster(MemoryCandidate first) {
            add(first);
        }

        void add(MemoryCandidate candidate) {
            parts.add(candidate);
            if (head == null || HEADLINE_ORDER.indexOf(candidate.kind) < HEADLINE_ORDER.indexOf(head.kind)) {
                head = candidate;
            }
        }

        /** The part that matched the edition and dates the card: the head if it did. */
        MemoryCandidate driver() {
            if (head.qualifies) {
                return head;
            }
            return parts.stream().filter(part -> part.qualifies)
                    .min(Comparator.comparingInt(part -> HEADLINE_ORDER.indexOf(part.kind))).orElse(null);
        }

        boolean contains(MemoryCandidate candidate) {
            return absorbs() && head.contains(candidate.start);
        }

        /** A named trip or label longer than a month is a period of life, not an event: it takes nothing in. */
        boolean absorbs() {
            return !(head.kind == Kind.NAMED_TRIP || head.kind == Kind.LABEL) || span() <= MAX_EVENT_SPAN.toSeconds();
        }

        long span() {
            return Duration.between(head.start, head.end).toSeconds();
        }
    }

    static Selection select(List<MemoryCandidate> candidates, List<HiddenMemoryEntity> rules, ZoneId profileZone) {
        List<Cluster> clusters = cluster(candidates).stream().filter(cluster -> cluster.driver() != null).toList();
        List<Cluster> visible = new ArrayList<>();
        int hidden = 0;
        for (Cluster cluster : clusters) {
            if (rules.stream().anyMatch(rule -> hides(rule, cluster))) {
                hidden++;
            } else {
                visible.add(cluster);
            }
        }
        List<MemoryCardDto> cards = new ArrayList<>();
        Set<String> headlines = new HashSet<>();
        boolean rediscover = false;
        for (Cluster cluster : visible.stream().sorted(MemorySelector::compare).toList()) {
            boolean isRediscover = cluster.head.kind == Kind.REDISCOVER;
            if (cards.size() == MAX_CARDS || (isRediscover && rediscover)
                    || (cluster.head.headline != null && !headlines.add(cluster.head.headline))) {
                continue;
            }
            rediscover |= isRediscover;
            cards.add(card(cluster, profileZone));
        }
        return new Selection(cards, hidden);
    }

    /**
     * Named trips with their labels first, then each journey with the named trip or label it overlaps most, then the
     * rest with the shortest cluster containing them; nothing chains further.
     */
    static List<Cluster> cluster(List<MemoryCandidate> candidates) {
        List<Cluster> clusters = new ArrayList<>();
        Map<Long, Cluster> byLabel = new java.util.HashMap<>();
        for (MemoryCandidate trip : ofKind(candidates, Kind.NAMED_TRIP)) {
            Cluster cluster = new Cluster(trip);
            clusters.add(cluster);
            if (trip.labelId != null) {
                byLabel.put(trip.labelId, cluster);
            }
        }
        for (MemoryCandidate label : ofKind(candidates, Kind.LABEL)) {
            Cluster linked = byLabel.get(label.id);
            if (linked != null) {
                linked.add(label);
            } else {
                clusters.add(new Cluster(label));
            }
        }
        List<Cluster> named = List.copyOf(clusters);
        for (MemoryCandidate journey : ofKind(candidates, Kind.JOURNEY)) {
            named.stream()
                    .filter(cluster -> cluster.absorbs() && overlapSeconds(cluster.head, journey) > 0)
                    .max(Comparator.comparingLong((Cluster cluster) -> overlapSeconds(cluster.head, journey))
                            .thenComparing(cluster -> cluster.head.start, Comparator.reverseOrder())
                            .thenComparing(cluster -> cluster.head.id, Comparator.reverseOrder()))
                    .ifPresentOrElse(cluster -> cluster.add(journey), () -> clusters.add(new Cluster(journey)));
        }
        for (Kind kind : List.of(Kind.CITY_VISIT, Kind.LONG_TRIP, Kind.NOTE, Kind.FIRST_COUNTRY, Kind.FIRST_CITY,
                Kind.REDISCOVER)) {
            for (MemoryCandidate candidate : ofKind(candidates, kind)) {
                Cluster container = kind == Kind.REDISCOVER ? null : clusters.stream()
                        .filter(cluster -> cluster.contains(candidate))
                        .min(Comparator.comparingLong(Cluster::span)
                                .thenComparing(cluster -> cluster.head.start)
                                .thenComparing(cluster -> HEADLINE_ORDER.indexOf(cluster.head.kind))
                                .thenComparing(cluster -> cluster.head.id))
                        .orElse(null);
                if (container != null) {
                    container.add(candidate);
                } else if (candidate.qualifies) {
                    clusters.add(new Cluster(candidate));
                }
            }
        }
        return clusters;
    }

    /** Whether a rule hides any part of the cluster: what it names, where it was, or when. */
    static boolean hides(HiddenMemoryEntity rule, Cluster cluster) {
        HiddenMemoryKind kind = rule.getKind();
        return cluster.parts.stream().anyMatch(part -> switch (kind) {
            case MEMORY -> rule.getSubjectKey().equals(part.memoryKey);
            case EVENT -> part.eventTarget != null && part.localStart != null
                    && part.eventTarget.equals(eventTarget(rule.getSubjectKey()))
                    && !part.localStart.isAfter(rule.getDateTo()) && !part.localEnd.isBefore(rule.getDateFrom());
            case PLACE, CITY, COUNTRY -> part.locations.containsKey(rule.getSubjectKey());
            case DATES -> part.qualifies && part.localStart != null && part.kind != Kind.REDISCOVER
                    && !part.localStart.isAfter(rule.getDateTo()) && !part.localEnd.isBefore(rule.getDateFrom());
        });
    }

    private static String eventTarget(String subjectKey) {
        int at = subjectKey.lastIndexOf('@');
        return at < 0 ? subjectKey : subjectKey.substring(0, at);
    }

    /** Best tier of any part first, then events starting in the week, their weight, their date and their key. */
    private static int compare(Cluster first, Cluster second) {
        return Comparator.comparingInt(MemorySelector::tier)
                .thenComparing(cluster -> !cluster.driver().startsInWeek)
                .thenComparing(cluster -> -weight(cluster).weight)
                .thenComparing(cluster -> -weight(cluster).secondaryWeight)
                .thenComparing(cluster -> cluster.driver().localStart, Comparator.nullsLast(Comparator.naturalOrder()))
                .thenComparing(MemorySelector::key)
                .compare(first, second);
    }

    private static int tier(Cluster cluster) {
        return cluster.parts.stream().mapToInt(part -> switch (part.kind) {
            case NAMED_TRIP, LABEL, NOTE -> 1;
            case FIRST_COUNTRY -> 2;
            case JOURNEY -> 3;
            case FIRST_CITY -> 4;
            case CITY_VISIT, LONG_TRIP -> 5;
            case REDISCOVER, WEEK -> 6;
        }).min().orElse(6);
    }

    /** The part whose facts describe the cluster: its journey when it has one, else its head. */
    private static MemoryCandidate weight(Cluster cluster) {
        return cluster.parts.stream().filter(part -> part.kind == Kind.JOURNEY).findFirst().orElse(cluster.head);
    }

    /** The card of a memory that takes no part in clustering and ranking. */
    static MemoryCardDto card(MemoryCandidate candidate, ZoneId profileZone) {
        return card(new Cluster(candidate), profileZone);
    }

    private static MemoryCardDto card(Cluster cluster, ZoneId profileZone) {
        MemoryCandidate head = cluster.head;
        MemoryCandidate driver = cluster.driver();
        MemoryCandidate dated = head.localStart != null ? head : driver;
        MemoryCandidate described = weight(cluster);
        MemoryNoteDto note = cluster.parts.stream().filter(part -> part.kind == Kind.NOTE)
                .max(Comparator.comparing((MemoryCandidate part) -> part.start).thenComparing(part -> part.id))
                .map(part -> new MemoryNoteDto(part.id, part.noteTitle, part.noteSnippet)).orElse(null);
        List<MemoryBadgeDto> badges = cluster.parts.stream()
                .filter(part -> !part.equals(head) && (part.kind == Kind.FIRST_COUNTRY || part.kind == Kind.FIRST_CITY))
                .map(part -> new MemoryBadgeDto(part.kind == Kind.FIRST_COUNTRY
                        ? MemoryBadgeDto.Type.FIRST_COUNTRY : MemoryBadgeDto.Type.FIRST_CITY, part.headline))
                .toList();
        return new MemoryCardDto(key(cluster), type(head, driver), subject(head),
                driver.yearsAgo, driver.startsInWeek, dated.localStart, dated.localEnd,
                dated.zone == null ? profileZone.getId() : dated.zone.getId(), dated.zoneFallback, head.headline,
                head.addressLine, lead(cluster), facts(head, described), note, badges.isEmpty() ? null : badges, photoWindow(head),
                action(head, profileZone), hideTargets(cluster));
    }

    private static MemoryType type(MemoryCandidate head, MemoryCandidate driver) {
        MemoryCandidate by = head.qualifies ? head : driver;
        return switch (by.kind) {
            case NAMED_TRIP, LABEL -> MemoryType.ANNIVERSARY;
            case FIRST_COUNTRY, FIRST_CITY -> MemoryType.FIRST_VISIT;
            case REDISCOVER -> MemoryType.REDISCOVER;
            default -> MemoryType.PAST_WEEK;
        };
    }

    private static MemorySubject subject(MemoryCandidate head) {
        return switch (head.kind) {
            case REDISCOVER -> MemorySubject.PLACE;
            case CITY_VISIT -> head.city == null ? MemorySubject.PLACE_VISIT : MemorySubject.CITY_VISIT;
            default -> MemorySubject.valueOf(head.kind.name());
        };
    }

    private static MemoryFactsDto facts(MemoryCandidate head, MemoryCandidate described) {
        Integer distanceKm = described.distanceMeters > 0 ? Math.toIntExact(Math.round(described.distanceMeters / 1000.0)) : null;
        Long minutes = described.durationSeconds > 0 ? described.durationSeconds / 60 : null;
        Integer fromHomeKm = described.distanceFromHomeMeters == null ? null
                : Math.toIntExact(Math.round(described.distanceFromHomeMeters / 1000.0));
        List<String> places = described.places.isEmpty() ? null : described.places;
        return new MemoryFactsDto(described.nights, described.nights == null ? null : described.nightsAtLeast,
                distanceKm, fromHomeKm, places, described.movementType, minutes, head.visitDays, head.firstVisit,
                head.lastVisit, head.city, head.country, head.placeCount, head.longestVisit);
    }

    /**
     * Whether a cluster has enough of a story to be the large first card: something the user named or wrote, a
     * first visit, a journey with a night away, a whole week, or a city visit with {@link #LEAD_CITY_VISIT} not at
     * routine places.
     * A place to rediscover or a lone long trip never is.
     */
    static boolean lead(Cluster cluster) {
        if (cluster.head.kind == Kind.REDISCOVER) {
            return false;
        }
        return cluster.parts.stream().anyMatch(part -> switch (part.kind) {
            case NAMED_TRIP, LABEL, NOTE, FIRST_COUNTRY, FIRST_CITY, WEEK -> true;
            case JOURNEY -> part.nights != null && part.nights > 0;
            case CITY_VISIT -> part.notRoutineSeconds >= LEAD_CITY_VISIT.toSeconds();
            default -> false;
        });
    }

    private static MemoryPhotoWindowDto photoWindow(MemoryCandidate head) {
        if (head.kind == Kind.REDISCOVER) {
            return null;
        }
        if (head.end.isAfter(head.start)) {
            return new MemoryPhotoWindowDto(head.start, head.end);
        }
        ZoneId zone = head.zone == null ? ZoneId.of("UTC") : head.zone;
        Instant dayStart = head.localStart.atStartOfDay(zone).toInstant();
        return new MemoryPhotoWindowDto(dayStart, head.localStart.plusDays(1).atStartOfDay(zone).toInstant());
    }

    private static MemoryActionDto action(MemoryCandidate head, ZoneId profileZone) {
        return switch (head.kind) {
            case NAMED_TRIP -> MemoryActionDto.trip(head.id);
            case REDISCOVER -> MemoryActionDto.place(head.placeType, head.placeId);
            default -> {
                LocalDate start = head.start.atZone(profileZone).toLocalDate();
                LocalDate end = head.lastInstant().atZone(profileZone).toLocalDate();
                boolean stay = head.kind == Kind.JOURNEY || head.kind == Kind.CITY_VISIT
                        || head.kind == Kind.FIRST_COUNTRY || head.kind == Kind.FIRST_CITY;
                yield MemoryActionDto.timeline(start, end, stay ? head.focusTime : null);
            }
        };
    }

    private static List<MemoryHideTargetDto> hideTargets(Cluster cluster) {
        MemoryCandidate head = cluster.head;
        List<MemoryHideTargetDto> targets = new ArrayList<>();
        MemoryCandidate inferred = head.kind.inferred() ? head
                : cluster.parts.stream().filter(part -> part.kind.inferred() && part.localStart != null)
                .findFirst().orElse(null);
        if (head.memoryKey != null) {
            String label = head.kind == Kind.WEEK ? head.localStart + "/" + head.localEnd : head.headline;
            targets.add(new MemoryHideTargetDto(HiddenMemoryKind.MEMORY, head.memoryKey, label, null, null));
        } else if (inferred != null && inferred.eventTarget != null) {
            String range = inferred.localStart + "/" + inferred.localEnd;
            targets.add(new MemoryHideTargetDto(HiddenMemoryKind.EVENT, inferred.eventTarget + "@" + range,
                    head.headline, inferred.localStart, inferred.localEnd));
        }
        MemoryCandidate located = !head.locations.isEmpty() ? head : inferred;
        if (located != null) {
            Map<HiddenMemoryKind, Boolean> seen = new EnumMap<>(HiddenMemoryKind.class);
            located.locations.forEach((key, label) -> {
                HiddenMemoryKind kind = key.startsWith("city:") ? HiddenMemoryKind.CITY
                        : key.startsWith("country:") ? HiddenMemoryKind.COUNTRY : HiddenMemoryKind.PLACE;
                if (seen.put(kind, true) == null && label != null) {
                    targets.add(new MemoryHideTargetDto(kind, key, label, null, null));
                }
            });
        }
        MemoryCandidate dated = head.localStart != null ? head : cluster.driver();
        if (head.kind != Kind.REDISCOVER && head.kind != Kind.FIRST_COUNTRY && head.kind != Kind.FIRST_CITY
                && dated.localStart != null) {
            String range = dated.localStart + "/" + dated.localEnd;
            targets.add(new MemoryHideTargetDto(HiddenMemoryKind.DATES, "dates:" + range, range, dated.localStart,
                    dated.localEnd));
        }
        return targets;
    }

    private static String key(Cluster cluster) {
        MemoryCandidate head = cluster.head;
        if (head.memoryKey != null) {
            return head.memoryKey;
        }
        MemoryCandidate dated = head.localStart != null ? head : cluster.driver();
        String target = head.eventTarget != null ? head.eventTarget : head.kind.name().toLowerCase(Locale.ROOT);
        return target + "@" + dated.localStart + "/" + dated.localEnd;
    }

    private static long overlapSeconds(MemoryCandidate first, MemoryCandidate second) {
        Instant start = first.start.isAfter(second.start) ? first.start : second.start;
        Instant end = first.end.isBefore(second.end) ? first.end : second.end;
        return end.isAfter(start) ? Duration.between(start, end).toSeconds() : 0;
    }

    private static List<MemoryCandidate> ofKind(List<MemoryCandidate> candidates, Kind kind) {
        return candidates.stream().filter(candidate -> candidate.kind == kind)
                .sorted(Comparator.comparing((MemoryCandidate candidate) -> candidate.start)
                        .thenComparingLong(candidate -> candidate.id))
                .toList();
    }
}
