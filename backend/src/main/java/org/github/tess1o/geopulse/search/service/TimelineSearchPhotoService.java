package org.github.tess1o.geopulse.search.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.immich.client.ImmichApiException;
import org.github.tess1o.geopulse.immich.client.ImmichClient;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichSmartSearchRequest;
import org.github.tess1o.geopulse.immich.service.ImmichService;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.Counts;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.Day;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.Evidence;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.EvidenceKind;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.PhotoStatus;
import org.github.tess1o.geopulse.search.service.TimelineSearchPhotoCache.ConfigKey;
import org.github.tess1o.geopulse.search.service.TimelineSearchPhotoCache.SmartKey;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;
import org.github.tess1o.geopulse.user.model.UserEntity;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.time.ZoneOffset;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.CompletionException;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

@ApplicationScoped
public class TimelineSearchPhotoService {
    static final int CANDIDATE_LIMIT = 100;
    private static final int BATCH_SPAN_DAYS = 31;
    private static final int SMART_SIZE = 200;
    private static final int SMART_MAX_PAGES = 3;
    private static final int EVIDENCE_LIMIT = 6;
    private static final int MAX_EVIDENCE_REQUESTS = 4;
    private static final long BUDGET_NANOS = Duration.ofSeconds(10).toNanos();
    private static final PhotoDay NO_PHOTOS = new PhotoDay();

    private final ImmichClient client;
    private final ImmichService immich;
    private final TimelineSearchPhotoCache cache;

    @Inject
    public TimelineSearchPhotoService(ImmichClient client, ImmichService immich, TimelineSearchPhotoCache cache) {
        this.client = client;
        this.immich = immich;
        this.cache = cache;
    }

    public boolean isConfigured(UserEntity user) {
        var prefs = user.getImmichPreferences();
        return prefs != null && Boolean.TRUE.equals(prefs.getEnabled())
                && prefs.getServerUrl() != null && !prefs.getServerUrl().isBlank()
                && prefs.getApiKey() != null && !prefs.getApiKey().isBlank();
    }

    public boolean hasSmartSearch(UserEntity user) {
        return isConfigured(user) && cache.probe(configKey(user), () -> {
            var prefs = user.getImmichPreferences();
            var request = new ImmichSmartSearchRequest("photo", null, null, "IMAGE", true, 1, 1);
            try {
                client.smartSearch(prefs.getServerUrl(), prefs.getApiKey(), request).join();
                return true;
            } catch (CompletionException e) {
                return false;
            }
        });
    }

    PhotoResult smartDays(UserEntity user, String text, LocalDate from, LocalDate to, ZoneId zone) {
        var key = new SmartKey(configKey(user), text, from, to, zone);
        try {
            return new PhotoResult(cache.smart(key, () -> fetchSmartDays(user, key)), PhotoStatus.OK);
        } catch (PhotoFailure e) {
            return new PhotoResult(Map.of(), e.status);
        }
    }

    private Map<LocalDate, PhotoDay> fetchSmartDays(UserEntity user, SmartKey key) {
        String owner = owner(user, cache.nowNanos());
        var span = PhotoSpan.of(key.from(), key.to(), key.zone());
        var prefs = user.getImmichPreferences();
        var photos = new LinkedHashMap<String, Photo>();
        try {
            for (int page = 1; page <= SMART_MAX_PAGES && photos.size() < SMART_SIZE; page++) {
                var request = new ImmichSmartSearchRequest(key.text(), span.start().toString(), span.end().toString(),
                        "IMAGE", true, SMART_SIZE, page);
                var assets = client.smartSearch(prefs.getServerUrl(), prefs.getApiKey(), request).join().assets();
                for (var asset : assets.items()) {
                    if (owner.equals(asset.getOwnerId()) && asset.getId() != null && asset.getTakenAt() != null
                            && span.contains(asset.getTakenAt().toInstant())) {
                        photos.putIfAbsent(asset.getId(), new Photo(asset.getId(), asset.getOriginalFileName(),
                                asset.getTakenAt().toInstant()));
                        if (photos.size() == SMART_SIZE) {
                            break;
                        }
                    }
                }
                if (assets.nextPage() == null || assets.items().isEmpty()) {
                    break;
                }
            }
        } catch (CompletionException e) {
            throw new PhotoFailure(status(e, true), e);
        }
        return bucket(photos.values(), key.zone(), null);
    }

