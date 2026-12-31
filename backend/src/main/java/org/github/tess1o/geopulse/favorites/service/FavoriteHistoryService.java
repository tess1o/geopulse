package org.github.tess1o.geopulse.favorites.service;

import org.github.tess1o.geopulse.streaming.service.TimelineUserLock;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.enterprise.event.Event;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.favorites.mapper.FavoriteLocationMapper;
import org.github.tess1o.geopulse.favorites.model.AreaGeometry;
import org.github.tess1o.geopulse.favorites.model.FavoriteHistoryDto;
import org.github.tess1o.geopulse.favorites.model.FavoriteLocationType;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.favorites.model.SplitFavoriteDto;
import org.github.tess1o.geopulse.favorites.repository.FavoriteHistoryRepository;
import org.github.tess1o.geopulse.favorites.repository.FavoritesRepository;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.streaming.events.FavoriteDeletedEvent;
import org.github.tess1o.geopulse.streaming.repository.TimelineRebuildRequestRepository;
import org.github.tess1o.geopulse.streaming.service.StreamingTimelineGenerationService;
import org.locationtech.jts.geom.Geometry;

import java.time.Instant;
import java.util.ArrayList;
import java.util.Collection;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Set;
import java.util.UUID;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.FAVORITE_ACCESS_DENIED;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.FAVORITE_HISTORY_CHANGED;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.FAVORITE_NOT_FOUND;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.FAVORITE_PERIOD_CONFLICT;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.FAVORITE_PERIOD_INVALID;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_FAVORITE;

/**
 * The history of a place: its favorite versions over time, whose periods never overlap.
 * <p>
 * Every change of a history locks it and checks the revision the caller's copy came from, so two edits never apply
 * on top of each other unnoticed. Each change records, in its own transaction, from when the timeline needs
 * regenerating: a version names the stays that start in its period, so only the timeline from the earliest changed
 * date on is out of date. Removing a version is the exception: a timeline correction may have chosen it for any stay,
 * so the timeline is regenerated from the earliest stay or correction that refers to it.
 */
@ApplicationScoped
@Slf4j
public class FavoriteHistoryService {

    private static final Instant EPOCH = StreamingTimelineGenerationService.DEFAULT_START_DATE;

    private final FavoritesRepository favorites;
    private final FavoriteHistoryRepository histories;
    private final FavoriteLocationMapper mapper;
    private final TimelineRebuildRequestRepository rebuildRequests;
    private final Event<FavoriteDeletedEvent> favoriteDeleted;
    private final EntityManager entityManager;
    private final TimelineUserLock timelineLock;

    @Inject
    public FavoriteHistoryService(FavoritesRepository favorites, FavoriteHistoryRepository histories,
                                  FavoriteLocationMapper mapper, TimelineRebuildRequestRepository rebuildRequests,
                                  Event<FavoriteDeletedEvent> favoriteDeleted, EntityManager entityManager,
                                  TimelineUserLock timelineLock) {
        this.favorites = favorites;
        this.histories = histories;
        this.mapper = mapper;
        this.rebuildRequests = rebuildRequests;
        this.favoriteDeleted = favoriteDeleted;
        this.entityManager = entityManager;
        this.timelineLock = timelineLock;
    }

    // --- Reading

    public FavoriteHistoryDto history(UUID userId, UUID historyId) {
        List<FavoriteHistoryDto> found = histories(userId, List.of(historyId));
        if (found.getFirst().versions().isEmpty()) {
            throw new GeoPulseException(FAVORITE_NOT_FOUND, "Favorite history not found");
        }
        return found.getFirst();
    }

