package org.github.tess1o.geopulse.favorites.repository;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;

import java.time.Instant;
import java.util.Collection;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.UUID;

/**
 * Favorite histories: the versions of one place over time (see {@code favorite_history}). Their revision guards edits
 * against stale copies; the rows themselves are created and removed by database triggers with their versions.
 */
@ApplicationScoped
public class FavoriteHistoryRepository {

    private final EntityManager em;

    @Inject
    public FavoriteHistoryRepository(EntityManager em) {
        this.em = em;
    }

    /**
     * Locks the user's histories for the rest of the transaction, in id order so two edits never wait for each other.
     *
     * @return the revision of each history found; histories of other users are left out
     */
    public Map<UUID, Long> lock(UUID userId, Collection<UUID> historyIds) {
        if (historyIds.isEmpty()) {
            return Map.of();
        }
        @SuppressWarnings("unchecked")
        List<Object[]> rows = em.createNativeQuery("""
                        SELECT id, revision FROM favorite_history
                        WHERE user_id = :userId AND id IN (:ids)
                        ORDER BY id
                        FOR UPDATE
                        """)
                .setParameter("userId", userId)
                .setParameter("ids", historyIds)
                .getResultList();
        Map<UUID, Long> revisions = new HashMap<>();
        for (Object[] row : rows) {
            revisions.put((UUID) row[0], ((Number) row[1]).longValue());
        }
        return revisions;
    }

    /** Locks all the user's histories for the rest of the transaction, in id order as {@link #lock} does. */
    public void lockAll(UUID userId) {
        em.createNativeQuery("SELECT id FROM favorite_history WHERE user_id = :userId ORDER BY id FOR UPDATE")
                .setParameter("userId", userId)
                .getResultList();
    }

    /** Records one more edit of each history. */
    public void bumpRevisions(Collection<UUID> historyIds) {
        if (historyIds.isEmpty()) {
            return;
        }
        em.createNativeQuery("UPDATE favorite_history SET revision = revision + 1 WHERE id IN (:ids)")
                .setParameter("ids", historyIds)
                .executeUpdate();
    }

    /**
     * The earliest moment the timeline refers to the favorite: a stay named after it, or a timeline correction that
     * chose it, whatever the favorite's period (a correction may choose it outside). Empty when nothing does.
     */
    public Optional<Instant> earliestReference(UUID userId, long favoriteId) {
        Object value = em.createNativeQuery("""
                        SELECT LEAST(
                            (SELECT MIN(timestamp) FROM timeline_stays WHERE user_id = :userId AND favorite_id = :id),
                            (SELECT MIN(anchor_start) FROM timeline_edits
                             WHERE user_id = :userId
                               AND (place_favorite_id = :id
                                    OR payload ->> 'favoriteId' = :idText
                                    OR payload ->> 'startFavoriteId' = :idText
                                    OR payload ->> 'endFavoriteId' = :idText
                                    OR payload ->> 'rightFavoriteId' = :idText)))
                        """)
                .setParameter("userId", userId)
                .setParameter("id", favoriteId)
                .setParameter("idText", Long.toString(favoriteId))
                .getSingleResult();
        return Optional.ofNullable(TimestampUtils.getInstantSafe(value));
    }
}