    /**
     * The candidate days that have photos, or with withPhotos false the ones that have none. A day Immich could not
     * answer for is neither, so it is reported and never returned as a day without photos.
     */
    PhotoPage daysByPhotos(UserEntity user, ZoneId zone, List<LocalDate> candidates, int limit, boolean withPhotos) {
        if (candidates.isEmpty()) {
            return new PhotoPage(Map.of(), null, true, null, null, PhotoStatus.OK);
        }
        var batches = batches(candidates.subList(0, Math.min(candidates.size(), CANDIDATE_LIMIT)));
        var matches = new LinkedHashMap<LocalDate, PhotoDay>();
        LocalDate consumed = null;
        int checked = 0;
        long start = cache.nowNanos();
        try {
            String owner = owner(user, start);
            while (!batches.isEmpty() && matches.size() < limit) {
                // One budget for the whole page, checked before every batch and bounding each wait. Without any
                // checked day there is no safe place to continue from, so a slow Immich is reported, not skipped.
                long remaining = remaining(start);
                if (remaining <= 0) {
                    return consumed == null ? unavailable()
                            : new PhotoPage(matches, consumed, false, null, null, PhotoStatus.OK);
                }
                var batch = batches.removeFirst();
                var result = fetchMetadata(user, owner, zone, batch, remaining).await(zone, remaining);
                if (result.status() == PhotoStatus.UNAVAILABLE && result.timedOut() && consumed != null) {
                    return new PhotoPage(matches, consumed, false, null, null, PhotoStatus.OK);
                }
                if (result.status() == PhotoStatus.SOURCE_LIMIT) {
                    if (batch.size() == 1) {
                        LocalDate blockedDay = batch.getFirst();
                        return new PhotoPage(matches, null, true, blockedDay.plusDays(1), blockedDay, PhotoStatus.SOURCE_LIMIT);
                    }
                    int split = batch.size() / 2;
                    batches.addFirst(batch.subList(split, batch.size()));
                    batches.addFirst(batch.subList(0, split));
                    continue;
                }
                if (result.status() != PhotoStatus.OK) {
                    return new PhotoPage(Map.of(), null, true, null, null, result.status());
                }
                for (LocalDate day : batch) {
                    consumed = day;
                    checked++;
                    var photos = result.days().get(day);
                    if ((photos.count > 0) == withPhotos) {
                        matches.put(day, photos);
                        if (matches.size() == limit) {
                            break;
                        }
                    }
                }
            }
        } catch (PhotoFailure e) {
            return new PhotoPage(Map.of(), null, true, null, null, e.status);
        }
        return new PhotoPage(matches, checked < candidates.size() ? consumed : null, true, null, null, PhotoStatus.OK);
    }

    private static PhotoPage unavailable() {
        return new PhotoPage(Map.of(), null, true, null, null, PhotoStatus.UNAVAILABLE);
    }

    private static ArrayDeque<List<LocalDate>> batches(List<LocalDate> candidates) {
        var batches = new ArrayDeque<List<LocalDate>>();
        int start = 0;
        while (start < candidates.size()) {
            LocalDate oldest = candidates.get(start).minusDays(BATCH_SPAN_DAYS - 1L);
            int end = start + 1;
            while (end < candidates.size() && !candidates.get(end).isBefore(oldest)) {
                end++;
            }
            batches.add(candidates.subList(start, end));
            start = end;
        }
        return batches;
    }

