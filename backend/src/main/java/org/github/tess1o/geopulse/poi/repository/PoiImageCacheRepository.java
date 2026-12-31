package org.github.tess1o.geopulse.poi.repository;

import io.quarkus.hibernate.orm.panache.PanacheRepository;
import jakarta.enterprise.context.ApplicationScoped;
import org.github.tess1o.geopulse.poi.model.entity.PoiImageCacheEntity;

import java.time.Instant;
import java.util.Optional;

@ApplicationScoped
public class PoiImageCacheRepository implements PanacheRepository<PoiImageCacheEntity> {

    public Optional<PoiImageCacheEntity> findByImageKey(String imageKey) {
        return find("imageKey = ?1", imageKey).firstResultOptional();
    }

    /** Replaces the image that is there under the same key, which may have expired. */
    public void save(PoiImageCacheEntity image) {
        getEntityManager().createNativeQuery("""
                        INSERT INTO poi_image_cache (image_key, file_name, remote_url, file_page_url, content_type, content_length,
                            image_bytes, author, license_name, license_url, fetched_at, expires_at)
                        VALUES (:key, :file, :remote, CAST(:page AS text), :type, :length, :bytes, CAST(:author AS text), :license,
                            CAST(:licenseUrl AS text), :fetchedAt, :expiresAt)
                        ON CONFLICT (image_key) DO UPDATE SET file_name = excluded.file_name, remote_url = excluded.remote_url,
                            file_page_url = excluded.file_page_url, content_type = excluded.content_type,
                            content_length = excluded.content_length, image_bytes = excluded.image_bytes, author = excluded.author,
                            license_name = excluded.license_name, license_url = excluded.license_url,
                            fetched_at = excluded.fetched_at, expires_at = excluded.expires_at
                        """)
                .setParameter("key", image.getImageKey()).setParameter("file", image.getFileName())
                .setParameter("remote", image.getRemoteUrl()).setParameter("page", image.getFilePageUrl())
                .setParameter("type", image.getContentType()).setParameter("length", image.getContentLength())
                .setParameter("bytes", image.getImageBytes()).setParameter("author", image.getAuthor())
                .setParameter("license", image.getLicenseName()).setParameter("licenseUrl", image.getLicenseUrl())
                .setParameter("fetchedAt", image.getFetchedAt()).setParameter("expiresAt", image.getExpiresAt())
                .executeUpdate();
    }

    public long deleteExpired(Instant now) {
        return delete("expiresAt <= ?1", now);
    }
}
