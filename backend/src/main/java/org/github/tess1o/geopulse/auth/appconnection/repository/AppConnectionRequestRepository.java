package org.github.tess1o.geopulse.auth.appconnection.repository;

import io.quarkus.hibernate.orm.panache.PanacheRepositoryBase;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.persistence.LockModeType;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionRequestEntity;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionStatus;

import java.time.Instant;
import java.util.List;
import java.util.Optional;
import java.util.UUID;

@ApplicationScoped
public class AppConnectionRequestRepository implements PanacheRepositoryBase<AppConnectionRequestEntity, UUID> {

    /** Locks the row: claiming, allowing and redeeming one request happen one after another. */
    public Optional<AppConnectionRequestEntity> findByCodeHashForUpdate(String codeHash) {
        return find("codeHash", codeHash).withLock(LockModeType.PESSIMISTIC_WRITE).firstResultOptional();
    }

    public Optional<AppConnectionRequestEntity> findOwn(UUID id, UUID browserSessionId) {
        return find("id = ?1 AND browserSessionId = ?2", id, browserSessionId).firstResultOptional();
    }

    public Optional<AppConnectionRequestEntity> findOwnForUpdate(UUID id, UUID browserSessionId) {
        return find("id = ?1 AND browserSessionId = ?2", id, browserSessionId)
                .withLock(LockModeType.PESSIMISTIC_WRITE)
                .firstResultOptional();
    }

    /** Ends the browser's codes that nobody was allowed to use yet. */
    public void cancelOpen(UUID browserSessionId) {
        update("status = ?1 WHERE browserSessionId = ?2 AND status IN ?3", AppConnectionStatus.CANCELLED,
                browserSessionId, List.of(AppConnectionStatus.WAITING, AppConnectionStatus.CLAIMED));
    }

    public void deleteExpiredBefore(Instant cutoff) {
        delete("expiresAt < ?1", cutoff);
    }
}
