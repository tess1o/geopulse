package org.github.tess1o.geopulse.geocoding.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.geocoding.repository.GeocodingReferences;

@ApplicationScoped
public class GeocodingCacheService {
    private static final int BATCH_SIZE = 1000;
    /**
     * A rebuild looks up addresses long before it saves the stays that refer to them, and would lose those that are
     * deleted in between. So only what nobody has looked up for a day counts as unused.
     */
    private static final String UNUSED = "g.user_id IS NULL AND coalesce(g.last_accessed_at, '-infinity') < now() - interval '1 day' AND " + GeocodingReferences.unreferenced("g.id") + "\n";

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
