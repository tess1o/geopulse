package org.github.tess1o.geopulse.geocoding.repository;

import io.quarkus.hibernate.orm.panache.PanacheRepository;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.persistence.Query;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.geocoding.model.ReverseGeocodingLocationEntity;
import org.locationtech.jts.geom.Point;

import java.time.Instant;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.HashMap;
import java.util.Optional;
import java.util.UUID;
import java.util.stream.Collectors;

/**
 * Repository for reverse geocoding locations using ultra-simplified schema.
 * Only stores essential fields: coordinates, bounding box, formatted display name, provider, timestamps.
 */
@ApplicationScoped
@Slf4j
public class ReverseGeocodingLocationRepository implements PanacheRepository<ReverseGeocodingLocationEntity> {

    /** Ids per {@code id in ?1} load; padded by Hibernate to at most 16,384 parameters. */
    private static final int ENTITY_ID_CHUNK = 10_000;

    /**
     * Find cached location using comprehensive spatial query with user filtering.
     * Prioritizes user-specific copies over originals.
     * Checks: 1) Request coordinates proximity, 2) Result coordinates proximity, 3) Bounding box containment
     *
     * @param userId The user ID to filter by (returns user-specific and originals)
     * @param requestCoordinates The coordinates to search for
     * @param toleranceMeters Tolerance in meters for spatial matching
     * @return Best matching cached location or null
     */
    public ReverseGeocodingLocationEntity findByRequestCoordinates(UUID userId, Point requestCoordinates, double toleranceMeters) {
        return findByRequestCoordinates(userId, requestCoordinates, toleranceMeters, Double.MAX_VALUE);
    }

    public ReverseGeocodingLocationEntity findByRequestCoordinates(
            UUID userId,
            Point requestCoordinates,
            double toleranceMeters,
            double maxBboxAreaKm2) {
        // Handle null coordinates gracefully
        if (requestCoordinates == null) {
            log.debug("Received null coordinates for user {}, returning null", userId);
            return null;
        }

        String searchQuery = """
                SELECT *
                FROM reverse_geocoding_location
                WHERE (user_id = :userId OR user_id IS NULL)
                  AND (
                    ST_DWithin(result_coordinates::geography, ST_SetSRID(ST_MakePoint(:lon, :lat), 4326)::geography, :tolerance)
                    OR ST_DWithin(request_coordinates::geography, ST_SetSRID(ST_MakePoint(:lon, :lat), 4326)::geography, :tolerance)
                    OR (
                      bounding_box IS NOT NULL
                      AND geopulse_geocoding_bbox_area_km2(bounding_box) <= :maxBboxAreaKm2
                      AND ST_Contains(bounding_box, ST_SetSRID(ST_MakePoint(:lon, :lat), 4326))
                    )
                  )
                ORDER BY
                  CASE WHEN user_id = :userId THEN 0 ELSE 1 END,
                  CASE
                    WHEN ST_DWithin(result_coordinates::geography, ST_SetSRID(ST_MakePoint(:lon, :lat), 4326)::geography, :tolerance)
                      OR ST_DWithin(request_coordinates::geography, ST_SetSRID(ST_MakePoint(:lon, :lat), 4326)::geography, :tolerance)
                    THEN 0
                    ELSE 1
                  END,
                  last_accessed_at DESC
                LIMIT 1
                """;

        @SuppressWarnings("unchecked")
        List<ReverseGeocodingLocationEntity> results = getEntityManager()
                .createNativeQuery(searchQuery, ReverseGeocodingLocationEntity.class)
                .setParameter("userId", userId)
                .setParameter("lon", requestCoordinates.getX())
                .setParameter("lat", requestCoordinates.getY())
                .setParameter("tolerance", toleranceMeters)
                .setParameter("maxBboxAreaKm2", maxBboxAreaKm2)
                .getResultList();

        if (!results.isEmpty()) {
            ReverseGeocodingLocationEntity result = results.getFirst();
            // Update last accessed time asynchronously to prevent deadlocks
            updateAccessTimestampAsync(result.getId());

            log.debug("Found cached location for user {}: provider={}, isUserSpecific={}",
                    userId, result.getProviderName(), result.getUser() != null);
            return result;
        }

        log.debug("No cached location found for user {} within configured tolerance", userId);
        return null;
    }

