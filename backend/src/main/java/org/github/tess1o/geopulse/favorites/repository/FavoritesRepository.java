package org.github.tess1o.geopulse.favorites.repository;

import io.quarkus.hibernate.orm.panache.PanacheRepository;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.favorites.model.FavoriteLocationType;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;
import org.hibernate.query.NativeQuery;
import org.hibernate.type.StandardBasicTypes;
import org.locationtech.jts.geom.Point;

import java.time.Instant;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.time.temporal.ChronoUnit;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Map;
import java.util.HashMap;
import java.util.Collection;
import java.util.Optional;
import java.util.UUID;


@ApplicationScoped
public class FavoritesRepository implements PanacheRepository<FavoritesEntity> {

    private final EntityManager em;

    private static final int BATCH_SIZE = 50_000;
    /** Ids per {@code id in ?1} load; padded by Hibernate to at most 16,384 parameters. */
    private static final int ENTITY_ID_CHUNK = 10_000;
    /** A favorite's validity period, half-open, contains the {@code :at} parameter. */
    private static final String VALID_AT =
            "(valid_from IS NULL OR valid_from <= :at) AND (valid_until IS NULL OR :at < valid_until)";

    @Inject
    public FavoritesRepository(EntityManager em) {
        this.em = em;
    }

    public List<FavoritesEntity> findByUserId(UUID userId) {
        return list("user.id", userId);
    }

    /** Every version of the user's favorite areas. */
    public List<FavoritesEntity> findAreasByUserId(UUID userId) {
        return list("user.id = ?1 and type = ?2", userId, FavoriteLocationType.AREA);
    }

    /** The versions of one of the user's places, oldest period first (an unbounded start first of all). */
    public List<FavoritesEntity> findByHistoryId(UUID userId, UUID historyId) {
        return list("user.id = ?1 and historyId = ?2 order by validFrom nulls first, id", userId, historyId);
    }

    /** A version with the revision its history had when the version was read. */
    public record VersionAtRevision(FavoritesEntity version, long revision) {
    }

    /**
     * The user's versions with the revisions of their histories, read in one statement: separate reads could pair a
     * version with the revision of a later edit it does not show, and an edit checked against that revision would
     * then overwrite the change unseen.
     *
     * @param historyIds the histories to read; null for all of the user's
     */
    public List<VersionAtRevision> findWithRevisions(UUID userId, Collection<UUID> historyIds) {
        if (historyIds != null && historyIds.isEmpty()) {
            return List.of();
        }
        NativeQuery<?> query = em.createNativeQuery("""
                        SELECT {f.*}, h.revision AS revision
                        FROM favorite_locations f JOIN favorite_history h ON h.id = f.history_id
                        WHERE f.user_id = :userId %s
                        ORDER BY f.valid_from NULLS FIRST, f.id
                        """.formatted(historyIds == null ? "" : "AND f.history_id IN (:historyIds)"))
                .unwrap(NativeQuery.class)
                .addEntity("f", FavoritesEntity.class)
                .addScalar("revision", StandardBasicTypes.LONG)
                .setParameter("userId", userId);
        if (historyIds != null) {
            query.setParameterList("historyIds", historyIds);
        }
        List<VersionAtRevision> versions = new ArrayList<>();
        for (Object row : query.getResultList()) {
            Object[] columns = (Object[]) row;
            versions.add(new VersionAtRevision((FavoritesEntity) columns[0], (Long) columns[1]));
        }
        return versions;
    }

    public long countByUserId(UUID userId) {
        return count("user.id", userId);
    }

    public Optional<FavoritesEntity> findByIdAndUserId(Long id, UUID userId) {
        return find("id = ?1 and user.id = ?2", id, userId).firstResultOptional();
    }

    public List<FavoritesEntity> findByIdsAndUserId(Collection<Long> ids, UUID userId) {
        if (ids == null || ids.isEmpty()) {
            return List.of();
        }
        return find("user.id = ?1 and id in ?2", userId, ids).list();
    }

    /** The favorite valid at {@code at} that names the point, as {@link #findAllByPoint} orders them. */
    public Optional<FavoritesEntity> findByPoint(UUID userId, Point point, Instant at, int maxDistanceFromPoint,
                                                 int maxDistanceFromArea) {
        List<FavoritesEntity> matches = findAllByPoint(userId, point, at, maxDistanceFromPoint, maxDistanceFromArea);
        if (!matches.isEmpty()) {
            return Optional.of(matches.getFirst());
        }
        return Optional.empty();
    }

