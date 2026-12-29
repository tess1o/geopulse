package org.github.tess1o.geopulse.search.repository;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.geocoding.repository.GeocodingReferences;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.Place;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.WeatherCondition;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.Counts;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.Day;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.Evidence;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.EvidenceKind;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;
import org.hibernate.query.NativeQuery;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.LocalTime;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.EnumMap;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeSet;
import java.util.UUID;
import java.util.stream.Collectors;

@ApplicationScoped
public class TimelineSearchRepository {

    private static final int BASE = 1;
    private static final int TEXT = 2;
    private static final int STAY = 4;
    private static final int TRIP = 8;
    private static final int LABEL = 16;
    private static final int NOTE = 32;
    private static final int WEATHER = 64;

    // Bits of one weather sample inside weatherDays; they never reach the day flags above.
    private static final int SAMPLE_PRECIPITATION = 1;
    private static final int SAMPLE_IN_RANGE = 2;
    private static final int SAMPLE_DAYLIGHT = 4;
    private static final Map<WeatherCondition, Integer> SKY_BITS = Map.of(
            WeatherCondition.SUNNY, 8, WeatherCondition.PARTLY_CLOUDY, 16, WeatherCondition.CLOUDY, 32);
    private static final Map<WeatherCondition, String> WEATHER_MATCHES = Map.of(
            WeatherCondition.SUNNY, "s.weather_code IN (0, 1)",
            WeatherCondition.PARTLY_CLOUDY, "s.weather_code = 2",
            WeatherCondition.CLOUDY, "s.weather_code = 3",
            WeatherCondition.RAIN, "(s.rain > 0 OR s.weather_code IN (51, 53, 55, 56, 57, 61, 63, 65, 66, 67, 80, 81, 82))",
            WeatherCondition.SNOW, "(s.snowfall > 0 OR s.weather_code IN (71, 73, 75, 77, 85, 86))");
    // The sun is above the horizon (sunrise and sunset at -0.833°) at the sample's place and time, from a
    // low-precision solar position, so samples within minutes of sunrise may fall either way. Computed once per
    // sample in floating point: OFFSET 0 stops PostgreSQL from inlining the formula into every reference.
    private static final String DAYLIGHT = "sun.daylight";
    private static final String SUN_JOIN = """
             CROSS JOIN LATERAL (
                SELECT sin(radians(s.requested_latitude)) * sin(declination)
                       + cos(radians(s.requested_latitude)) * cos(declination) * cos(hour_angle) > sin(radians(-0.833)) AS daylight
                FROM (
                    SELECT asin(sin(obliquity) * sin(longitude)) AS declination,
                           radians(15 * (18.697374558 + 24.06570982441908 * days) + s.requested_longitude)
                               - atan2(cos(obliquity) * sin(longitude), cos(longitude)) AS hour_angle
                    FROM (
                        SELECT days, radians(23.439 - 0.00000036 * days) AS obliquity,
                               radians(280.459 + 0.98564736 * days + 1.915 * sin(anomaly) + 0.020 * sin(2 * anomaly)) AS longitude
                        FROM (
                            SELECT days, radians(357.529 + 0.98560028 * days) AS anomaly
                            FROM (SELECT CAST(EXTRACT(EPOCH FROM s.observed_at) AS double precision) / 86400 - 10957.5 AS days) epoch
                            OFFSET 0
                        ) mean
                    ) ecliptic
                ) equatorial
                OFFSET 0
             ) sun
            """;

    private static final String CITY = "COALESCE(f.city, g.city)";
    private static final String COUNTRY = "COALESCE(f.country, g.country)";
    private static final String NO_END = "CAST(NULL AS timestamptz)";
    private static final String STAY_COLUMNS = """
            COALESCE(s.visit_name, s.location_name), NULL, ST_Y(s.location), ST_X(s.location),
            s.stay_duration, NULL, CAST(NULL AS double precision), CAST(NULL AS double precision),
            CAST(NULL AS double precision), CAST(NULL AS integer)
            """;
    private static final String TRIP_COLUMNS = """
            s.movement_type, NULL, ST_Y(s.start_point), ST_X(s.start_point),
            s.trip_duration, s.distance_meters, NULL, NULL, NULL, NULL
            """;
    private static final String NOTE_COLUMNS = """
            s.title, s.snippet, ST_Y(s.location), ST_X(s.location), NULL, NULL, NULL, NULL, NULL, NULL
            """;
    private static final String LABEL_COLUMNS = """
            s.name, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL
            """;
    // The title column comes first, from weatherTitle(): the condition the sample was counted for.
    private static final String WEATHER_COLUMNS = """
            NULL, s.requested_latitude, s.requested_longitude, NULL, NULL,
            s.temperature, s.rain, s.snowfall, s.weather_code
            """;