    /**
     * Find ORIGINAL cached location by exact request coordinates.
     * CRITICAL: Only returns originals (user_id IS NULL), never user-specific copies.
     * Used by cacheGeocodingResult() to update existing originals without creating duplicates.
     *
     * Uses ST_Equals for proper PostGIS geometry comparison (JPA equality doesn't work for geometry types).
     *
     * @param requestCoordinates The exact coordinates to search for
     * @return Original cached location or null (never returns user-specific copies)
     */
    public ReverseGeocodingLocationEntity findOriginalByExactCoordinates(Point requestCoordinates) {
        if (requestCoordinates == null) {
            return null;
        }

        // CRITICAL: Must use ST_Equals for PostGIS geometry comparison
        // JPA equality (find("requestCoordinates = ?1")) doesn't work for geometry types
        String query = """
                SELECT *
                FROM reverse_geocoding_location
                WHERE ST_Equals(request_coordinates, ST_SetSRID(ST_MakePoint(:lon, :lat), 4326))
                  AND user_id IS NULL
                LIMIT 1
                """;

        @SuppressWarnings("unchecked")
        List<ReverseGeocodingLocationEntity> results = getEntityManager()
                .createNativeQuery(query, ReverseGeocodingLocationEntity.class)
                .setParameter("lon", requestCoordinates.getX())
                .setParameter("lat", requestCoordinates.getY())
                .getResultList();

        return results.isEmpty() ? null : results.get(0);
    }

    /**
     * Update access timestamp asynchronously in a separate transaction to prevent deadlocks.
     * This is a non-critical operation that shouldn't block the main geocoding flow.
     */
    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public void updateAccessTimestampAsync(Long entityId) {
        try {
            getEntityManager()
                    .createQuery("UPDATE ReverseGeocodingLocationEntity r SET r.lastAccessedAt = :now WHERE r.id = :id")
                    .setParameter("now", Instant.now())
                    .setParameter("id", entityId)
                    .executeUpdate();
        } catch (Exception e) {
            // Silently ignore - timestamp updates are non-critical
        }
    }

    /**
     * True batch find cached locations for multiple coordinates with user filtering.
     * Processes in smaller chunks to avoid transaction timeouts on large batches.
     * Prioritizes user-specific copies over originals.
     *
     * @param userId The user ID to filter by
     * @param coordinates List of coordinates to search for
     * @param toleranceMeters Tolerance in meters for spatial matching
     * @return Map of coordinate string (lon,lat) to cached location entity
     */
    public Map<String, ReverseGeocodingLocationEntity> findByCoordinatesBatchReal(
            UUID userId, List<Point> coordinates, double toleranceMeters) {
        return findByCoordinatesBatchReal(userId, coordinates, toleranceMeters, Double.MAX_VALUE);
    }

    public Map<String, ReverseGeocodingLocationEntity> findByCoordinatesBatchReal(
            UUID userId, List<Point> coordinates, double toleranceMeters, double maxBboxAreaKm2) {

        if (coordinates == null || coordinates.isEmpty()) {
            return Map.of();
        }

        // Coordinates are bound as two float8 arrays, so one statement covers a whole rebuild in the
        // common case (36k stays resolve in about 1.5 s); the cap only bounds a pathological input.
        final int BATCH_SIZE = 50_000;
        Map<String, ReverseGeocodingLocationEntity> finalResultMap = new HashMap<>();
        int totalPoints = coordinates.size();

        log.debug("Starting batch geocoding lookup for user {} with {} coordinates in batches of {}",
                userId, totalPoints, BATCH_SIZE);

        for (int i = 0; i < totalPoints; i += BATCH_SIZE) {
            int end = Math.min(i + BATCH_SIZE, totalPoints);
            List<Point> batchPoints = coordinates.subList(i, end);

            log.debug("Processing geocoding batch {}/{} ({} coordinates) for user {}",
                    (i / BATCH_SIZE) + 1, (totalPoints + BATCH_SIZE - 1) / BATCH_SIZE, batchPoints.size(), userId);

            Map<String, ReverseGeocodingLocationEntity> batchResults = findForBatch(
                    userId,
                    batchPoints,
                    toleranceMeters,
                    maxBboxAreaKm2
            );
            finalResultMap.putAll(batchResults);

            log.debug("Batch {}/{} complete: found {} cached results for user {}",
                    (i / BATCH_SIZE) + 1, (totalPoints + BATCH_SIZE - 1) / BATCH_SIZE, batchResults.size(), userId);
        }

        log.info("Batch geocoding complete for user {}: found {} cached results for {} total coordinates",
                userId, finalResultMap.size(), totalPoints);

        return finalResultMap;
    }

