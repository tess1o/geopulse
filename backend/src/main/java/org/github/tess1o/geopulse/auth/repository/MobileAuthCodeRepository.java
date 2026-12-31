package org.github.tess1o.geopulse.auth.repository;

import io.quarkus.hibernate.orm.panache.PanacheRepository;
import jakarta.enterprise.context.ApplicationScoped;
import org.github.tess1o.geopulse.auth.model.MobileAuthCodeEntity;

import java.time.Instant;
import java.util.Optional;

@ApplicationScoped
public class MobileAuthCodeRepository implements PanacheRepository<MobileAuthCodeEntity> {

    /** Marks the code as used and returns it, unless somebody else has used it already. */
    public Optional<MobileAuthCodeEntity> take(String code, Instant usedAt) {
        return update("deletedAt = ?1 where code = ?2 and deletedAt is null", usedAt, code) == 0
                ? Optional.empty() : find("code", code).firstResultOptional();
    }

    public long deleteExpiredBefore(Instant expiresBefore, Instant deletedAt) {
        return update("deletedAt = ?1 where deletedAt is null and expiresAt < ?2", deletedAt, expiresBefore);
    }
}