    /**
     * Find all favorites that apply to a point. Point favorites are matched by
     * distance; area favorites are matched by containment or a small boundary
     * tolerance. Unlike findByPoint, this preserves overlapping favorites for
     * callers that need to present the ambiguity to the user.
     * <p>
     * Ordered as {@link #findByPointsBatch} picks: covering areas, then areas within the boundary tolerance, then
     * points; nearest first; among equals the smallest, then the oldest. A single lookup and a timeline rebuild
     * then name a place the same way.
     * <p>
     * With {@code at}, only the favorites valid at that instant; with null, every version of every favorite.
     */
    public List<FavoritesEntity> findAllByPoint(UUID userId, Point point, Instant at, int maxDistanceFromPoint,
                                                int maxDistanceFromArea) {
        String query = """
                SELECT *
                FROM favorite_locations
                WHERE user_id = :userId %s
                  AND ((
                    type = 'POINT'
                    AND ST_DWithin(
                        geometry::geography,
                        ST_SetSRID(ST_MakePoint(:lon, :lat), 4326)::geography,
                        :maxDistanceFromPoint
                    )
                )
                OR (
                    type = 'AREA'
                    AND (
                        ST_Covers(geometry, ST_SetSRID(ST_MakePoint(:lon, :lat), 4326))
                        OR ST_DWithin(
                            ST_Boundary(geometry)::geography,
                            ST_SetSRID(ST_MakePoint(:lon, :lat), 4326)::geography,
                            :maxDistanceFromArea
                        )
                    )
                ))
                ORDER BY
                    CASE
                        WHEN type = 'AREA' AND ST_Covers(geometry, ST_SetSRID(ST_MakePoint(:lon, :lat), 4326)) THEN 1
                        WHEN type = 'AREA' THEN 2
                        ELSE 3
                    END,
                    ST_Distance(geometry::geography, ST_SetSRID(ST_MakePoint(:lon, :lat), 4326)::geography),
                    ST_Area(geometry),
                    id
                """.formatted(at == null ? "" : "AND " + VALID_AT);

        var nativeQuery = em.createNativeQuery(query, FavoritesEntity.class);
        if (at != null) {
            nativeQuery.setParameter("at", OffsetDateTime.ofInstant(at, ZoneOffset.UTC));
        }
        @SuppressWarnings("unchecked")
        List<FavoritesEntity> resultList = nativeQuery
                .setParameter("lon", point.getX())
                .setParameter("lat", point.getY())
                .setParameter("userId", userId)
                .setParameter("maxDistanceFromPoint", maxDistanceFromPoint)
                .setParameter("maxDistanceFromArea", maxDistanceFromArea)
                .getResultList();

        return resultList;
    }

    /**
     * Find existing favorites by user, name and location for duplicate detection during import.
     * Uses spatial tolerance to detect near-duplicates.
     * 
     * @param userId The user ID
     * @param name The favorite name
     * @param geometry The geometry (Point or Polygon)
     * @return List of potential duplicate favorites
     */
    public List<FavoritesEntity> findByUserAndNameAndLocation(UUID userId, String name, Point geometry) {
        // Use small spatial tolerance (~10 meters) for duplicate detection
        String query = """
                SELECT f.* FROM favorite_locations f
                WHERE f.user_id = :userId 
                AND f.name = :name
                AND ST_DWithin(f.geometry::geography, (:geometry)::geography, 10)
                """;
        
        @SuppressWarnings("unchecked")
        List<FavoritesEntity> results = em.createNativeQuery(query, FavoritesEntity.class)
                .setParameter("userId", userId)
                .setParameter("name", name)
                .setParameter("geometry", geometry)
                .getResultList();
                
        return results;
    }