    private Map<String, ReverseGeocodingLocationEntity> findForBatch(
            UUID userId, List<Point> batchPoints, double toleranceMeters, double maxBboxAreaKm2) {

        // Input coordinates travel as two float8 arrays: one short statement with five parameters
        // instead of a VALUES list with two parameters per point (4,000 per 1,000-point batch).
        double[] longitudes = new double[batchPoints.size()];
        double[] latitudes = new double[batchPoints.size()];
        for (int i = 0; i < batchPoints.size(); i++) {
            Point point = batchPoints.get(i);
            longitudes[i] = point.getX();
            latitudes[i] = point.getY();
        }

        // Step 1: Get matching geocoding IDs and their corresponding input coordinates.
        String matchingQuery = INPUT_COORDS_CTE + """
                SELECT DISTINCT ON (ic.input_lon, ic.input_lat)
                       r.id, ic.input_lon, ic.input_lat
                """ + MATCHED_PLACE_FROM + """
                ORDER BY ic.input_lon, ic.input_lat
                """;

        var matchingQueryExec = bindMatchParameters(getEntityManager().createNativeQuery(matchingQuery),
                userId, longitudes, latitudes, toleranceMeters, maxBboxAreaKm2);

        // Set query timeout to 60 seconds (instead of default 7 minute transaction timeout)
        // This allows faster failure and retry if needed
        matchingQueryExec.setHint("jakarta.persistence.query.timeout", 60000);

        @SuppressWarnings("unchecked")
        List<Object[]> matchingResults = matchingQueryExec.getResultList();

        return loadMatchedEntities(matchingResults);
    }

    /** Id and display name of a cached place: all the timeline's location resolution reads. */
    public record CachedPlace(long id, String displayName) {
    }

    /**
     * The cached place each coordinate resolves to, with the same matching and priority as
     * {@link #findByCoordinatesBatchReal}, as (id, display name) read in the matching statement
     * itself. No entities are loaded: a full rebuild resolves tens of thousands of stays, and
     * materialising each entity (three geometries) dominated its CPU and heap.
     *
     * @return map of coordinate key ({@code lon + "," + lat}) to the matched place
     */
    public Map<String, CachedPlace> findPlacesByCoordinatesBatch(
            UUID userId, List<Point> coordinates, double toleranceMeters, double maxBboxAreaKm2) {
        if (coordinates == null || coordinates.isEmpty()) {
            return Map.of();
        }
        String query = INPUT_COORDS_CTE + """
                SELECT ic.input_lon, ic.input_lat, g.id, g.display_name
                """ + MATCHED_PLACE_FROM + """
                JOIN reverse_geocoding_location g ON g.id = r.id
                """;
        Map<String, CachedPlace> places = new HashMap<>(coordinates.size() * 2);
        for (int i = 0; i < coordinates.size(); i += PLACE_BATCH_SIZE) {
            List<Point> batch = coordinates.subList(i, Math.min(i + PLACE_BATCH_SIZE, coordinates.size()));
            double[] longitudes = new double[batch.size()];
            double[] latitudes = new double[batch.size()];
            for (int j = 0; j < batch.size(); j++) {
                longitudes[j] = batch.get(j).getX();
                latitudes[j] = batch.get(j).getY();
            }
            var exec = bindMatchParameters(getEntityManager().createNativeQuery(query),
                    userId, longitudes, latitudes, toleranceMeters, maxBboxAreaKm2);
            exec.setHint("jakarta.persistence.query.timeout", 60000);
            @SuppressWarnings("unchecked")
            List<Object[]> rows = exec.getResultList();
            for (Object[] row : rows) {
                places.put(row[0] + "," + row[1],
                        new CachedPlace(((Number) row[2]).longValue(), (String) row[3]));
            }
        }
        return places;
    }

