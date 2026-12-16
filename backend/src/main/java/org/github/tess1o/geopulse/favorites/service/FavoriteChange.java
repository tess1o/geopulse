package org.github.tess1o.geopulse.favorites.service;

import java.time.Instant;
import java.util.HashSet;
import java.util.Set;
import java.util.UUID;

/**
 * What a favorite change did: the histories it touched and from when the timeline needs regenerating.
 *
 * @param rebuildFrom start of the timeline period to regenerate; null when the change needs none (a new name, which
 *                    is written to the stays directly)
 * @param historyIds  the histories the change touched, as they exist after it
 * @param favoriteId  the favorite created or changed, when it is a single one
 */
public record FavoriteChange(Instant rebuildFrom, Set<UUID> historyIds, Long favoriteId) {

    public static FavoriteChange none() {
        return new FavoriteChange(null, Set.of(), null);
    }

    /** Both changes together: every history, and the timeline from the earlier of the two starts. */
    public FavoriteChange and(FavoriteChange other) {
        Set<UUID> histories = new HashSet<>(historyIds);
        histories.addAll(other.historyIds);
        return new FavoriteChange(earliest(rebuildFrom, other.rebuildFrom), histories,
                favoriteId != null ? favoriteId : other.favoriteId);
    }

    /** The earlier of two starts, ignoring an absent one. */
    public static Instant earliest(Instant first, Instant second) {
        if (first == null) return second;
        if (second == null) return first;
        return first.isBefore(second) ? first : second;
    }
}