    /**
     * The dates the user's favorites start or stop applying, in microseconds since the epoch (the database's precision,
     * as {@link #findByPointsBatch} compares them), ascending and distinct: between two of them the same favorites
     * apply. None for a user whose favorites all apply at all times.
     */
    public long[] periodBoundsMicros(UUID userId) {
        List<?> rows = em.createNativeQuery("""
                        SELECT valid_from AS bound FROM favorite_locations WHERE user_id = :userId AND valid_from IS NOT NULL
                        UNION
                        SELECT valid_until FROM favorite_locations WHERE user_id = :userId AND valid_until IS NOT NULL
                        ORDER BY bound
                        """)
                .setParameter("userId", userId)
                .getResultList();
        long[] bounds = new long[rows.size()];
        for (int i = 0; i < bounds.length; i++) {
            bounds[i] = ChronoUnit.MICROS.between(Instant.EPOCH, TimestampUtils.getInstantSafe(rows.get(i)));
        }
        return bounds;
    }

    /**
     * Batch find favorites by multiple points with spatial matching: for each point, the favorite valid at its instant
     * that names it, ordered as in {@link #findAllByPoint}. One SQL query per {@value #BATCH_SIZE} points instead of
     * one per point.
     *
     * @param userId               User ID for favorite location lookup
     * @param points               Points to search for
     * @param instants             When each point was visited, in the same order; favorites not valid then are skipped
     * @param maxDistanceFromPoint Maximum distance in meters for POINT favorites
     * @param maxDistanceFromArea  Maximum distance in meters for AREA favorites
     * @return the favorite of each point, in the order of {@code points}; null where none matches
     */
    public List<FavoritesEntity> findByPointsBatch(UUID userId, List<Point> points, List<Instant> instants,
                                                   int maxDistanceFromPoint, int maxDistanceFromArea) {
        if (points.size() != instants.size()) {
            throw new IllegalArgumentException("Each point needs its instant");
        }
        List<FavoritesEntity> results = new ArrayList<>(Collections.nCopies(points.size(), null));
        for (int i = 0; i < points.size(); i += BATCH_SIZE) {
            int end = Math.min(i + BATCH_SIZE, points.size());
            List<FavoritesEntity> batch = findFavoritesForBatch(userId, points.subList(i, end), instants.subList(i, end),
                    maxDistanceFromPoint, maxDistanceFromArea);
            for (int j = 0; j < batch.size(); j++) {
                results.set(i + j, batch.get(j));
            }
        }
        return results;
    }