    PhotoResult evidence(UserEntity user, ZoneId zone, List<LocalDate> days) {
        long start = cache.nowNanos();
        String owner;
        try {
            owner = owner(user, start);
        } catch (PhotoFailure e) {
            return new PhotoResult(Map.of(), e.status);
        }
        var clusters = batches(days);
        var photos = new HashMap<LocalDate, PhotoDay>();
        PhotoStatus status = PhotoStatus.OK;
        while (!clusters.isEmpty()) {
            // Photos are optional here: past the budget, return the days without them rather than hold the page.
            if (remaining(start) <= 0) {
                return new PhotoResult(photos, PhotoStatus.UNAVAILABLE);
            }
            var requests = new ArrayList<MetadataSearch>(MAX_EVIDENCE_REQUESTS);
            while (!clusters.isEmpty() && requests.size() < MAX_EVIDENCE_REQUESTS) {
                requests.add(fetchMetadata(user, owner, zone, clusters.removeFirst(), remaining(start)));
            }
            for (var request : requests) {
                var result = request.await(zone, Math.max(1, remaining(start)));
                photos.putAll(result.days());
                if (status == PhotoStatus.OK || result.status() == PhotoStatus.SOURCE_LIMIT) {
                    status = result.status();
                }
            }
        }
        return new PhotoResult(photos, status);
    }

    private MetadataSearch fetchMetadata(UserEntity user, String owner, ZoneId zone, List<LocalDate> days, long remainingNanos) {
        var span = PhotoSpan.of(days.getLast(), days.getFirst(), zone);
        var request = new ImmichPhotoSearchRequest();
        request.setStartDate(span.start().atOffset(ZoneOffset.UTC));
        request.setEndDate(span.end().atOffset(ZoneOffset.UTC));
        // The budget clock may be a test clock; Immich's page chain is cut on real time.
        long deadline = System.nanoTime() + Math.max(0, remainingNanos);
        return new MetadataSearch(immich.searchOwnedPhotos(user, owner, request, deadline), span, days);
    }

    /** The Immich user id, looked up within what is left of the budget that started at startNanos. */
    private String owner(UserEntity user, long startNanos) {
        var prefs = user.getImmichPreferences();
        return cache.owner(configKey(user), () -> {
            long remaining = remaining(startNanos);
            if (remaining <= 0) {
                throw new PhotoFailure(PhotoStatus.UNAVAILABLE, null);
            }
            try {
                return client.getCurrentUserId(prefs.getServerUrl(), prefs.getApiKey()).get(remaining, TimeUnit.NANOSECONDS);
            } catch (TimeoutException e) {
                throw new PhotoFailure(PhotoStatus.UNAVAILABLE, e);
            } catch (ExecutionException e) {
                throw new PhotoFailure(status(e.getCause(), false), e);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                throw new PhotoFailure(PhotoStatus.UNAVAILABLE, e);
            }
        });
    }

    private long remaining(long startNanos) {
        return BUDGET_NANOS - (cache.nowNanos() - startNanos);
    }

    private static ConfigKey configKey(UserEntity user) {
        return new ConfigKey(user.getId(), user.getImmichPreferences().getRevision());
    }

    private static PhotoStatus status(CompletionException error, boolean smart) {
        return status(error.getCause(), smart);
    }

    private static PhotoStatus status(Throwable cause, boolean smart) {
        if (cause instanceof ImmichApiException api) {
            if (api.statusCode() == 401 || api.statusCode() == 403) {
                return PhotoStatus.AUTH_FAILED;
            }
            return smart ? PhotoStatus.SMART_SEARCH_UNAVAILABLE : PhotoStatus.UNAVAILABLE;
        }
        return PhotoStatus.UNAVAILABLE;
    }