    @Inject EntityManager entityManager;

    @Transactional
    public LocalDate firstDay(UUID userId, ZoneId zone) {
        Object first = entityManager.createNativeQuery("""
                SELECT LEAST(
                    (SELECT MIN(timestamp) FROM timeline_stays WHERE user_id = :userId),
                    (SELECT MIN(timestamp) FROM timeline_trips WHERE user_id = :userId),
                    (SELECT MIN(event_time) FROM timeline_notes WHERE user_id = :userId AND deleted_at IS NULL)
                )
                """).setParameter("userId", userId).getSingleResult();
        if (first == null) {
            return null;
        }
        return TimestampUtils.localDayByMidnight(TimestampUtils.getInstantSafe(first), zone);
    }

    @Transactional
    public boolean ownsLabels(UUID userId, List<Long> ids) {
        return allVisible(userId, ids, "SELECT COUNT(*) FROM timeline_labels WHERE id IN (:ids) AND user_id = :userId");
    }

    @Transactional
    public boolean ownsFavorites(UUID userId, List<Long> ids) {
        return allVisible(userId, ids, "SELECT COUNT(*) FROM favorite_locations WHERE id IN (:ids) AND user_id = :userId");
    }

    @Transactional
    public boolean canSeeGeocoding(UUID userId, List<Long> ids) {
        return allVisible(userId, ids, """
                SELECT COUNT(*) FROM reverse_geocoding_location g
                WHERE g.id IN (:ids)
                  AND (g.user_id = :userId OR (g.user_id IS NULL AND %s))
                """.formatted(GeocodingReferences.referencedByUser("g.id")));
    }

    private boolean allVisible(UUID userId, List<Long> ids, String sql) {
        return entityManager.createNativeQuery(sql, Long.class).unwrap(NativeQuery.class)
                .setParameterList("ids", ids).setParameter("userId", userId).getSingleResult().equals((long) ids.size());
    }

    @Transactional
    public List<LocalDate> findDays(UUID userId, TimelineSearchQuery query, ZoneId zone, LocalDate from,
                                   LocalDate before, int limit, Set<LocalDate> photoDays) {
        SearchSql candidate = candidateSql(userId, query, zone, from, before, limit, photoDays);
        return nativeQuery(candidate.sql(), LocalDate.class, candidate.parameters()).getResultList();
    }

