package org.github.tess1o.geopulse.geocoding.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.geocoding.repository.GeocodingReferences;

@ApplicationScoped
public class GeocodingCacheService {
    private static final int BATCH_SIZE = 1000;
    private static final String UNUSED = "g.user_id IS NULL AND " + GeocodingReferences.unreferenced("g.id") + "\n";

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
