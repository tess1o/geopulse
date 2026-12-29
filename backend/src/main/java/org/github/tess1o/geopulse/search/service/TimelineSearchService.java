package org.github.tess1o.geopulse.search.service;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.search.model.TimelineSearchCursor;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.Place;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.PlaceType;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.Photos;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.Stay;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.Trip;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.Weather;
import org.github.tess1o.geopulse.search.model.TimelineSearchRequest;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.Day;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.PhotoStatus;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.SourceStatus;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.WeatherStatus;
import org.github.tess1o.geopulse.search.model.TimelineSearchTextMatch;
import org.github.tess1o.geopulse.search.repository.TimelineSearchRepository;
import org.github.tess1o.geopulse.search.service.TimelineSearchPhotoService.PhotoResult;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.weather.service.WeatherConfigurationService;

import java.io.IOException;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.Clock;
import java.time.LocalDate;
import java.time.ZoneId;
import java.time.format.DateTimeParseException;
import java.util.Base64;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.UUID;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_TIMELINE_REQUEST;

@ApplicationScoped
public class TimelineSearchService {

    private static final int DEFAULT_LIMIT = 25;
    private static final int MAX_LIMIT = 50;
    private static final int MAX_LIST_SIZE = 20;

    private final TimelineSearchRepository repository;
    private final WeatherConfigurationService weatherConfiguration;
    private final ObjectMapper objectMapper;
    private final TimelineSearchPhotoService photos;
    private final Clock clock;

    @Inject
    public TimelineSearchService(TimelineSearchRepository repository, WeatherConfigurationService weatherConfiguration,
                                 ObjectMapper objectMapper, TimelineSearchPhotoService photos) {
        this(repository, weatherConfiguration, objectMapper, photos, Clock.systemUTC());
    }

    TimelineSearchService(TimelineSearchRepository repository, WeatherConfigurationService weatherConfiguration,
                          ObjectMapper objectMapper, TimelineSearchPhotoService photos, Clock clock) {
        this.repository = repository;
        this.weatherConfiguration = weatherConfiguration;
        this.objectMapper = objectMapper;
        this.photos = photos;
        this.clock = clock;
    }

    // Not transactional: each repository query opens its own short transaction, so no database connection is
    // held while the page waits for Immich (up to the photo budget).
    public TimelineSearchResponse search(UserEntity user, TimelineSearchRequest request) {
        require(request != null && request.query() != null, "query", "query is required");
        int limit = request.limit() == null ? DEFAULT_LIMIT : request.limit();
        require(limit >= 1 && limit <= MAX_LIMIT, "limit", "limit must be between 1 and " + MAX_LIMIT);

        TimelineSearchQuery query = normalize(request.query());
        UUID userId = user.getId();
        ZoneId zone = TimestampUtils.resolveZone(user.getTimezone());
        LocalDate from = parseDate(query.fromDate(), "fromDate");
        LocalDate to = parseDate(query.toDate(), "toDate");
        require(from == null || to == null || !from.isAfter(to), "fromDate", "fromDate must be on or before toDate");
        String hash = hash(query);
        TimelineSearchCursor cursor = request.cursor() == null ? null : decode(request.cursor(), userId, zone, hash);
        if (cursor != null) {
            require((from == null || from.equals(cursor.fromDate())) && (to == null || to.equals(cursor.toDate())),
                    "cursor", "cursor does not match this date range");
        }
        validateOwnership(userId, query);

        boolean weatherEnabled = weatherConfiguration.isEnabled();
        boolean photoConfigured = photos.isConfigured(user);
        PhotoStatus photoStatus = photoConfigured ? PhotoStatus.OK : PhotoStatus.NOT_CONFIGURED;
        if (query.weather() != null && !weatherEnabled) {
            return empty(query, zone, WeatherStatus.DISABLED, photoStatus);
        }
        if (query.photos() != null && !photoConfigured) {
            return empty(query, zone, WeatherStatus.OK, photoStatus);
        }

        LocalDate beforeDay;
        if (cursor == null) {
            to = to != null ? to : LocalDate.now(clock.withZone(zone));
            from = from != null ? from : repository.firstDay(userId, zone);
            beforeDay = to.plusDays(1);
        } else {
            from = cursor.fromDate();
            to = cursor.toDate();
            beforeDay = cursor.beforeDay();
        }
        // PostgreSQL text cannot contain a NUL, so a literal containing one cannot match.
        if (from == null || !from.isBefore(beforeDay) || (query.text() != null && query.text().indexOf('\0') >= 0)) {
            return empty(query, zone, WeatherStatus.OK, photoStatus);
        }
        var window = new TimelineSearchCursor(beforeDay, from, to, zone.getId(), hash, userId);
        return findPage(user, query, zone, window, limit, weatherEnabled, photoStatus);
    }