    private static Map<LocalDate, PhotoDay> bucket(Iterable<Photo> photos, ZoneId zone, Set<LocalDate> candidates) {
        var buckets = new HashMap<LocalDate, PhotoDay>();
        for (Photo photo : photos) {
            LocalDate day = TimestampUtils.localDayByMidnight(photo.takenAt(), zone);
            if (candidates == null || candidates.contains(day)) {
                buckets.computeIfAbsent(day, ignored -> new PhotoDay()).add(photo);
            }
        }
        if (candidates != null) {
            candidates.forEach(day -> buckets.putIfAbsent(day, NO_PHOTOS));
        }
        return Map.copyOf(buckets);
    }

    static Day addEvidence(Day day, PhotoDay photos, boolean matched) {
        int count = photos.count;
        Counts counts = new Counts(day.counts().stays(), day.counts().trips(), day.counts().notes(), count);
        var evidence = new ArrayList<>(day.evidence());
        var hasMore = new HashMap<>(day.hasMore());
        for (Photo photo : photos.evidence) {
            evidence.add(new Evidence(EvidenceKind.PHOTO, null, photo.id(), matched ? List.of("photos") : List.of(),
                    photo.takenAt(), null, photo.title(), null, null, null, null));
        }
        if (count > photos.evidence.size()) {
            hasMore.put(EvidenceKind.PHOTO, true);
        }
        return new Day(day.date(), day.startUtc(), day.endUtc(), counts, evidence, hasMore);
    }

    record PhotoResult(Map<LocalDate, PhotoDay> days, PhotoStatus status, boolean timedOut) {
        PhotoResult(Map<LocalDate, PhotoDay> days, PhotoStatus status) {
            this(days, status, false);
        }
    }

    record PhotoPage(Map<LocalDate, PhotoDay> matches, LocalDate nextBefore, boolean complete, LocalDate retryBefore,
                     LocalDate sourceLimitDay, PhotoStatus status) {
    }

    static final class PhotoDay {
        private int count;
        private final List<Photo> evidence = new ArrayList<>(EVIDENCE_LIMIT);

        void add(Photo photo) {
            count++;
            if (evidence.size() < EVIDENCE_LIMIT) {
                evidence.add(photo);
            }
        }
    }

    private record Photo(String id, String title, Instant takenAt) {
    }

    private record PhotoSpan(Instant start, Instant end) {
        static PhotoSpan of(LocalDate from, LocalDate to, ZoneId zone) {
            return new PhotoSpan(from.atStartOfDay(zone).toInstant(), to.plusDays(1).atStartOfDay(zone).toInstant());
        }

        boolean contains(Instant instant) {
            return !instant.isBefore(start) && instant.isBefore(end);
        }
    }

    private record MetadataSearch(CompletableFuture<ImmichService.PhotoSearchResult> future, PhotoSpan span,
                                  List<LocalDate> days) {
        /** Waits at most timeoutNanos; a reply that comes later is not used for this page. */
        PhotoResult await(ZoneId zone, long timeoutNanos) {
            try {
                var response = future.get(timeoutNanos, TimeUnit.NANOSECONDS);
                if (response.truncated()) {
                    return new PhotoResult(Map.of(), PhotoStatus.SOURCE_LIMIT);
                }
                var photos = response.photos().stream()
                        .filter(photo -> photo.getId() != null && photo.getTakenAt() != null
                                && span.contains(photo.getTakenAt().toInstant()))
                        .map(photo -> new Photo(photo.getId(), photo.getOriginalFileName(), photo.getTakenAt().toInstant()));
                return new PhotoResult(bucket(photos::iterator, zone, Set.copyOf(days)), PhotoStatus.OK);
            } catch (TimeoutException e) {
                return new PhotoResult(Map.of(), PhotoStatus.UNAVAILABLE, true);
            } catch (ExecutionException e) {
                return new PhotoResult(Map.of(), status(e.getCause(), false));
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                return new PhotoResult(Map.of(), PhotoStatus.UNAVAILABLE);
            }
        }
    }

    private static class PhotoFailure extends RuntimeException {
        private final PhotoStatus status;

        PhotoFailure(PhotoStatus status, Throwable cause) {
            super(cause);
            this.status = status;
        }
    }
}
