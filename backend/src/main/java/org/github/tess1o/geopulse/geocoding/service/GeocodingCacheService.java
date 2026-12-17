package org.github.tess1o.geopulse.geocoding.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import jakarta.transaction.Transactional;

@ApplicationScoped
public class GeocodingCacheService {
    private static final int BATCH_SIZE = 1000;
    private static final String UNUSED = """
            g.user_id IS NULL
            AND NOT EXISTS (SELECT 1 FROM timeline_stays s WHERE s.geocoding_id = g.id)
            AND NOT EXISTS (SELECT 1 FROM timeline_edits e WHERE e.place_geocoding_id = g.id)
            AND NOT EXISTS (SELECT 1 FROM timeline_edits e WHERE e.payload ->> 'geocodingId' = CAST(g.id AS text))
            AND NOT EXISTS (SELECT 1 FROM timeline_edits e WHERE e.payload ->> 'startGeocodingId' = CAST(g.id AS text))
            AND NOT EXISTS (SELECT 1 FROM timeline_edits e WHERE e.payload ->> 'endGeocodingId' = CAST(g.id AS text))
            AND NOT EXISTS (SELECT 1 FROM timeline_edits e WHERE e.payload ->> 'rightGeocodingId' = CAST(g.id AS text))
            AND NOT EXISTS (SELECT 1 FROM timeline_edits e WHERE e.before_values ->> 'geocodingId' = CAST(g.id AS text))
            """;

    @Inject EntityManager entityManager;
    @Inject GeocodingCacheLock cacheLock;

    public long countUnused() {
        return ((Number) entityManager.createNativeQuery("SELECT count(*) FROM reverse_geocoding_location g WHERE " + UNUSED)
                .getSingleResult()).longValue();
    }

    public long purgeUnused() {
        long deleted = 0;
        int batch;
        do {
            batch = purgeBatch();
            deleted += batch;
        } while (batch == BATCH_SIZE);
        return deleted;
    }

    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public int purgeBatch() {
        cacheLock.acquireExclusive();
        return entityManager.createNativeQuery("""
                DELETE FROM reverse_geocoding_location WHERE id = ANY(ARRAY(
                    SELECT g.id FROM reverse_geocoding_location g WHERE
                """ + UNUSED + " LIMIT :limit))")
                .setParameter("limit", BATCH_SIZE).executeUpdate();
    }
}
