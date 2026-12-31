package org.github.tess1o.geopulse.poi.repository;

import io.quarkus.hibernate.orm.panache.PanacheRepository;
import jakarta.enterprise.context.ApplicationScoped;
import org.github.tess1o.geopulse.poi.model.entity.PoiAreaQueryEntity;

import java.time.Instant;
import java.util.Optional;

@ApplicationScoped
public class PoiAreaQueryRepository implements PanacheRepository<PoiAreaQueryEntity> {

    /** Present and unexpired means this area was fetched recently enough to trust the cache. */
    public Optional<PoiAreaQueryEntity> findFresh(String areaHash, Instant now) {
        return find("areaHash = ?1 and expiresAt > ?2", areaHash, now).firstResultOptional();
    }

    /** Replaces what is known about the area, which may have expired. */
    public void save(PoiAreaQueryEntity area) {
        getEntityManager().createNativeQuery("""
                        INSERT INTO poi_area_query (area_hash, poi_count, fetched_at, expires_at)
                        VALUES (:hash, :count, :fetchedAt, :expiresAt)
                        ON CONFLICT (area_hash) DO UPDATE SET poi_count = excluded.poi_count,
                            fetched_at = excluded.fetched_at, expires_at = excluded.expires_at
                        """)
                .setParameter("hash", area.getAreaHash()).setParameter("count", area.getPoiCount())
                .setParameter("fetchedAt", area.getFetchedAt()).setParameter("expiresAt", area.getExpiresAt())
                .executeUpdate();
    }

    public long deleteExpired(Instant now) {
        return delete("expiresAt <= ?1", now);
    }
}