    /** The given histories, in their order; one that no longer exists comes back without versions. */
    public List<FavoriteHistoryDto> histories(UUID userId, Collection<UUID> historyIds) {
        Map<UUID, List<FavoritesEntity>> versions = new HashMap<>();
        Map<UUID, Long> revisions = new HashMap<>();
        for (var row : favorites.findWithRevisions(userId, historyIds)) {
            versions.computeIfAbsent(row.version().getHistoryId(), id -> new ArrayList<>()).add(row.version());
            revisions.put(row.version().getHistoryId(), row.revision());
        }
        Instant now = Instant.now();
        List<FavoriteHistoryDto> result = new ArrayList<>();
        for (UUID historyId : historyIds) {
            result.add(mapper.toHistoryDto(historyId, revisions.getOrDefault(historyId, 0L),
                    versions.getOrDefault(historyId, List.of()), now));
        }
        return result;
    }

    // --- Locking

    /** The user's favorite. */
    public FavoritesEntity version(UUID userId, long favoriteId) {
        FavoritesEntity favorite = favorites.findById(favoriteId);
        if (favorite == null) {
            throw new GeoPulseException(FAVORITE_NOT_FOUND, "Favorite not found");
        }
        if (!favorite.getUser().getId().equals(userId)) {
            throw new GeoPulseException(FAVORITE_ACCESS_DENIED, "Not authorized to change this favorite");
        }
        return favorite;
    }

    /**
     * The user's favorite, its history locked at the expected revision (see {@link #lock(UUID, Map)}), as it is now.
     *
     * @param expectedRevision null for a writer with no copy of its own to check
     */
    public FavoritesEntity lockedVersion(UUID userId, long favoriteId, Long expectedRevision) {
        FavoritesEntity version = version(userId, favoriteId);
        lockVersions(userId, Map.of(), List.of(version), expectedRevision);
        return version;
    }

    /**
     * Locks the histories of the versions, and any other expected ones, then reloads the versions: they were read
     * before the lock, so another edit may have changed them while this one waited, and saving the stale copy would
     * undo that edit.
     *
     * @param expected  the expected revision of histories (see {@link #lock(UUID, Map)})
     * @param otherwise the revision expected of the versions' histories missing from {@code expected}
     */
    public void lockVersions(UUID userId, Map<UUID, Long> expected, Collection<FavoritesEntity> versions,
                             Long otherwise) {
        Map<UUID, Long> all = new HashMap<>(expected);
        versions.forEach(version -> all.putIfAbsent(version.getHistoryId(), otherwise));
        lock(userId, all);
        versions.forEach(entityManager::refresh);
    }

    /**
     * Locks the histories for the rest of the transaction and checks each is still at the revision expected.
     *
     * @param expected the expected revision of each history; null for a writer with no copy of its own to check
     */
    public void lock(UUID userId, Map<UUID, Long> expected) {
        Map<UUID, Long> actual = histories.lock(userId, expected.keySet());
        for (Map.Entry<UUID, Long> entry : expected.entrySet()) {
            Long revision = actual.get(entry.getKey());
            if (revision == null) {
                throw new GeoPulseException(FAVORITE_NOT_FOUND, "Favorite history not found");
            }
            if (entry.getValue() != null && !entry.getValue().equals(revision)) {
                throw new GeoPulseException(FAVORITE_HISTORY_CHANGED,
                        "This place's history was changed since it was loaded. Review the current history and try again.",
                        Map.of("historyId", entry.getKey().toString(), "expectedRevision", entry.getValue(),
                                "revision", revision));
            }
        }
    }

    /**
     * Ends an edit of the histories: refuses periods that overlap, records the edit in each history's revision and
     * the timeline period to regenerate.
     */
    public FavoriteChange finish(UUID userId, Set<UUID> historyIds, Instant rebuildFrom, Long favoriteId) {
        entityManager.flush();
        for (UUID historyId : historyIds) {
            checkPeriods(favorites.findByHistoryId(userId, historyId));
        }
        histories.bumpRevisions(historyIds);
        if (rebuildFrom != null) {
            rebuildRequests.request(userId, rebuildFrom);
        }
        return new FavoriteChange(rebuildFrom, historyIds, favoriteId);
    }