    private static jakarta.persistence.Query bindMatchParameters(jakarta.persistence.Query query, UUID userId,
            double[] longitudes, double[] latitudes, double toleranceMeters, double maxBboxAreaKm2) {
        return query
                .setParameter("userId", userId)
                .setParameter("tolerance", toleranceMeters)
                .setParameter("maxBboxAreaKm2", maxBboxAreaKm2)
                .setParameter("longitudes", longitudes)
                .setParameter("latitudes", latitudes);
    }

    /** Coordinates per matching statement; one statement covers a typical full rebuild. */
    private static final int PLACE_BATCH_SIZE = 50_000;

    /** The input coordinates, bound as two float8 arrays (five parameters whatever the size). */
    private static final String INPUT_COORDS_CTE = """
            WITH input_coords AS (
                SELECT ST_SetSRID(ST_MakePoint(c.lon, c.lat), 4326) AS input_point,
                       c.lon AS input_lon, c.lat AS input_lat
                FROM unnest(CAST(:longitudes AS float8[]), CAST(:latitudes AS float8[])) AS c(lon, lat)
            )
            """;

    /**
     * One matched place {@code r.id} per input coordinate: the user's own copies before originals,
     * point matches before bounding-box matches, then the most recently used. User-specific and
     * original branches are split so PostgreSQL can use partial indexes on user_id more
     * effectively than a single OR predicate.
     */
    private static final String MATCHED_PLACE_FROM = """
                FROM input_coords ic
                CROSS JOIN LATERAL (
                    SELECT candidate.id
                    FROM (
                        SELECT r.id, 0 AS user_priority, r.last_accessed_at,
                               CASE
                                 WHEN ST_DWithin(r.result_coordinates::geography, ic.input_point::geography, :tolerance)
                                   OR ST_DWithin(r.request_coordinates::geography, ic.input_point::geography, :tolerance)
                                 THEN 0
                                 ELSE 1
                               END AS match_priority
                        FROM reverse_geocoding_location r
                        WHERE r.user_id = :userId
                          AND (
                            ST_DWithin(r.result_coordinates::geography, ic.input_point::geography, :tolerance)
                            OR ST_DWithin(r.request_coordinates::geography, ic.input_point::geography, :tolerance)
                            OR (
                              r.bounding_box IS NOT NULL
                              AND geopulse_geocoding_bbox_area_km2(r.bounding_box) <= :maxBboxAreaKm2
                              AND ST_Contains(r.bounding_box, ic.input_point)
                            )
                          )

                        UNION ALL

                        SELECT r.id, 1 AS user_priority, r.last_accessed_at,
                               CASE
                                 WHEN ST_DWithin(r.result_coordinates::geography, ic.input_point::geography, :tolerance)
                                   OR ST_DWithin(r.request_coordinates::geography, ic.input_point::geography, :tolerance)
                                 THEN 0
                                 ELSE 1
                               END AS match_priority
                        FROM reverse_geocoding_location r
                        WHERE r.user_id IS NULL
                          AND (
                            ST_DWithin(r.result_coordinates::geography, ic.input_point::geography, :tolerance)
                            OR ST_DWithin(r.request_coordinates::geography, ic.input_point::geography, :tolerance)
                            OR (
                              r.bounding_box IS NOT NULL
                              AND geopulse_geocoding_bbox_area_km2(r.bounding_box) <= :maxBboxAreaKm2
                              AND ST_Contains(r.bounding_box, ic.input_point)
                            )
                          )
                    ) candidate
                    ORDER BY candidate.user_priority, candidate.match_priority, candidate.last_accessed_at DESC
                    LIMIT 1
                ) r
                """;