    private List<FavoritesEntity> findFavoritesForBatch(UUID userId, List<Point> batchPoints, List<Instant> batchInstants,
                                                        int maxDistanceFromPoint, int maxDistanceFromArea) {
        // Input coordinates travel as float8 arrays and instants as microseconds since the epoch (PostgreSQL's own
        // timestamp precision, so the validity bounds compare exactly) instead of a VALUES list.
        double[] longitudes = new double[batchPoints.size()];
        double[] latitudes = new double[batchPoints.size()];
        long[] instantMicros = new long[batchPoints.size()];
        for (int j = 0; j < batchPoints.size(); j++) {
            Point point = batchPoints.get(j);
            longitudes[j] = point.getX();
            latitudes[j] = point.getY();
            instantMicros[j] = ChronoUnit.MICROS.between(Instant.EPOCH, batchInstants.get(j));
        }

        // Step 1: Get the matching favorite ID of each input, by its position.
        // Each coordinate probes the (user_id, geometry) GiST index with a bounding box (&&) that is a
        // superset of both distance limits, then applies the exact geography predicates. The geography
        // casts alone can't use a geometry index, so a plain cross join compared every coordinate with
        // every favorite (40k stays x 1.2k favorites took minutes). The box is padded 10% beyond the
        // longest meridian/parallel degree; longitude padding is capped at 89 degrees latitude, and a
        // favorite across the antimeridian from a stay is not matched.
        String matchingQuery = """
                WITH input_coords AS (
                    SELECT c.ord, ST_SetSRID(ST_MakePoint(c.lon, c.lat), 4326) AS input_point,
                           c.lat AS input_lat,
                           TIMESTAMPTZ 'epoch' + c.at_us * INTERVAL '1 microsecond' AS input_at,
                           GREATEST(CAST(:maxDistanceFromPoint AS float8), CAST(:maxDistanceFromArea AS float8)) * 1.1 AS reach
                    FROM unnest(CAST(:longitudes AS float8[]), CAST(:latitudes AS float8[]), CAST(:instants AS int8[]))
                         WITH ORDINALITY AS c(lon, lat, at_us, ord)
                )
                SELECT f.id, ic.ord
                FROM input_coords ic
                CROSS JOIN LATERAL (
                    SELECT f.id
                    FROM favorite_locations f
                    WHERE f.user_id = :userId
                      AND f.geometry && ST_Expand(ic.input_point,
                              ic.reach / (111000.0 * cos(radians(LEAST(abs(ic.input_lat), 89.0)))),
                              ic.reach / 110000.0)
                      AND (f.valid_from IS NULL OR f.valid_from <= ic.input_at)
                      AND (f.valid_until IS NULL OR ic.input_at < f.valid_until)
                      AND (
                          (f.type = 'POINT'
                           AND ST_DWithin(f.geometry::geography, ic.input_point::geography, :maxDistanceFromPoint)
                          )
                          OR
                          (f.type = 'AREA'
                           AND (ST_Covers(f.geometry, ic.input_point)
                                OR ST_DWithin(ST_Boundary(f.geometry)::geography, ic.input_point::geography, :maxDistanceFromArea)
                               )
                          )
                      )
                    ORDER BY CASE
                                 WHEN f.type = 'AREA' AND ST_Covers(f.geometry, ic.input_point) THEN 1
                                 WHEN f.type = 'AREA' THEN 2
                                 ELSE 3
                             END,
                             ST_Distance(f.geometry::geography, ic.input_point::geography),
                             ST_Area(f.geometry),
                             f.id
                    LIMIT 1
                ) f
                """;

        var matchingQueryExec = em.createNativeQuery(matchingQuery)
                .setParameter("userId", userId)
                .setParameter("maxDistanceFromPoint", maxDistanceFromPoint)
                .setParameter("maxDistanceFromArea", maxDistanceFromArea)
                .setParameter("longitudes", longitudes)
                .setParameter("latitudes", latitudes)
                .setParameter("instants", instantMicros);

        @SuppressWarnings("unchecked")
        List<Object[]> matchingResults = matchingQueryExec.getResultList();

        List<FavoritesEntity> results = new ArrayList<>(Collections.nCopies(batchPoints.size(), null));
        if (matchingResults.isEmpty()) {
            return results;
        }

        // Step 2: Load each matched favorite once, in IN-list chunks (Hibernate pads an IN list to the next
        // power of two; a PostgreSQL statement takes at most 65,535 parameters).
        Map<Long, List<Integer>> positionsById = new HashMap<>(); // One favorite can match many inputs
        for (Object[] row : matchingResults) {
            Long id = ((Number) row[0]).longValue();
            int position = ((Number) row[1]).intValue() - 1; // ORDINALITY counts from 1
            positionsById.computeIfAbsent(id, k -> new ArrayList<>()).add(position);
        }
        List<Long> uniqueFavoriteIds = new ArrayList<>(positionsById.keySet());
        for (int i = 0; i < uniqueFavoriteIds.size(); i += ENTITY_ID_CHUNK) {
            for (FavoritesEntity entity : find("id in ?1",
                    uniqueFavoriteIds.subList(i, Math.min(i + ENTITY_ID_CHUNK, uniqueFavoriteIds.size()))).list()) {
                for (int position : positionsById.get(entity.getId())) {
                    results.set(position, entity);
                }
            }
        }
        return results;
    }

    /**
     * Find favorites by user ID and name containing a search term (for location analytics search).
     * Returns up to 'limit' results ordered by name.
     *
     * @param userId User ID
     * @param searchTerm Search term to match in name (case-insensitive)
     * @param limit Maximum number of results
     * @return List of matching favorites
     */
    public List<FavoritesEntity> findByUserIdAndNameContaining(UUID userId, String searchTerm, int limit) {
        return find("user.id = ?1 and LOWER(name) LIKE LOWER(?2) order by name, id",
                userId, "%" + searchTerm + "%")
                .page(0, limit)
                .list();
    }

    /** Valid versions first before limiting, so older definitions cannot crowd out the one that applies. */
    public List<FavoritesEntity> findByUserIdAndNameContaining(UUID userId, String searchTerm, int limit, Instant at) {
        return find("user.id = ?1 and LOWER(name) LIKE LOWER(?2) order by "
                        + "case when (validFrom is null or validFrom <= ?3) "
                        + "and (validUntil is null or validUntil > ?3) then 0 else 1 end, name, id",
                userId, "%" + searchTerm + "%", at).page(0, limit).list();
    }

}