    static SearchSql candidateSql(UUID userId, TimelineSearchQuery query, ZoneId zone, LocalDate from,
                                  LocalDate before, int limit, Set<LocalDate> photoDays) {
        var parameters = parameters(userId, query, from, before, zone);
        String timezone = zone.getRules().isFixedOffset()
                ? "make_interval(secs => :offsetSeconds)" : ":timezone";
        if (zone.getRules().isFixedOffset()) {
            parameters.put("offsetSeconds", zone.getRules().getOffset(Instant.EPOCH).getTotalSeconds());
        } else {
            parameters.put("timezone", zone.getId());
        }
        parameters.put("limit", limit);

        var transitionDays = midnightTransitionDays(zone, from, before);
        boolean hasTransitions = !transitionDays.isEmpty();
        var dayFilters = new ArrayList<String>();
        if (hasTransitions) {
            parameters.put("fromDay", from);
            parameters.put("beforeDay", before);
            dayFilters.add("day >= :fromDay AND day < :beforeDay");
        }
        if (photoDays != null) {
            if (photoDays.isEmpty()) {
                dayFilters.add("FALSE");
            } else {
                dayFilters.add("day IN (:photoDays)");
                parameters.put("photoDays", List.copyOf(photoDays));
            }
        }
        String dayBounds = dayFilters.isEmpty() ? "" : "WHERE " + String.join(" AND ", dayFilters);
        var groups = new ArrayList<String>();
        groups.add(expandedDays(Source.STAY, query, parameters, timezone, hasTransitions));
        groups.add(expandedDays(Source.TRIP, query, parameters, timezone, hasTransitions));
        groups.add(expandedDays(Source.NOTE, query, parameters, timezone, hasTransitions));
        if (query.text() != null || query.labelIds() != null) {
            groups.add(expandedDays(Source.LABEL, query, parameters, timezone, hasTransitions));
        }
        if (query.weather() != null) {
            groups.add(weatherDays(query, parameters, timezone, hasTransitions));
        }

        int required = BASE;
        required |= query.text() == null ? 0 : TEXT;
        required |= query.places() == null && query.stay() == null ? 0 : STAY;
        required |= query.trip() == null ? 0 : TRIP;
        required |= query.labelIds() == null ? 0 : LABEL;
        required |= Boolean.TRUE.equals(query.hasNote()) ? NOTE : 0;
        required |= query.weather() == null ? 0 : WEATHER;
        parameters.put("required", required);
        String noNote = Boolean.FALSE.equals(query.hasNote()) ? "AND (BIT_OR(flags) & " + NOTE + ") = 0" : "";
        String calendar = hasTransitions ? "WITH midnight_days(day, start_utc, end_utc) AS (VALUES "
                + calendarValues(transitionDays, zone, parameters) + ")\n" : "";
        String sql = calendar + """
                SELECT day
                FROM (%s) contributions
                %s
                GROUP BY day
                HAVING (BIT_OR(flags) & :required) = :required %s
                ORDER BY day DESC
                LIMIT :limit
                """.formatted(String.join("\nUNION ALL\n", groups), dayBounds, noNote);
        return new SearchSql(sql, parameters);
    }

    record SearchSql(String sql, Map<String, Object> parameters) {
    }

    private static String expandedDays(Source source, TimelineSearchQuery query, Map<String, Object> parameters,
                                       String timezone, boolean hasTransitions) {
        // Expand intervals only across days they touch, so each source is read once even when nothing matches.
        String localDays = source.interval() ? """
                SELECT CAST(d AS date) AS day FROM generate_series(
                    date_trunc('day', GREATEST(r.start_at, :fromUtc) AT TIME ZONE %s),
                    date_trunc('day', (LEAST(r.end_at, :toUtc) - interval '1 microsecond') AT TIME ZONE %s),
                    interval '1 day'
                ) d
                """.formatted(timezone, timezone) : "SELECT CAST((r.start_at AT TIME ZONE " + timezone + ") AS date) AS day";
        if (hasTransitions) {
            String startsInDay = source.interval() ? "r.end_at > m.start_utc" : "r.start_at >= m.start_utc";
            localDays = """
                    SELECT day FROM (%s) local_days WHERE day NOT IN (SELECT day FROM midnight_days)
                    UNION ALL
                    SELECT m.day FROM midnight_days m
                    WHERE m.start_utc < m.end_utc AND r.start_at < m.end_utc AND %s
                    """.formatted(localDays, startsInDay);
        }
        return "SELECT dates.day, r.flags FROM (" + sourceRows(source, query, parameters, false)
                + ") r CROSS JOIN LATERAL (" + localDays + ") dates" + (source.base ? "" : " WHERE r.flags <> 0");
    }

    /**
     * One row per day with the WEATHER flag. Rain and snow need one sample in the temperature range; a sky needs
     * most of the day's daylight samples to have it and one sample of that sky in the temperature range.
     */
    private static String weatherDays(TimelineSearchQuery query, Map<String, Object> parameters, String timezone,
                                      boolean hasTransitions) {
        var conditions = weatherConditions(query);
        var matches = new ArrayList<String>();
        if (conditions.stream().anyMatch(condition -> !condition.sky())) {
            matches.add(anySample(SAMPLE_PRECIPITATION));
        }
        conditions.stream().filter(WeatherCondition::sky).forEach(sky -> matches.add(
                "(COUNT(*) FILTER (WHERE (flags & %1$d) <> 0) * 2 > COUNT(*) FILTER (WHERE (flags & %2$d) <> 0)"
                        .formatted(SKY_BITS.get(sky), SAMPLE_DAYLIGHT)
                        + " AND " + anySample(SKY_BITS.get(sky) | SAMPLE_IN_RANGE, true) + ")"));
        if (conditions.isEmpty()) {
            matches.add(anySample(SAMPLE_IN_RANGE));
        }
        return "SELECT day, CASE WHEN " + String.join(" OR ", matches) + " THEN " + WEATHER + " ELSE 0 END AS flags FROM ("
                + expandedDays(Source.WEATHER, query, parameters, timezone, hasTransitions) + ") samples GROUP BY day";
    }

