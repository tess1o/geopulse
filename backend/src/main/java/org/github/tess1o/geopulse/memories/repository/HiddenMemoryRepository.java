package org.github.tess1o.geopulse.memories.repository;

import io.quarkus.hibernate.orm.panache.PanacheRepository;
import jakarta.enterprise.context.ApplicationScoped;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryEntity;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryKind;
import org.hibernate.query.NativeQuery;

import java.time.LocalDate;
import java.util.List;
import java.util.Optional;
import java.util.UUID;

@ApplicationScoped
public class HiddenMemoryRepository implements PanacheRepository<HiddenMemoryEntity> {

    /** The id of a hide rule, and whether saving it created it. */
    public record Saved(long id, boolean created) {
    }

    public List<HiddenMemoryEntity> findByUserId(UUID userId) {
        return list("user.id = ?1 order by createdAt desc, id desc", userId);
    }

    public Optional<HiddenMemoryEntity> findByIdAndUserId(long id, UUID userId) {
        return find("id = ?1 and user.id = ?2", id, userId).firstResultOptional();
    }

    /** Saves a rule unless the user already has the same one (same kind and key), which is kept as it is. */
    public Saved insertIfAbsent(UUID userId, HiddenMemoryKind kind, String subjectKey, String label,
                                LocalDate dateFrom, LocalDate dateTo) {
        @SuppressWarnings("unchecked")
        NativeQuery<Number> insert = getEntityManager().createNativeQuery("""
                        INSERT INTO memory_hidden (user_id, kind, subject_key, label, date_from, date_to)
                        VALUES (:userId, :kind, :subjectKey, :label, :dateFrom, :dateTo)
                        ON CONFLICT (user_id, kind, md5(subject_key)) DO NOTHING
                        RETURNING id""")
                .unwrap(NativeQuery.class);
        List<Number> inserted = insert
                .setParameter("userId", userId)
                .setParameter("kind", kind.name())
                .setParameter("subjectKey", subjectKey)
                .setParameter("label", label)
                .setParameter("dateFrom", dateFrom, LocalDate.class)
                .setParameter("dateTo", dateTo, LocalDate.class)
                .getResultList();
        if (!inserted.isEmpty()) {
            return new Saved(inserted.getFirst().longValue(), true);
        }
        Number existing = (Number) getEntityManager().createNativeQuery("""
                        SELECT id FROM memory_hidden
                        WHERE user_id = :userId AND kind = :kind AND md5(subject_key) = md5(:subjectKey)""")
                .setParameter("userId", userId)
                .setParameter("kind", kind.name())
                .setParameter("subjectKey", subjectKey)
                .getSingleResult();
        return new Saved(existing.longValue(), false);
    }
}