    // --- Changes
    //
    // Each change is a public method that locks the history, checks the caller's revision, applies the change and
    // finishes the edit, and an apply method doing the change alone, for a batch that locks and finishes once.

    /**
     * Ends an edit made of applied changes: see {@link #finish(UUID, Set, Instant, Long)}.
     */
    public FavoriteChange finish(UUID userId, FavoriteChange change) {
        return finish(userId, change.historyIds(), change.rebuildFrom(), change.favoriteId());
    }

    /**
     * Sets the period one version applies to. Its neighbours keep theirs; use final-state PERIOD batch operations
     * to change shared dates together.
     */
    @Transactional
    public FavoriteChange setPeriod(UUID userId, long favoriteId, Instant from, Instant until, long expectedRevision) {
        FavoritesEntity version = lockedVersion(userId, favoriteId, expectedRevision);
        return finish(userId, applyPeriod(userId, version, from, until));
    }

    public FavoriteChange applyPeriod(UUID userId, FavoritesEntity version, Instant from, Instant until) {
        requireOrdered(from, until);
        Instant changedFrom = null;
        if (!Objects.equals(from, version.getValidFrom())) {
            changedFrom = FavoriteChange.earliest(orEpoch(from), orEpoch(version.getValidFrom()));
        }
        if (!Objects.equals(until, version.getValidUntil())) {
            changedFrom = FavoriteChange.earliest(changedFrom, FavoriteChange.earliest(until, version.getValidUntil()));
        }
        version.setValidFrom(from);
        version.setValidUntil(until);
        log.info("User {} set the period of favorite {} to {}..{}", userId, version.getId(), from, until);
        return new FavoriteChange(changedFrom, Set.of(version.getHistoryId()), version.getId());
    }

    /**
     * Changes a place from a date on: the version keeps applying before the date, a new version with the given details
     * applies from then until the end of its period.
     */
    @Transactional
    public FavoriteChange split(UUID userId, long favoriteId, SplitFavoriteDto change) {
        FavoritesEntity version = lockedVersion(userId, favoriteId, change.getExpectedRevision());
        return finish(userId, applySplit(userId, version, change));
    }

    public FavoriteChange applySplit(UUID userId, FavoritesEntity version, SplitFavoriteDto change) {
        Instant at = change.getEffectiveFrom();
        requireInside(version, at);
        FavoritesEntity next = FavoritesEntity.builder()
                .user(version.getUser())
                .type(version.getType())
                .geometry(geometry(version, change.getLatitude(), change.getLongitude(), change.getGeometry()))
                .name(change.getName().trim())
                .city(change.getCity() != null ? change.getCity() : version.getCity())
                .country(change.getCountry() != null ? change.getCountry() : version.getCountry())
                .validFrom(at)
                .validUntil(version.getValidUntil())
                .historyId(version.getHistoryId())
                .build();
        version.setValidUntil(at);
        favorites.persist(next);
        log.info("User {} changed favorite {} from {} on: new version {}", userId, version.getId(), at, next.getId());
        return new FavoriteChange(at, Set.of(version.getHistoryId()), next.getId());
    }

    /**
     * Applies an ended version again by creating a copy in unoccupied time, up to the next version.
     */
    @Transactional
    public FavoriteChange resume(UUID userId, long favoriteId, Instant at, long expectedRevision) {
        FavoritesEntity version = lockedVersion(userId, favoriteId, expectedRevision);
        return finish(userId, applyResume(userId, version, at));
    }