    /** Step 2 of {@link #findByCoordinatesBatchReal}: the full entities for (id, lon, lat) matches. */
    private Map<String, ReverseGeocodingLocationEntity> loadMatchedEntities(List<Object[]> matchingResults) {
        if (matchingResults.isEmpty()) {
            return Map.of();
        }

        // Step 2: Get all matching entities in a single query and build coordinate mapping
        Map<Long, List<String>> idToCoordListMap = new HashMap<>(); // One ID can map to multiple coordinates

        for (Object[] row : matchingResults) {
            Long id = ((Number) row[0]).longValue();
            Double inputLon = (Double) row[1];
            Double inputLat = (Double) row[2];
            String coordKey = inputLon + "," + inputLat;

            idToCoordListMap.computeIfAbsent(id, k -> new ArrayList<>()).add(coordKey);
        }

        // Get unique IDs for the query (removes duplicates)
        List<Long> uniqueGeocodingIds = new ArrayList<>(idToCoordListMap.keySet());

        // Load the entities in IN-list chunks: Hibernate pads an IN list to the next power of two, and
        // a PostgreSQL statement takes at most 65,535 parameters (36k ids would pad to 65,536).
        List<ReverseGeocodingLocationEntity> entities = new ArrayList<>(uniqueGeocodingIds.size());
        for (int i = 0; i < uniqueGeocodingIds.size(); i += ENTITY_ID_CHUNK) {
            entities.addAll(find("id in ?1",
                    uniqueGeocodingIds.subList(i, Math.min(i + ENTITY_ID_CHUNK, uniqueGeocodingIds.size()))).list());
        }

        // Build result map
        Map<String, ReverseGeocodingLocationEntity> resultMap = new HashMap<>();
        for (ReverseGeocodingLocationEntity entity : entities) {
            List<String> coordKeys = idToCoordListMap.get(entity.getId());
            if (coordKeys != null) {
                // One entity can serve multiple input coordinates
                for (String coordKey : coordKeys) {
                    resultMap.put(coordKey, entity);
                }
            }
        }

        log.debug("Batch geocoding found {} cached results", resultMap.size());

        return resultMap;
    }

    /**
     * Get distinct provider names from the database.
     * Returns all providers that have data, regardless of current configuration.
     *
     * @return List of distinct provider names
     */
    public List<String> findDistinctProviderNames() {
        String queryStr = "SELECT DISTINCT r.providerName FROM ReverseGeocodingLocationEntity r ORDER BY r.providerName";

        @SuppressWarnings("unchecked")
        List<String> results = getEntityManager().createQuery(queryStr, String.class).getResultList();

        return results;
    }

