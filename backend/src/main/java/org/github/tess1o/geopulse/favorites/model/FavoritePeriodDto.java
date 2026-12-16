package org.github.tess1o.geopulse.favorites.model;

import com.fasterxml.jackson.annotation.JsonIgnore;
import jakarta.validation.constraints.AssertTrue;
import jakarta.validation.constraints.NotNull;
import lombok.Getter;
import lombok.NoArgsConstructor;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;

/**
 * The period one version of a favorite applies to. Both bounds must be given; null means unbounded, so leaving one
 * out never clears it by accident.
 */
@Getter
@NoArgsConstructor
public class FavoritePeriodDto {

    @Schema(description = "Start, inclusive; null when the version has always applied. Required key.",
            examples = "2025-03-01T00:00:00Z", nullable = true)
    private Instant validFrom;

    @Schema(description = "End, exclusive; null when the version still applies. Required key.", nullable = true)
    private Instant validUntil;

    @NotNull(message = "expectedRevision is required")
    @Schema(description = "Revision of the favorite's history the change is based on.")
    private Long expectedRevision;

    @JsonIgnore
    private boolean validFromGiven;
    @JsonIgnore
    private boolean validUntilGiven;

    public FavoritePeriodDto(Instant validFrom, Instant validUntil, Long expectedRevision) {
        setValidFrom(validFrom);
        setValidUntil(validUntil);
        this.expectedRevision = expectedRevision;
    }

    public void setValidFrom(Instant validFrom) {
        this.validFrom = validFrom;
        this.validFromGiven = true;
    }

    public void setValidUntil(Instant validUntil) {
        this.validUntil = validUntil;
        this.validUntilGiven = true;
    }

    public void setExpectedRevision(Long expectedRevision) {
        this.expectedRevision = expectedRevision;
    }

    @JsonIgnore
    @AssertTrue(message = "Both validFrom and validUntil must be given; use null for an unbounded side")
    public boolean isBothBoundsGiven() {
        return validFromGiven && validUntilGiven;
    }
}