    private static String anySample(int bit) {
        return anySample(bit, false);
    }

    /** Some sample has the bit, or with allBits every bit of the mask. */
    private static String anySample(int mask, boolean allBits) {
        return allBits ? "BOOL_OR((flags & " + mask + ") = " + mask + ")" : "BOOL_OR((flags & " + mask + ") <> 0)";
    }

    private static List<LocalDate> midnightTransitionDays(ZoneId zone, LocalDate from, LocalDate before) {
        var rules = zone.getRules();
        var upperBound = startOfDay(before.plusDays(1), zone);
        var dates = new TreeSet<LocalDate>();
        // Local date casts are ambiguous when clocks move across midnight. Use exact instant bounds on those days.
        for (var transition = rules.nextTransition(startOfDay(from.minusDays(1), zone));
             transition != null && transition.getInstant().isBefore(upperBound);
             transition = rules.nextTransition(transition.getInstant())) {
            var oldTime = transition.getDateTimeBefore();
            var newTime = transition.getDateTimeAfter();
            if (!oldTime.toLocalDate().equals(newTime.toLocalDate())
                    || LocalTime.MIDNIGHT.equals(oldTime.toLocalTime()) || LocalTime.MIDNIGHT.equals(newTime.toLocalTime())) {
                dates.add(oldTime.toLocalDate());
                dates.add(newTime.toLocalDate());
            }
        }
        return List.copyOf(dates.subSet(from, before));
    }

    @Transactional
    public List<Day> loadEvidence(UUID userId, TimelineSearchQuery query, ZoneId zone, List<LocalDate> dates,
                                  boolean weatherEnabled) {
        SearchSql evidenceQuery = evidenceSql(userId, query, zone, dates, weatherEnabled);
        var evidence = new HashMap<LocalDate, List<Evidence>>();
        var counts = new HashMap<LocalDate, Map<EvidenceKind, Long>>();
        var hasMore = new HashMap<LocalDate, Map<EvidenceKind, Boolean>>();
        for (Object[] row : nativeQuery(evidenceQuery.sql(), Object[].class, evidenceQuery.parameters()).getResultList()) {
            LocalDate day = (LocalDate) row[0];
            EvidenceKind kind = EvidenceKind.valueOf((String) row[1]);
            evidence.computeIfAbsent(day, ignored -> new ArrayList<>()).add(toEvidence(row, kind, query));
            long count = ((Number) row[16]).longValue();
            counts.computeIfAbsent(day, ignored -> new EnumMap<>(EvidenceKind.class)).put(kind, count);
            if (count > ((Number) row[17]).intValue()) {
                hasMore.computeIfAbsent(day, ignored -> new EnumMap<>(EvidenceKind.class)).put(kind, true);
            }
        }
        return dates.stream().map(day -> {
            var dayCounts = counts.getOrDefault(day, Map.of());
            return new Day(day, startOfDay(day, zone), startOfDay(day.plusDays(1), zone),
                    new Counts(dayCounts.getOrDefault(EvidenceKind.STAY, 0L), dayCounts.getOrDefault(EvidenceKind.TRIP, 0L),
                            dayCounts.getOrDefault(EvidenceKind.NOTE, 0L), null),
                    evidence.getOrDefault(day, List.of()), hasMore.getOrDefault(day, Map.of()));
        }).toList();
    }