    public FavoriteChange applyResume(UUID userId, FavoritesEntity version, Instant at) {
        Instant end = version.getValidUntil();
        if (end == null) {
            throw invalid("NOT_ENDED", "'" + version.getName() + "' has not ended", version);
        }
        if (at.isBefore(end)) {
            throw invalid("BEFORE_END", "'" + version.getName() + "' still applies then; choose a date from its end on",
                    version);
        }
        List<FavoritesEntity> versions = favorites.findByHistoryId(userId, version.getHistoryId());
        FavoritesEntity active = versions.stream().filter(other -> appliesAt(other, at)).findFirst().orElse(null);
        if (active != null) {
            throw conflict("LATER_VERSION", "'" + active.getName() + "' applies then", version, active);
        }
        Instant nextStart = versions.stream()
                .map(FavoritesEntity::getValidFrom)
                .filter(from -> from != null && from.isAfter(at))
                .min(Instant::compareTo).orElse(null);
        FavoritesEntity copy = FavoritesEntity.builder()
                .user(version.getUser())
                .type(version.getType())
                .geometry(version.getGeometry().copy())
                .name(version.getName())
                .city(version.getCity())
                .country(version.getCountry())
                .validFrom(at)
                .validUntil(nextStart)
                .historyId(version.getHistoryId())
                .build();
        favorites.persist(copy);
        log.info("User {} resumed favorite {} from {} as version {}", userId, version.getId(), at, copy.getId());
        return new FavoriteChange(at, Set.of(version.getHistoryId()), copy.getId());
    }

    /**
     * Undoes the change to a version: removes it, and the version it took over from applies over its period instead.
     * Later versions are kept.
     */
    @Transactional
    public FavoriteChange undoChange(UUID userId, long favoriteId, long expectedRevision) {
        FavoritesEntity version = lockedVersion(userId, favoriteId, expectedRevision);
        return finish(userId, applyUndoChange(userId, version));
    }

    public FavoriteChange applyUndoChange(UUID userId, FavoritesEntity version) {
        FavoritesEntity predecessor = predecessor(userId, version);
        if (predecessor == null) {
            throw invalid("NO_PREVIOUS_VERSION", "'" + version.getName()
                    + "' does not take over from another version, so there is no change to undo", version);
        }
        Instant until = version.getValidUntil();
        Instant rebuildFrom = removalRebuildFrom(userId, version);
        remove(userId, version);
        entityManager.flush();
        predecessor.setValidUntil(until);
        log.info("User {} undid the change to favorite {}; {} applies again until {}", userId, version.getId(),
                predecessor.getId(), until);
        return new FavoriteChange(rebuildFrom, Set.of(predecessor.getHistoryId()), predecessor.getId());
    }

    /**
     * Deletes a version. The versions around it keep their periods: its period is then named by no favorite.
     *
     * @param expectedRevision null for a caller with no copy of the history to check
     */
    @Transactional
    public FavoriteChange delete(UUID userId, long favoriteId, Long expectedRevision) {
        FavoritesEntity version = lockedVersion(userId, favoriteId, expectedRevision);
        return finish(userId, applyDelete(userId, version));
    }

    public FavoriteChange applyDelete(UUID userId, FavoritesEntity version) {
        UUID historyId = version.getHistoryId();
        Instant rebuildFrom = removalRebuildFrom(userId, version);
        remove(userId, version);
        log.info("User {} deleted favorite {} ('{}')", userId, version.getId(), version.getName());
        return new FavoriteChange(rebuildFrom, Set.of(historyId), null);
    }

    // --- Imports

    /**
     * Starts importing favorites for the user. An import can add versions to a place the user already has, or complete
     * the details of one of its versions, so it takes part in edits like any other writer: it holds all the user's
     * histories until its transaction ends, as it cannot know beforehand which ones it changes, and every history it
     * changed gets a new revision when it {@link FavoriteImport#finish finishes}.
     */
    public FavoriteImport startImport(UUID userId) {
        histories.lockAll(userId);
        return new FavoriteImport(userId);
    }

    /** One import of favorites; see {@link #startImport}. */
    public final class FavoriteImport {

        private final UUID userId;
        /** Exported history id to the history its versions were imported into. */
        private final Map<UUID, UUID> imported = new HashMap<>();
        private final Set<UUID> changed = new HashSet<>();