    /**
     * Whether {@link #search} with only this text would return a day. Runs the same day query with a limit of one
     * and skips evidence and photos, so the launcher can check it while the user types.
     */
    @Transactional
    public TimelineSearchTextMatch textMatch(UserEntity user, String text) {
        TimelineSearchQuery query = normalize(new TimelineSearchQuery(1, null, null, text, null, null, null, null, null, null, null));
        require(query.text() != null, "text", "text must be between 1 and 200 characters");
        ZoneId zone = TimestampUtils.resolveZone(user.getTimezone());
        LocalDate to = LocalDate.now(clock.withZone(zone));
        LocalDate from = repository.firstDay(user.getId(), zone);
        if (from == null || from.isAfter(to) || query.text().indexOf('\0') >= 0) {
            return new TimelineSearchTextMatch(false);
        }
        return new TimelineSearchTextMatch(!repository.findDays(user.getId(), query, zone, from, to.plusDays(1), 1, null).isEmpty());
    }

    private TimelineSearchResponse findPage(UserEntity user, TimelineSearchQuery query, ZoneId zone,
                                            TimelineSearchCursor window, int limit, boolean weatherEnabled,
                                            PhotoStatus photoStatus) {
        boolean smart = usesSmartSearch(query);
        boolean filtersByPhotos = query.photos() != null && !smart;
        PhotoResult photoResult = smart ? photos.smartDays(user, query.photos().text(), window.fromDate(), window.toDate(), zone)
                : new PhotoResult(Map.of(), photoStatus);
        if (smart && photoResult.status() != PhotoStatus.OK) {
            return empty(query, zone, WeatherStatus.OK, photoResult.status());
        }
        int candidateLimit = filtersByPhotos ? TimelineSearchPhotoService.CANDIDATE_LIMIT : limit;
        List<LocalDate> candidates = repository.findDays(user.getId(), query, zone, window.fromDate(), window.beforeDay(),
                candidateLimit + 1, smart ? photoResult.days().keySet() : null);
        if (filtersByPhotos) {
            var page = photos.daysByPhotos(user, zone, candidates, limit, query.photos().hasPhotos());
            var result = new PhotoResult(page.matches(), page.status());
            return response(query, zone, window, weatherEnabled, List.copyOf(page.matches().keySet()), result,
                    page.nextBefore(), page.complete(), page.retryBefore(), page.sourceLimitDay());
        }
        boolean hasMore = candidates.size() > limit;
        if (hasMore) {
            candidates = candidates.subList(0, limit);
        }
        if (!smart && photoStatus == PhotoStatus.OK && !candidates.isEmpty()) {
            photoResult = photos.evidence(user, zone, candidates);
        }
        return response(query, zone, window, weatherEnabled, candidates, photoResult, hasMore ? candidates.getLast() : null,
                true, null, null);
    }

    private TimelineSearchResponse response(TimelineSearchQuery query, ZoneId zone, TimelineSearchCursor window,
                                            boolean weatherEnabled, List<LocalDate> candidates, PhotoResult photos,
                                            LocalDate nextBefore, boolean complete, LocalDate retryBefore, LocalDate limitDay) {
        var days = candidates.isEmpty() ? List.<Day>of()
                : repository.loadEvidence(window.userId(), query, zone, candidates, weatherEnabled);
        if (!photos.days().isEmpty()) {
            days = days.stream().map(day -> {
                var knownPhotos = photos.days().get(day.date());
                return knownPhotos == null ? day : TimelineSearchPhotoService.addEvidence(day, knownPhotos, query.photos() != null);
            }).toList();
        }
        return new TimelineSearchResponse(query, zone.getId(), days, encodeBefore(window, nextBefore),
                new SourceStatus(WeatherStatus.OK, photos.status()), complete, approximate(query, photos.status()),
                encodeBefore(window, retryBefore), limitDay);
    }