    static SearchSql evidenceSql(UUID userId, TimelineSearchQuery query, ZoneId zone, List<LocalDate> dates,
                                 boolean weatherEnabled) {
        var parameters = parameters(userId, query, dates.getLast(), dates.getFirst().plusDays(1), zone);
        parameters.put("preferNotableWeather", weatherEnabled && query.weather() == null);
        String dayValues = calendarValues(dates, zone, parameters);

        var sources = new ArrayList<String>();
        for (Source source : Source.values()) {
            if (source != Source.WEATHER || weatherEnabled) {
                sources.add(sourceRows(source, query, parameters, true));
            }
        }
        String sql = """
                WITH days(day, start_utc, end_utc) AS (VALUES %s),
                events(day, start_utc, end_utc, kind, cap, id, start_at, end_at, flags, title, snippet, lat, lon,
                       duration_seconds, distance_meters, temperature, rain, snowfall, weather_code) AS (%s),
                daily_events AS (
                    SELECT e.*, GREATEST(e.start_at, e.start_utc) AS clipped_start,
                           CASE WHEN e.duration_seconds = 0 THEN e.start_at
                                WHEN e.end_at IS NOT NULL THEN LEAST(e.end_at, e.end_utc)
                           END AS clipped_end,
                           COUNT(*) OVER by_kind AS event_count,
                           MIN(e.id) FILTER (WHERE (e.flags & %d) <> 0) OVER by_kind AS text_witness,
                           MIN(e.id) FILTER (WHERE (e.flags & ~%d) <> 0) OVER by_kind AS group_witness
                    FROM events e
                    WINDOW by_kind AS (PARTITION BY e.day, e.kind)
                ),
                ranked AS (
                    SELECT *, ROW_NUMBER() OVER (PARTITION BY day, kind ORDER BY
                        COALESCE(id = text_witness OR id = group_witness, FALSE) DESC,
                        (flags <> 0) DESC,
                        CASE WHEN :preferNotableWeather AND kind = 'WEATHER'
                             THEN COALESCE(rain, 0) + COALESCE(snowfall, 0) END DESC NULLS LAST,
                        CASE WHEN :preferNotableWeather AND kind = 'WEATHER'
                             THEN temperature END DESC NULLS LAST,
                        start_at, id) AS rank
                    FROM daily_events
                )
                SELECT day, kind, id, flags, clipped_start, clipped_end, title, snippet, lat, lon,
                       duration_seconds, distance_meters, temperature, rain, snowfall, weather_code, event_count, cap
                FROM ranked WHERE rank <= cap
                ORDER BY day DESC, kind, rank
                """.formatted(dayValues, String.join("\nUNION ALL\n", sources), TEXT, TEXT);
        return new SearchSql(sql, parameters);
    }

    private static String calendarValues(List<LocalDate> dates, ZoneId zone, Map<String, Object> parameters) {
        var rows = new ArrayList<String>();
        for (int i = 0; i < dates.size(); i++) {
            LocalDate date = dates.get(i);
            parameters.put("day" + i, date);
            parameters.put("start" + i, startOfDay(date, zone));
            parameters.put("end" + i, startOfDay(date.plusDays(1), zone));
            rows.add("(CAST(:day%d AS date), CAST(:start%d AS timestamptz), CAST(:end%d AS timestamptz))"
                    .formatted(i, i, i));
        }
        return String.join(", ", rows);
    }

    private static Evidence toEvidence(Object[] row, EvidenceKind kind, TimelineSearchQuery query) {
        int flags = ((Number) row[3]).intValue();
        var matched = new ArrayList<String>();
        if ((flags & TEXT) != 0) {
            matched.add("text");
        }
        if ((flags & STAY) != 0) {
            if (query.places() != null) {
                matched.add("places");
            }
            if (query.stay() != null) {
                matched.add("stay");
            }
        }
        if ((flags & TRIP) != 0) {
            matched.add("trip");
        }
        if ((flags & LABEL) != 0) {
            matched.add("labelIds");
        }
        if ((flags & NOTE) != 0) {
            matched.add("hasNote");
        }
        if ((flags & WEATHER) != 0) {
            matched.add("weather");
        }

        Instant start = TimestampUtils.getInstantSafe(row[4]);
        Instant end = TimestampUtils.getInstantSafe(row[5]);
        var metrics = new LinkedHashMap<String, Number>();
        if (row[10] instanceof Number duration) {
            metrics.put("durationSeconds", duration);
            metrics.put("clippedDurationSeconds", Duration.between(start, end).getSeconds());
        }
        putMetric(metrics, "distanceMeters", row[11]);
        putMetric(metrics, "temperatureC", row[12]);
        putMetric(metrics, "rain", row[13]);
        putMetric(metrics, "snowfall", row[14]);
        putMetric(metrics, "weatherCode", row[15]);

        return new Evidence(kind, ((Number) row[2]).longValue(), null, matched, start, end, (String) row[6], (String) row[7],
                (Double) row[8], (Double) row[9], metrics.isEmpty() ? null : metrics);
    }