        private FavoriteImport(UUID userId) {
            this.userId = userId;
        }

        /**
         * Puts a new imported favorite into the history its exported fellow versions were imported into, when its
         * period fits there. Otherwise, as for an export without histories, it starts a history of its own.
         *
         * @param exportedHistoryId the favorite's history in the export; null for an export without histories
         */
        public void place(FavoritesEntity favorite, UUID exportedHistoryId) {
            UUID target = exportedHistoryId == null ? null : imported.get(exportedHistoryId);
            if (target == null) {
                return;
            }
            boolean fits = favorites.findByHistoryId(userId, target).stream()
                    .noneMatch(version -> overlap(version.getValidFrom(), version.getValidUntil(),
                            favorite.getValidFrom(), favorite.getValidUntil()));
            if (fits) {
                favorite.setHistoryId(target);
                changed.add(target);
            } else {
                log.warn("Imported favorite '{}' overlaps another version of its place; kept as a separate favorite",
                        favorite.getName());
            }
        }

        /**
         * Records the history an imported favorite, new or found already saved, is in, for the other versions of its
         * exported history.
         */
        public void record(FavoritesEntity favorite, UUID exportedHistoryId) {
            if (exportedHistoryId != null) {
                imported.putIfAbsent(exportedHistoryId, favorite.getHistoryId());
            }
        }

        /** Records that the import changed the details of a saved version. */
        public void changed(FavoritesEntity version) {
            changed.add(version.getHistoryId());
        }

        /** Ends the import: checks the periods of the histories it changed and gives each a new revision. */
        public void finish() {
            if (!changed.isEmpty()) {
                FavoriteHistoryService.this.finish(userId, changed, null, null);
            }
        }
    }

    private static boolean overlap(Instant from, Instant until, Instant otherFrom, Instant otherUntil) {
        return (until == null || otherFrom == null || otherFrom.isBefore(until))
                && (otherUntil == null || from == null || from.isBefore(otherUntil));
    }

    // --- Helpers

    /**
     * Removes a version and the stays named after it, which the rebuild recreates.
     */
    private void remove(UUID userId, FavoritesEntity version) {
        favorites.delete(version);
        favoriteDeleted.fire(FavoriteDeletedEvent.builder()
                .favoriteId(version.getId())
                .userId(userId)
                .favoriteName(version.getName())
                .favoriteType(version.getType())
                .geometry(version.getGeometry())
                .build());
    }

    /**
     * From when the timeline changes when a version goes: its own period, and any stay or correction that refers to
     * it, which a correction can do outside the period.
     */
    /**
     * From when the timeline has to be made again once the version is gone. Generation could save another stay there
     * until the version is deleted, so none runs from here on.
     */
    private Instant removalRebuildFrom(UUID userId, FavoritesEntity version) {
        timelineLock.lock(userId);
        Instant start = orEpoch(version.getValidFrom());
        return histories.earliestReference(userId, version.getId())
                .map(reference -> FavoriteChange.earliest(start, reference))
                .orElse(start);
    }

    /** The version that ends where this one starts. */
    private FavoritesEntity predecessor(UUID userId, FavoritesEntity version) {
        if (version.getValidFrom() == null) {
            return null;
        }
        return favorites.findByHistoryId(userId, version.getHistoryId()).stream()
                .filter(other -> version.getValidFrom().equals(other.getValidUntil()))
                .findFirst().orElse(null);
    }

