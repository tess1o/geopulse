package org.github.tess1o.geopulse.geocoding.model;

import io.quarkus.hibernate.orm.panache.PanacheEntityBase;
import jakarta.persistence.*;
import lombok.Getter;
import lombok.RequiredArgsConstructor;
import lombok.Setter;
import lombok.ToString;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.hibernate.proxy.HibernateProxy;
import org.locationtech.jts.geom.Point;
import org.locationtech.jts.geom.Polygon;

import java.time.Instant;
import java.util.Objects;
import java.util.UUID;

/**
 * Ultra-simplified reverse geocoding location entity.
 * Stores only the essential information needed for display to end users.
 */
@Entity
@Getter
@Setter
@ToString
@RequiredArgsConstructor
@Table(name = "reverse_geocoding_location")
public class ReverseGeocodingLocationEntity extends PanacheEntityBase {

    @Id
    @GeneratedValue(strategy = GenerationType.AUTO)
    @Column(nullable = false)
    private Long id;

    /**
     * User relationship for per-user customizations.
     * NULL = original/shared data from provider (unmodified by any user)
     * UUID = user-specific copy (modified by that user)
     */
    @ManyToOne(fetch = FetchType.LAZY)
    @JoinColumn(name = "user_id")
    @ToString.Exclude
    private UserEntity user;

    /**
     * The original request coordinates (what was asked for)
     */
    @Column(name = "request_coordinates", columnDefinition = "geometry(Point,4326)", nullable = false)
    private Point requestCoordinates;

    /**
     * The actual coordinates returned by the provider (might be slightly different)
     */
    @Column(name = "result_coordinates", columnDefinition = "geometry(Point,4326)")
    private Point resultCoordinates;

    /**
     * Bounding box for the location (optional)
     */
    @Column(name = "bounding_box", columnDefinition = "geometry(Polygon, 4326)")
    private Polygon boundingBox;

    /**
     * Formatted display name for end users (e.g., "Empire State Building (350 5th Ave)")
     * This is the final result that gets displayed, calculated by the formatter at save time.
     */
    @Column(name = "display_name", nullable = false, length = 1000)
    private String displayName;

    /**
     * Whether the user gave this address its name. A copy alone does not say so: imports, city and country rules and
     * a new answer of the provider make copies too.
     */
    @Column(name = "name_edited", nullable = false)
    private boolean nameEdited;

    /**
     * Source provider that generated this result
     */
    @Column(name = "provider_name", nullable = false, length = 50)
    private String providerName;

    /**
     * When this entry was created
     */
    @Column(name = "created_at", nullable = false)
    private Instant createdAt;

    /**
     * When this entry was last accessed (for LRU eviction)
     */
    @Column(name = "last_accessed_at")
    private Instant lastAccessedAt;

    /**
     * City name extracted from the geocoding result
     */
    @Column(name = "city", length = 200)
    private String city;

    /**
     * Country name extracted from the geocoding result
     */
    @Column(name = "country", length = 100)
    private String country;

    /**
     * Check if this is an original (shared) geocoding entity.
     * @return true if user_id is NULL (original/shared data)
     */
    public boolean isOriginal() {
        return user == null;
    }

    /**
     * Check if this entity is owned by the specified user.
     * @param userId The user ID to check ownership against
     * @return true if this entity belongs to the specified user
     */
    public boolean isOwnedBy(UUID userId) {
        return user != null && user.getId().equals(userId);
    }

    @PrePersist
    protected void onCreate() {
        this.createdAt = Instant.now();
        this.lastAccessedAt = Instant.now();
    }

    @PreUpdate
    protected void onUpdate() {
        this.lastAccessedAt = Instant.now();
    }

    @Override
    public final boolean equals(Object o) {
        if (this == o) {
            return true;
        }
        if (o == null) {
            return false;
        }
        Class<?> oEffectiveClass = o instanceof HibernateProxy ? ((HibernateProxy) o).getHibernateLazyInitializer().getPersistentClass() : o.getClass();
        Class<?> thisEffectiveClass = this instanceof HibernateProxy ? ((HibernateProxy) this).getHibernateLazyInitializer().getPersistentClass() : this.getClass();
        if (thisEffectiveClass != oEffectiveClass) {
            return false;
        }
        ReverseGeocodingLocationEntity that = (ReverseGeocodingLocationEntity) o;
        return id != null && Objects.equals(id, that.id);
    }

    @Override
    public final int hashCode() {
        return this instanceof HibernateProxy ?
                ((HibernateProxy) this).getHibernateLazyInitializer().getPersistentClass().hashCode() :
                getClass().hashCode();
    }
}