    /**
     * Find geocoding entities for user management page.
     * Shows only entities relevant to the user:
     * - Entities referenced by user's timeline stays (originals or user-specific)
     * - Entities belonging to user (orphaned customizations)
     *
     * @param userId User ID
     * @param providerName Filter by provider (optional)
     * @param city Filter by city (optional)
     * @param country Filter by country (optional)
     * @param searchTerm Search in display name (optional)
     * @param page Page number (1-based)
     * @param limit Page size
     * @param sortField Field to sort by (optional, default lastAccessedAt)
     * @param sortOrder Sort order (asc or desc, default desc)
     * @return List of geocoding entities relevant to user
     */
    public List<ReverseGeocodingLocationEntity> findForUserManagementPage(
            UUID userId, String providerName, String city, String country,
            String searchTerm, int page, int limit, String sortField, String sortOrder) {

        // Get geocoding IDs used in user's timeline stays
        String timelineGeocodingIdsSql = """
            SELECT DISTINCT ts.geocoding_id
            FROM timeline_stays ts
            WHERE ts.user_id = :userId
              AND ts.geocoding_id IS NOT NULL
            """;

        Query timelineQuery = getEntityManager().createNativeQuery(timelineGeocodingIdsSql);
        timelineQuery.setParameter("userId", userId);

        @SuppressWarnings("unchecked")
        List<Object> rawResults = timelineQuery.getResultList();
        List<Long> timelineGeocodingIds = rawResults.stream()
            .map(id -> ((Number) id).longValue())
            .collect(Collectors.toList());

        // Build HQL query: (used in timeline) OR (belongs to user)
        StringBuilder hql = new StringBuilder("""
            FROM ReverseGeocodingLocationEntity r
            WHERE (
                (r.id IN :timelineIds) OR
                (r.user.id = :userId)
            )
            """);

        // Apply filters
        if (providerName != null && !providerName.isBlank()) {
            hql.append(" AND r.providerName = :providerName");
        }
        if (city != null && !city.isBlank()) {
            hql.append(" AND r.city = :city");
        }
        if (country != null && !country.isBlank()) {
            hql.append(" AND r.country = :country");
        }
        if (searchTerm != null && !searchTerm.isBlank()) {
            hql.append(" AND (LOWER(r.displayName) LIKE LOWER(:searchTerm) OR LOWER(r.city) LIKE LOWER(:searchTerm) OR LOWER(r.country) LIKE LOWER(:searchTerm))");
        }

        // Add ordering with validated sort field
        String validSortField = validateSortField(sortField);
        String validSortOrder = sortOrder != null && sortOrder.equalsIgnoreCase("asc") ? "ASC" : "DESC";
        hql.append(" ORDER BY r.").append(validSortField).append(" ").append(validSortOrder);

        // Build query
        Query dataQuery = getEntityManager().createQuery("SELECT r " + hql.toString(), ReverseGeocodingLocationEntity.class);
        dataQuery.setParameter("userId", userId);
        dataQuery.setParameter("timelineIds", timelineGeocodingIds.isEmpty() ? List.of(-1L) : timelineGeocodingIds);

        if (providerName != null && !providerName.isBlank()) {
            dataQuery.setParameter("providerName", providerName);
        }
        if (city != null && !city.isBlank()) {
            dataQuery.setParameter("city", city);
        }
        if (country != null && !country.isBlank()) {
            dataQuery.setParameter("country", country);
        }
        if (searchTerm != null && !searchTerm.isBlank()) {
            dataQuery.setParameter("searchTerm", "%" + searchTerm + "%");
        }

        // Apply pagination
        dataQuery.setFirstResult((page - 1) * limit);
        dataQuery.setMaxResults(limit);

        @SuppressWarnings("unchecked")
        List<ReverseGeocodingLocationEntity> results = dataQuery.getResultList();

        return results;
    }

    /**
     * Count geocoding entities for user management page.
     *
     * @param userId User ID
     * @param providerName Filter by provider (optional)
     * @param city Filter by city (optional)
     * @param country Filter by country (optional)
     * @param searchTerm Search in display name (optional)
     * @return Count of geocoding entities relevant to user
     */
    public long countForUserManagementPage(
            UUID userId, String providerName, String city, String country, String searchTerm) {

        // Get geocoding IDs used in user's timeline stays
        String timelineGeocodingIdsSql = """
            SELECT DISTINCT ts.geocoding_id
            FROM timeline_stays ts
            WHERE ts.user_id = :userId
              AND ts.geocoding_id IS NOT NULL
            """;

        Query timelineQuery = getEntityManager().createNativeQuery(timelineGeocodingIdsSql);
        timelineQuery.setParameter("userId", userId);

        @SuppressWarnings("unchecked")
        List<Object> rawResults = timelineQuery.getResultList();
        List<Long> timelineGeocodingIds = rawResults.stream()
            .map(id -> ((Number) id).longValue())
            .collect(Collectors.toList());

        // Build HQL count query
        StringBuilder hql = new StringBuilder("""
            SELECT COUNT(r) FROM ReverseGeocodingLocationEntity r
            WHERE (
                (r.id IN :timelineIds) OR
                (r.user.id = :userId)
            )
            """);

        // Apply filters
        if (providerName != null && !providerName.isBlank()) {
            hql.append(" AND r.providerName = :providerName");
        }
        if (city != null && !city.isBlank()) {
            hql.append(" AND r.city = :city");
        }
        if (country != null && !country.isBlank()) {
            hql.append(" AND r.country = :country");
        }
        if (searchTerm != null && !searchTerm.isBlank()) {
            hql.append(" AND (LOWER(r.displayName) LIKE LOWER(:searchTerm) OR LOWER(r.city) LIKE LOWER(:searchTerm) OR LOWER(r.country) LIKE LOWER(:searchTerm))");
        }

        // Build query
        Query countQuery = getEntityManager().createQuery(hql.toString());
        countQuery.setParameter("userId", userId);
        countQuery.setParameter("timelineIds", timelineGeocodingIds.isEmpty() ? List.of(-1L) : timelineGeocodingIds);

        if (providerName != null && !providerName.isBlank()) {
            countQuery.setParameter("providerName", providerName);
        }
        if (city != null && !city.isBlank()) {
            countQuery.setParameter("city", city);
        }
        if (country != null && !country.isBlank()) {
            countQuery.setParameter("country", country);
        }
        if (searchTerm != null && !searchTerm.isBlank()) {
            countQuery.setParameter("searchTerm", "%" + searchTerm + "%");
        }

        return (Long) countQuery.getSingleResult();
    }