    private static Geometry geometry(FavoritesEntity version, Double latitude, Double longitude, AreaGeometry area) {
        boolean point = version.getType() == FavoriteLocationType.POINT;
        if ((latitude == null) != (longitude == null)) {
            throw new GeoPulseException(INVALID_FAVORITE, "Give both latitude and longitude",
                    Map.of("reason", "INCOMPLETE_POSITION"));
        }
        if (latitude != null) {
            if (!point) {
                throw new GeoPulseException(INVALID_FAVORITE, "An area takes a shape, not a position",
                        Map.of("reason", "WRONG_LOCATION_KIND"));
            }
            return GeoUtils.createPoint(longitude, latitude);
        }
        if (area != null) {
            if (point) {
                throw new GeoPulseException(INVALID_FAVORITE, "A point takes a position, not a shape",
                        Map.of("reason", "WRONG_LOCATION_KIND"));
            }
            return AreaGeometry.resolve(area, null, null, null, null);
        }
        return version.getGeometry().copy();
    }

    private static boolean appliesAt(FavoritesEntity version, Instant at) {
        return (version.getValidFrom() == null || !at.isBefore(version.getValidFrom()))
                && (version.getValidUntil() == null || at.isBefore(version.getValidUntil()));
    }

    private static Instant orEpoch(Instant instant) {
        return instant == null ? EPOCH : instant;
    }

    private static void requireOrdered(Instant from, Instant until) {
        if (from != null && until != null && !from.isBefore(until)) {
            throw new GeoPulseException(FAVORITE_PERIOD_INVALID, "The start must be before the end",
                    Map.of("reason", "START_NOT_BEFORE_END"));
        }
    }

    /** The date must fall strictly inside the version's period, so both sides of it keep a period. */
    private static void requireInside(FavoritesEntity version, Instant at) {
        if ((version.getValidFrom() != null && !at.isAfter(version.getValidFrom()))
                || (version.getValidUntil() != null && !at.isBefore(version.getValidUntil()))) {
            throw invalid("DATE_OUTSIDE_VERSION", "The date must fall inside the period of '" + version.getName() + "'",
                    version);
        }
    }

    /** Refuses a history whose periods overlap, naming the two versions. */
    private static void checkPeriods(List<FavoritesEntity> versions) {
        List<FavoritesEntity> ordered = versions.stream().sorted(FavoriteLocationMapper.OLDEST_FIRST).toList();
        for (int i = 0; i + 1 < ordered.size(); i++) {
            FavoritesEntity earlier = ordered.get(i);
            FavoritesEntity later = ordered.get(i + 1);
            if (earlier.getValidUntil() == null || later.getValidFrom() == null
                    || earlier.getValidUntil().isAfter(later.getValidFrom())) {
                throw conflict("OVERLAP", "'" + earlier.getName() + "' and '" + later.getName()
                        + "' would both apply at the same time", earlier, later);
            }
        }
    }

    private static GeoPulseException invalid(String reason, String detail, FavoritesEntity version) {
        return new GeoPulseException(FAVORITE_PERIOD_INVALID, detail, details(reason, version, null));
    }

    private static GeoPulseException conflict(String reason, String detail, FavoritesEntity version,
                                              FavoritesEntity other) {
        return new GeoPulseException(FAVORITE_PERIOD_CONFLICT, detail, details(reason, version, other));
    }

    /** Parameters the client words its own message with: the reason and the versions involved. */
    private static Map<String, Object> details(String reason, FavoritesEntity version, FavoritesEntity other) {
        Map<String, Object> parameters = new LinkedHashMap<>();
        parameters.put("reason", reason);
        parameters.put("favoriteId", version.getId());
        parameters.put("name", version.getName());
        putPeriod(parameters, "", version);
        if (other != null) {
            parameters.put("otherFavoriteId", other.getId());
            parameters.put("otherName", other.getName());
            putPeriod(parameters, "other", other);
        }
        return parameters;
    }

    private static void putPeriod(Map<String, Object> parameters, String prefix, FavoritesEntity version) {
        if (version.getValidFrom() != null) {
            parameters.put(prefix.isEmpty() ? "validFrom" : prefix + "ValidFrom", version.getValidFrom().toString());
        }
        if (version.getValidUntil() != null) {
            parameters.put(prefix.isEmpty() ? "validUntil" : prefix + "ValidUntil", version.getValidUntil().toString());
        }
    }
}