    private String encodeBefore(TimelineSearchCursor window, LocalDate before) {
        return before == null ? null : encode(new TimelineSearchCursor(before, window.fromDate(), window.toDate(),
                window.timezone(), window.queryHash(), window.userId()));
    }

    private static TimelineSearchResponse empty(TimelineSearchQuery query, ZoneId zone, WeatherStatus weatherStatus,
                                                PhotoStatus photoStatus) {
        // Smart search never ran on these early exits, so nothing here is a best-match list.
        return new TimelineSearchResponse(query, zone.getId(), List.of(), null, new SourceStatus(weatherStatus, photoStatus),
                true, false, null, null);
    }

    /** Smart-search results are a best-match list, so only say so when smart search actually ran. */
    private static boolean approximate(TimelineSearchQuery query, PhotoStatus photoStatus) {
        return usesSmartSearch(query) && photoStatus == PhotoStatus.OK;
    }

    private static boolean usesSmartSearch(TimelineSearchQuery query) {
        return query.photos() != null && query.photos().text() != null;
    }

    private static TimelineSearchQuery normalize(TimelineSearchQuery query) {
        require(query.version() == null || query.version() == 1, "version", "version must be 1");
        String text = query.text() == null ? null : query.text().strip();
        if (text != null) {
            int length = text.codePointCount(0, text.length());
            require(length >= 1 && length <= 200, "text", "text must be between 1 and 200 characters");
        }

        var places = normalizeList(query.places(), "places");
        var labels = normalizeList(query.labelIds(), "labelIds");
        if (places != null) {
            places = places.stream().map(TimelineSearchService::normalizePlace).distinct().toList();
        }

        Stay stay = query.stay();
        if (stay != null) {
            nonNegative(stay.minDurationSeconds(), "stay.minDurationSeconds");
            if (stay.minDurationSeconds() == null) {
                stay = null;
            }
        }

        Trip trip = query.trip();
        if (trip != null) {
            var types = normalizeList(trip.types(), "trip.types");
            nonNegative(trip.minDurationSeconds(), "trip.minDurationSeconds");
            nonNegative(trip.minDistanceMeters(), "trip.minDistanceMeters");
            trip = types == null && trip.minDistanceMeters() == null && trip.minDurationSeconds() == null
                    ? null : new Trip(types, trip.minDistanceMeters(), trip.minDurationSeconds());
        }

        Weather weather = normalizeWeather(query.weather());
        return new TimelineSearchQuery(1, query.fromDate(), query.toDate(), text, places, stay, trip,
                labels, query.hasNote(), weather, normalizePhotos(query.photos()));
    }

    private static Photos normalizePhotos(Photos photos) {
        if (photos == null) {
            return null;
        }
        require(photos.text() == null || !Boolean.FALSE.equals(photos.hasPhotos()), "photos.hasPhotos",
                "photos.hasPhotos cannot be false together with photos.text");
        if (photos.text() == null) {
            return photos.hasPhotos() == null ? null : photos;
        }
        String text = photos.text().strip();
        int length = text.codePointCount(0, text.length());
        require(length >= 1 && length <= 200, "photos.text", "photos.text must be between 1 and 200 characters");
        return new Photos(true, text);
    }

    private static Place normalizePlace(Place place) {
        require(place.type() != null, "places.type", "places.type is required");
        return switch (place.type()) {
            case FAVORITE, GEOCODING -> {
                require(place.id() != null, "places.id", "places.id is required");
                yield new Place(place.type(), place.id(), null, null);
            }
            case CITY, COUNTRY -> {
                require(place.name() != null && !place.name().isBlank(), "places.name", "places.name is required");
                String country = place.type() == PlaceType.CITY && place.country() != null && !place.country().isBlank()
                        ? place.country().strip() : null;
                yield new Place(place.type(), null, place.name().strip(), country);
            }
        };
    }

    private static Weather normalizeWeather(Weather weather) {
        if (weather == null) {
            return null;
        }
        var conditions = normalizeList(weather.conditions(), "weather.conditions");
        Double min = weather.minTempC();
        Double max = weather.maxTempC();
        require(min == null || Double.isFinite(min), "weather.minTempC", "weather.minTempC must be finite");
        require(max == null || Double.isFinite(max), "weather.maxTempC", "weather.maxTempC must be finite");
        require(min == null || max == null || min <= max, "weather.minTempC", "weather.minTempC must be at most maxTempC");
        return conditions == null && min == null && max == null ? null : new Weather(conditions, min, max);
    }

