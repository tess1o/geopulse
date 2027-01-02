package org.github.tess1o.geopulse.favorites.model;

import jakarta.validation.Valid;
import jakarta.validation.constraints.AssertTrue;
import com.fasterxml.jackson.annotation.JsonIgnore;
import jakarta.validation.constraints.NotNull;
import jakarta.validation.constraints.Positive;
import lombok.Data;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;
import java.util.List;
import java.util.Map;
import java.util.UUID;

/**
 * Favorite changes applied together: additions, edits, changes of histories in the given order, then deletions. All
 * of them are applied, or none.
 */
@Data
public class BulkApplyFavoritesDto {
    @NotNull
    @Schema(required = false)
    private List<@NotNull @Valid AddPointToFavoritesDto> points = List.of();
    @NotNull
    @Schema(required = false)
    private List<@NotNull @Valid AddAreaToFavoritesDto> areas = List.of();
    @NotNull
    @Schema(required = false)
    private List<@NotNull @Valid Update> updates = List.of();
    @NotNull
    @Schema(required = false, description = "Changes of favorite histories, applied in this order after the edits.")
    private List<@NotNull @Valid Operation> operations = List.of();
    @NotNull
    @Schema(required = false)
    private List<@NotNull @Positive Long> deleteIds = List.of();
    @NotNull
    @Schema(required = false, description = "Loaded revisions to check. Required for every history targeted by temporal operations. "
            + "For updates and deletions, omitted histories are locked without a revision check.")
    private Map<UUID, Long> historyRevisions = Map.of();

    @Data
    public static class Update {
        @NotNull @Positive
        private Long favoriteId;
        @NotNull @Valid
        private EditFavoriteDto changes;
    }

    /** The changes of a favorite's history, as the single-change endpoints make them. */
    public enum OperationType {
        /** Set the version's period: validFrom and validUntil, null for unbounded. */
        PERIOD,
        /** Change the place from {@code at} on: name, and optionally city, country, latitude/longitude or geometry. */
        SPLIT,
        /** Apply the ended version again from {@code at}. */
        RESUME,
        /** Undo the change to the version: the one before it applies over its period. */
        UNDO_CHANGE
    }

    @Data
    public static class Operation {
        @NotNull
        private OperationType type;
        @NotNull @Positive
        @Schema(description = "The version the change applies to; an existing favorite.")
        private Long favoriteId;
        private Instant at;
        private Instant validFrom;
        private Instant validUntil;
        private String name;
        private String city;
        private String country;
        private Double latitude;
        private Double longitude;
        private AreaGeometry geometry;
        @JsonIgnore
        private boolean validFromGiven;
        @JsonIgnore
        private boolean validUntilGiven;

        public void setValidFrom(Instant value) {
            validFrom = value;
            validFromGiven = true;
        }

        public void setValidUntil(Instant value) {
            validUntil = value;
            validUntilGiven = true;
        }

        @JsonIgnore
        @AssertTrue(message = "PERIOD requires both validFrom and validUntil; use null for an unbounded side")
        public boolean isBothBoundsGiven() {
            return type != OperationType.PERIOD || (validFromGiven && validUntilGiven);
        }
    }
}