    private static void putMetric(Map<String, Number> metrics, String key, Object value) {
        if (value instanceof Number number) {
            metrics.put(key, number);
        }
    }

    private static String sourceRows(Source source, TimelineSearchQuery query, Map<String, Object> parameters,
                                     boolean evidence) {
        String joins = "";
        if (source == Source.STAY && (query.text() != null || query.places() != null)) {
            joins = """
                     LEFT JOIN favorite_locations f ON s.favorite_id = f.id AND f.user_id = :userId
                     LEFT JOIN reverse_geocoding_location g ON s.geocoding_id = g.id
                         AND (g.user_id IS NULL OR g.user_id = :userId)
                    """;
        }
        int base = source.base && !evidence ? BASE : 0;
        String flags = Integer.toString(base);
        if (query.text() != null) {
            flags += switch (source) {
                case STAY -> flag(TEXT, textMatches("s.location_name", "s.visit_name", "f.name", CITY, COUNTRY));
                case NOTE -> flag(TEXT, textMatches("s.title", "s.content_markdown"));
                case LABEL -> flag(TEXT, textMatches("s.name"));
                default -> "";
            };
        }
        flags += switch (source) {
            case STAY -> flag(STAY, stayConditions(query, parameters));
            case TRIP -> flag(TRIP, tripConditions(query, parameters));
            case NOTE -> ((!evidence && query.hasNote() != null) || Boolean.TRUE.equals(query.hasNote())) ? " + " + NOTE : "";
            case LABEL -> flag(LABEL, inList(parameters, "labelIds", "s.id", query.labelIds()));
            case WEATHER -> evidence ? flag(WEATHER, weatherWitness(query, parameters)) : weatherSampleBits(query, parameters);
        };

        if (source == Source.WEATHER && weatherConditions(query).stream().anyMatch(WeatherCondition::sky)) {
            joins += SUN_JOIN;
        }
        if (evidence) {
            // Join the page days before combining sources so point events can use each day's timestamp range.
            String overlapsStart = source.interval() ? source.end + " > d.start_utc" : source.start + " >= d.start_utc";
            joins += " JOIN days d ON " + source.start + " < d.end_utc AND " + overlapsStart;
        }
        String columns = evidence ? "d.day, d.start_utc, d.end_utc, '%s', %d, s.id, ".formatted(source.name(), source.cap) : "";
        columns += "%s AS start_at, %s AS end_at, (%s) AS flags".formatted(source.start, source.end, flags);
        if (evidence) {
            columns += ", " + (source == Source.WEATHER ? weatherTitle(query, parameters) + ", " : "") + source.columns;
        }
        String lowerBound = source.interval() ? source.end + " > :fromUtc" : source.start + " >= :fromUtc";
        String liveNote = source == Source.NOTE ? " AND s.deleted_at IS NULL" : "";
        return "SELECT " + columns + " FROM " + source.table + " s" + joins
                + " WHERE s.user_id = :userId AND " + source.start + " < :toUtc AND " + lowerBound + liveNote;
    }

    private static String flag(int bit, String conditions) {
        return conditions == null ? "" : " + CASE WHEN " + conditions + " THEN " + bit + " ELSE 0 END";
    }

    private static String textMatches(String... columns) {
        return List.of(columns).stream().map(column -> column + " ILIKE :text").collect(Collectors.joining(" OR "));
    }

    private static String stayConditions(TimelineSearchQuery query, Map<String, Object> parameters) {
        var conditions = new ArrayList<String>();
        if (query.places() != null) {
            var places = new ArrayList<String>();
            for (int i = 0; i < query.places().size(); i++) {
                places.add(placeCondition(query.places().get(i), i, parameters));
            }
            conditions.add("(" + String.join(" OR ", places) + ")");
        }
        if (query.stay() != null) {
            addCondition(conditions, parameters, "minStay", query.stay().minDurationSeconds(), "s.stay_duration >=");
        }
        return conditions.isEmpty() ? null : String.join(" AND ", conditions);
    }