    private void validateOwnership(UUID userId, TimelineSearchQuery query) {
        if (query.labelIds() != null) {
            require(repository.ownsLabels(userId, query.labelIds()), "labelIds", "labelIds contains an unknown label");
        }
        if (query.places() != null) {
            var favorites = placeIds(query.places(), PlaceType.FAVORITE);
            var geocoding = placeIds(query.places(), PlaceType.GEOCODING);
            require(favorites.isEmpty() || repository.ownsFavorites(userId, favorites),
                    "places.id", "places contains an unknown place");
            require(geocoding.isEmpty() || repository.canSeeGeocoding(userId, geocoding),
                    "places.id", "places contains an unknown place");
        }
    }

    private static List<Long> placeIds(List<Place> places, PlaceType type) {
        return places.stream().filter(place -> place.type() == type).map(Place::id).distinct().toList();
    }

    private static <T> List<T> normalizeList(List<T> values, String field) {
        if (values == null || values.isEmpty()) {
            return null;
        }
        require(values.size() <= MAX_LIST_SIZE, field, field + " must contain at most " + MAX_LIST_SIZE + " entries");
        require(values.stream().noneMatch(Objects::isNull), field, field + " must not contain null");
        return values.stream().distinct().toList();
    }

    private static void nonNegative(Long value, String field) {
        require(value == null || value >= 0, field, field + " must be non-negative");
    }

    private static LocalDate parseDate(String value, String field) {
        if (value == null) {
            return null;
        }
        String message = field + " must be a date in YYYY-MM-DD format";
        require(value.matches("[0-9]{4}-[0-9]{2}-[0-9]{2}") && !value.startsWith("0000"), field, message);
        try {
            return LocalDate.parse(value);
        } catch (DateTimeParseException e) {
            throw new GeoPulseException(INVALID_TIMELINE_REQUEST, message, Map.of("field", field), e);
        }
    }

    private String hash(TimelineSearchQuery query) {
        try {
            byte[] json = objectMapper.writeValueAsBytes(query);
            return Base64.getUrlEncoder().withoutPadding().encodeToString(MessageDigest.getInstance("SHA-256").digest(json));
        } catch (JsonProcessingException | NoSuchAlgorithmException e) {
            throw new IllegalStateException("Could not hash timeline search query", e);
        }
    }

    private String encode(TimelineSearchCursor cursor) {
        try {
            return Base64.getUrlEncoder().withoutPadding().encodeToString(objectMapper.writeValueAsBytes(cursor));
        } catch (JsonProcessingException e) {
            throw new IllegalStateException("Could not encode timeline search cursor", e);
        }
    }

    private TimelineSearchCursor decode(String encoded, UUID userId, ZoneId zone, String hash) {
        require(encoded.length() <= 1024, "cursor", "Invalid cursor");
        TimelineSearchCursor cursor;
        try {
            byte[] bytes = Base64.getUrlDecoder().decode(encoded);
            cursor = objectMapper.readValue(bytes, TimelineSearchCursor.class);
        } catch (IOException | IllegalArgumentException e) {
            throw new GeoPulseException(INVALID_TIMELINE_REQUEST, "Invalid cursor", Map.of("field", "cursor"), e);
        }
        require(cursor != null && cursor.fromDate() != null && cursor.toDate() != null && cursor.beforeDay() != null
                        && cursor.fromDate().getYear() >= 1 && cursor.toDate().getYear() <= 9999
                        && !cursor.fromDate().isAfter(cursor.toDate()) && cursor.fromDate().isBefore(cursor.beforeDay())
                        && !cursor.beforeDay().isAfter(cursor.toDate().plusDays(1)),
                "cursor", "Invalid cursor range");
        require(userId.equals(cursor.userId()) && zone.getId().equals(cursor.timezone()) && hash.equals(cursor.queryHash()),
                "cursor", "cursor does not match this query or timezone");
        return cursor;
    }

    private static void require(boolean valid, String field, String message) {
        if (!valid) {
            throw invalid(field, message);
        }
    }

    private static GeoPulseException invalid(String field, String message) {
        return new GeoPulseException(INVALID_TIMELINE_REQUEST, message, Map.of("field", field));
    }
}