    /**
     * Validate and return safe sort field name.
     */
    private String validateSortField(String sortField) {
        if (sortField == null || sortField.isBlank()) {
            return "lastAccessedAt";
        }

        return switch (sortField.toLowerCase(Locale.ROOT)) {
            case "displayname" -> "displayName";
            case "city" -> "city";
            case "country" -> "country";
            case "providername" -> "providerName";
            case "createdat" -> "createdAt";
            case "lastaccessedat" -> "lastAccessedAt";
            default -> "lastAccessedAt";
        };
    }

    /**
     * Find geocoding locations by display name containing a search term (for location analytics search).
     * Returns up to 'limit' results ordered by last accessed time.
     * Searches the rows visible to the user: their own copies and the shared rows their stays or corrections use.
     *
     * @param userId User ID to filter by
     * @param searchTerm Search term to match in displayName (case-insensitive)
     * @param limit Maximum number of results
     * @return List of matching geocoding locations
     */
    @SuppressWarnings("unchecked")
    public List<ReverseGeocodingLocationEntity> findByDisplayNameContaining(UUID userId, String searchTerm, int limit) {
        return getEntityManager().createNativeQuery("SELECT g.* FROM reverse_geocoding_location g WHERE "
                        + visibleToUser("g") + " AND LOWER(g.display_name) LIKE LOWER(:searchTerm)"
                        + " ORDER BY g.last_accessed_at DESC LIMIT :limit",
                        ReverseGeocodingLocationEntity.class)
                .setParameter("userId", userId)
                .setParameter("searchTerm", "%" + searchTerm + "%")
                .setParameter("limit", limit)
                .getResultList();
    }

    /**
     * A geocoding row the user may see: their own copy, or a shared row their own stays or corrections use. Any other
     * shared row was requested for another user's stay, so it is reported as missing rather than forbidden.
     */
    public Optional<ReverseGeocodingLocationEntity> findVisibleToUser(UUID userId, Long id) {
        if (id == null) {
            return Optional.empty();
        }
        ReverseGeocodingLocationEntity entity = findById(id);
        if (entity == null || (!entity.isOwnedBy(userId) && !(entity.isOriginal() && isReferencedByUser(userId, id)))) {
            return Optional.empty();
        }
        return Optional.of(entity);
    }

    private boolean isReferencedByUser(UUID userId, long id) {
        return (Boolean) getEntityManager()
                .createNativeQuery("SELECT " + GeocodingReferences.referencedByUser("CAST(:id AS bigint)"))
                .setParameter("userId", userId)
                .setParameter("id", id)
                .getSingleResult();
    }

    private static String visibleToUser(String alias) {
        return "(" + alias + ".user_id = :userId OR (" + alias + ".user_id IS NULL AND "
                + GeocodingReferences.referencedByUser(alias + ".id") + "))";
    }
}