    private static String placeCondition(Place place, int index, Map<String, Object> parameters) {
        if (containsNullByte(place.name()) || containsNullByte(place.country())) {
            return "FALSE";
        }
        String parameter = "place" + index;
        return switch (place.type()) {
            case FAVORITE -> {
                parameters.put(parameter, place.id());
                yield "f.id = :" + parameter;
            }
            case GEOCODING -> {
                parameters.put(parameter, place.id());
                yield "g.id = :" + parameter;
            }
            case COUNTRY -> {
                parameters.put(parameter, place.name());
                yield "LOWER(" + COUNTRY + ") = LOWER(:" + parameter + ")";
            }
            case CITY -> {
                parameters.put(parameter, place.name());
                String city = "LOWER(" + CITY + ") = LOWER(:" + parameter + ")";
                if (place.country() != null) {
                    parameters.put(parameter + "Country", place.country());
                    yield "(" + city + " AND LOWER(" + COUNTRY + ") = LOWER(:" + parameter + "Country))";
                }
                yield city;
            }
        };
    }

    private static String tripConditions(TimelineSearchQuery query, Map<String, Object> parameters) {
        if (query.trip() == null) {
            return null;
        }
        var trip = query.trip();
        var conditions = new ArrayList<String>();
        if (trip.types() != null) {
            conditions.add(inList(parameters, "tripTypes", "s.movement_type", trip.types().stream().map(Enum::name).toList()));
        }
        addCondition(conditions, parameters, "minTrip", trip.minDurationSeconds(), "s.trip_duration >=");
        addCondition(conditions, parameters, "minDistance", trip.minDistanceMeters(), "s.distance_meters >=");
        return String.join(" AND ", conditions);
    }

    private static List<WeatherCondition> weatherConditions(TimelineSearchQuery query) {
        return query.weather() == null || query.weather().conditions() == null ? List.of() : query.weather().conditions();
    }

    private static String temperatureRange(TimelineSearchQuery query, Map<String, Object> parameters) {
        var conditions = new ArrayList<String>();
        addCondition(conditions, parameters, "minTemp", query.weather().minTempC(), "s.temperature >=");
        addCondition(conditions, parameters, "maxTemp", query.weather().maxTempC(), "s.temperature <=");
        return conditions.isEmpty() ? "TRUE" : String.join(" AND ", conditions);
    }

    private static String precipitation(TimelineSearchQuery query) {
        var matches = weatherConditions(query).stream().filter(condition -> !condition.sky()).map(WEATHER_MATCHES::get).toList();
        return matches.isEmpty() ? null : "(" + String.join(" OR ", matches) + ")";
    }

    /** What weatherDays needs to know about one sample; daylight is only computed when a sky was asked for. */
    private static String weatherSampleBits(TimelineSearchQuery query, Map<String, Object> parameters) {
        String inRange = temperatureRange(query, parameters);
        String precipitation = precipitation(query);
        String bits = flag(SAMPLE_IN_RANGE, inRange);
        if (precipitation != null) {
            bits += flag(SAMPLE_PRECIPITATION, precipitation + " AND " + inRange);
        }
        var skies = weatherConditions(query).stream().filter(WeatherCondition::sky).toList();
        if (!skies.isEmpty()) {
            bits += flag(SAMPLE_DAYLIGHT, DAYLIGHT);
            for (var sky : skies) {
                bits += flag(SKY_BITS.get(sky), DAYLIGHT + " AND " + WEATHER_MATCHES.get(sky));
            }
        }
        return bits;
    }

    /**
     * A sample that shows why the day matched, by the same rules as weatherDays: precipitation in range, or a
     * daylight sample in range of a sky that most of the day's daylight samples have. Days come from the joined
     * page days (d), so the window counts that day's samples.
     */
    private static String weatherWitness(TimelineSearchQuery query, Map<String, Object> parameters) {
        if (query.weather() == null) {
            return null;
        }
        String inRange = temperatureRange(query, parameters);
        var witnesses = conditionWitnesses(query);
        if (witnesses.isEmpty()) {
            return inRange;
        }
        return "(" + String.join(" OR ", witnesses.values()) + ") AND " + inRange;
    }

