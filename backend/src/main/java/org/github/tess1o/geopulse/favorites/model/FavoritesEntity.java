package org.github.tess1o.geopulse.favorites.model;

import jakarta.persistence.*;
import lombok.*;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.hibernate.annotations.Generated;
import org.hibernate.generator.EventType;
import org.locationtech.jts.geom.Geometry;

import java.time.Instant;
import java.util.UUID;

@Entity
@Table(name = "favorite_locations")
@Getter
@Setter
@ToString
@AllArgsConstructor
@NoArgsConstructor
@Builder
public class FavoritesEntity {

    @Id
    @GeneratedValue(strategy = GenerationType.IDENTITY)
    private Long id;

    @ManyToOne(fetch = FetchType.LAZY, optional = false)
    @JoinColumn(name = "user_id")
    @ToString.Exclude
    private UserEntity user;

    @Column(columnDefinition = "geometry(Geometry,4326)")
    private Geometry geometry;

    private String name;

    @Enumerated(EnumType.STRING)
    private FavoriteLocationType type; // e.g., POINT or AREA

    /**
     * City name extracted from geocoding when the favorite was created
     */
    @Column(name = "city", length = 200)
    private String city;

    /**
     * Country name extracted from geocoding when the favorite was created
     */
    @Column(name = "country", length = 100)
    private String country;

    /**
     * Indicates if this favorite could cause timeline stays to merge/unmerge when changed.
     * Used to determine if favorite changes require full timeline regeneration or simple updates.
     */
    @Column(name = "merge_impact")
    @Builder.Default
    private Boolean mergeImpact = false;

    /**
     * Start of the period the favorite applies to, inclusive; null when it has always applied. Stays and favorite
     * areas pick the favorite valid when the stay starts.
     */
    @Column(name = "valid_from")
    private Instant validFrom;

    /**
     * End of the period the favorite applies to, exclusive; null while it still applies. Set when the favorite ends or
     * a later version of the place replaces it.
     */
    @Column(name = "valid_until")
    private Instant validUntil;

    /**
     * The history this favorite is a version of: the versions of one place over time, whose periods never overlap.
     * A favorite saved without one starts a history of its own (a database trigger assigns it).
     */
    @Generated(event = EventType.INSERT, writable = true)
    @Column(name = "history_id")
    private UUID historyId;
}
