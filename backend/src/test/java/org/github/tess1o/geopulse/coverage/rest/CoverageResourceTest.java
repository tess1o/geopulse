package org.github.tess1o.geopulse.coverage.rest;

import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.coverage.model.CoverageStatus;
import org.github.tess1o.geopulse.coverage.service.CoverageProcessingService;
import org.github.tess1o.geopulse.coverage.service.CoverageRebuildingException;
import org.github.tess1o.geopulse.coverage.service.CoverageService;
import org.github.tess1o.geopulse.shared.api.ApiErrorCode;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;

import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;

@ExtendWith(MockitoExtension.class)
@Tag("unit")
class CoverageResourceTest {

    @Mock
    CoverageService coverageService;

    @Mock
    CoverageProcessingService processingService;

    @Mock
    CurrentUserService currentUserService;

    CoverageResource coverageResource;
    UUID userId;
    UserEntity user;

    @BeforeEach
    void setUp() {
        coverageResource = new CoverageResource(
                coverageService,
                processingService,
                currentUserService
        );
        userId = UUID.randomUUID();
        user = new UserEntity();
        user.setId(userId);
        user.setCoverageEnabled(true);
    }

    @Test
    void recalculateCoverage_requestsAFullBuild() {
        CoverageStatus status = new CoverageStatus(true, true, false, null, null, null, 0, true, null);
        when(currentUserService.getCurrentUser()).thenReturn(user);
        when(coverageService.getCoverageStatus(userId)).thenReturn(status);

        CoverageStatus response = coverageResource.recalculateCoverage();

        assertThat(response).isSameAs(status);
        verify(processingService).startFullBuildAsync(userId);
    }

    @Test
    void getCoverageSummary_whileRebuilding_returnsTheRebuildingCode() {
        when(currentUserService.getCurrentUser()).thenReturn(user);
        when(coverageService.isGridSupported(20)).thenReturn(true);
        when(coverageService.getCoverageSummary(userId, 20)).thenThrow(new CoverageRebuildingException(userId));

        assertThatThrownBy(() -> coverageResource.getCoverageSummary(20))
                .isInstanceOfSatisfying(GeoPulseException.class,
                        e -> assertThat(e.code()).isEqualTo(ApiErrorCode.COVERAGE_REBUILDING));
    }

    @Test
    void updateCoverageSettings_returnsBadRequestWhenEnabledIsMissing() {
        assertThatThrownBy(() -> coverageResource.updateCoverageSettings(null))
                .isInstanceOf(GeoPulseException.class)
                .hasMessageContaining("enabled is required");
        verifyNoInteractions(coverageService, processingService, currentUserService);
    }

    @Test
    void getCoverageCells_returnsForbiddenWhenCoverageIsDisabled() {
        user.setCoverageEnabled(false);
        when(currentUserService.getCurrentUser()).thenReturn(user);

        assertThatThrownBy(() -> coverageResource.getCoverageCells("0,0,1,1", null, null))
                .isInstanceOf(GeoPulseException.class)
                .hasMessageContaining("Coverage is not enabled for this user");
        verifyNoInteractions(coverageService, processingService);
    }
}