    /** Per asked condition, in the query's order, the SQL that makes a sample its witness (temperature aside). */
    private static Map<WeatherCondition, String> conditionWitnesses(TimelineSearchQuery query) {
        var witnesses = new LinkedHashMap<WeatherCondition, String>();
        for (var condition : weatherConditions(query)) {
            String match = WEATHER_MATCHES.get(condition);
            witnesses.put(condition, !condition.sky() ? match
                    : "(" + DAYLIGHT + " AND " + match + " AND COUNT(*) FILTER (WHERE " + DAYLIGHT + " AND " + match
                            + ") OVER (PARTITION BY d.day) * 2 > COUNT(*) FILTER (WHERE " + DAYLIGHT + ") OVER (PARTITION BY d.day))");
        }
        return witnesses;
    }

    /**
     * WEATHER evidence title: the condition this sample was counted for, so a sample that fits several (rain and
     * snow, or a sunny code with measured rain) is named by the one the day matched on. Null without conditions.
     */
    private static String weatherTitle(TimelineSearchQuery query, Map<String, Object> parameters) {
        var witnesses = conditionWitnesses(query);
        if (witnesses.isEmpty()) {
            return "CAST(NULL AS text)";
        }
        String inRange = temperatureRange(query, parameters);
        var cases = new StringBuilder("CASE");
        witnesses.forEach((condition, witness) -> cases.append(" WHEN ").append(witness).append(" AND ").append(inRange)
                .append(" THEN '").append(condition.name()).append("'"));
        return cases.append(" END").toString();
    }

    private static void addCondition(List<String> conditions, Map<String, Object> parameters, String name, Object value,
                                     String expression) {
        if (value != null) {
            parameters.put(name, value);
            conditions.add(expression + " :" + name);
        }
    }

    private static String inList(Map<String, Object> parameters, String name, String column, List<?> values) {
        if (values == null) {
            return null;
        }
        parameters.put(name, values);
        return column + " IN (:" + name + ")";
    }

    private static Map<String, Object> parameters(UUID userId, TimelineSearchQuery query, LocalDate from,
                                                  LocalDate before, ZoneId zone) {
        var params = new LinkedHashMap<String, Object>();
        params.put("userId", userId);
        params.put("fromUtc", startOfDay(from, zone));
        params.put("toUtc", startOfDay(before, zone));
        if (query.text() != null) {
            params.put("text", "%" + query.text().replace("\\", "\\\\").replace("%", "\\%").replace("_", "\\_") + "%");
        }
        return params;
    }

    private static Instant startOfDay(LocalDate date, ZoneId zone) {
        return date.atStartOfDay(zone).toInstant();
    }

    private static boolean containsNullByte(String value) {
        return value != null && value.indexOf('\0') >= 0;
    }

    @SuppressWarnings("unchecked")
    private <T> NativeQuery<T> nativeQuery(String sql, Class<T> resultType, Map<String, Object> parameters) {
        NativeQuery<T> query = entityManager.createNativeQuery(sql, resultType).unwrap(NativeQuery.class);
        parameters.forEach((key, value) -> {
            if (value instanceof List<?> list) {
                query.setParameterList(key, list);
            } else {
                query.setParameter(key, value);
            }
        });
        return query;
    }

    private enum Source {
        STAY("timeline_stays", "s.timestamp", effectiveEnd("s.stay_duration"), STAY_COLUMNS, true, 5),
        TRIP("timeline_trips", "s.timestamp", effectiveEnd("s.trip_duration"), TRIP_COLUMNS, true, 5),
        NOTE("timeline_notes", "s.event_time", NO_END, NOTE_COLUMNS, true, 3),
        LABEL("timeline_labels", "s.start_time", "COALESCE(s.end_time, :toUtc)", LABEL_COLUMNS, false, 5),
        WEATHER("weather_samples", "s.observed_at", NO_END, WEATHER_COLUMNS, false, 1);

        private final String table;
        private final String start;
        private final String end;
        private final String columns;
        private final boolean base;
        private final int cap;

        Source(String table, String start, String end, String columns, boolean base, int cap) {
            this.table = table;
            this.start = start;
            this.end = end;
            this.columns = columns;
            this.base = base;
            this.cap = cap;
        }

        boolean interval() {
            return this == STAY || this == TRIP || this == LABEL;
        }

        private static String effectiveEnd(String duration) {
            return "GREATEST(s.timestamp + make_interval(secs => " + duration + "), s.timestamp + interval '1 microsecond')";
        }
    }
}
