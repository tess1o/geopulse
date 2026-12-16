package org.github.tess1o.geopulse.coverage.service;

import org.github.tess1o.geopulse.coverage.model.CoverageDirtyMonth;
import org.github.tess1o.geopulse.coverage.model.CoverageProcessingCursor;
import org.github.tess1o.geopulse.coverage.model.CoverageProgressPhase;
import org.github.tess1o.geopulse.coverage.repository.CoverageRepository;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.InOrder;
import org.mockito.InjectMocks;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;

import java.time.Instant;
import java.time.LocalDate;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyInt;
import static org.mockito.Mockito.inOrder;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

@ExtendWith(MockitoExtension.class)
@Tag("unit")
class CoverageServiceTest {

    private static final CoverageDirtyMonth MARCH = new CoverageDirtyMonth(LocalDate.parse("2026-03-01"), 7);
    private static final CoverageDirtyMonth APRIL = new CoverageDirtyMonth(LocalDate.parse("2026-04-01"), 8);
    private static final CoverageProcessingCursor CURSOR = cursor("2026-04-30T00:00:00Z", 100L);
    private static final CoverageProcessingCursor CHUNK = cursor("2026-05-01T00:00:00Z", 200L);
    private static final CoverageProcessingCursor NEWEST = cursor("2026-05-02T00:00:00Z", 300L);

    @Mock
    CoverageRepository coverageRepository;

    @Mock
    UserRepository userRepository;

    @Mock
    CoverageBatchProcessor coverageBatchProcessor;

    @InjectMocks
    CoverageService coverageService;

    private UUID userId;
    private UUID token;

    @BeforeEach
    void setUp() {
        userId = UUID.randomUUID();
        token = UUID.randomUUID();
        coverageService.batchSize = 5_000;
        coverageService.monthChunkPoints = 10_000;
    }

    @Test
    void processUserCoverage_plansRebuildsMonthsOldestFirstAppendsThenRebuildsTheMap() {
        when(coverageBatchProcessor.isCoverageEnabled(userId)).thenReturn(true);
        when(coverageBatchProcessor.isFullBuildNeeded(userId)).thenReturn(true);
        when(coverageBatchProcessor.findNextDirtyMonth(userId)).thenReturn(MARCH, APRIL, null);
        when(coverageBatchProcessor.findProcessingCursor(userId)).thenReturn(CURSOR);
        when(coverageBatchProcessor.findAppendUpperBound(userId, CURSOR)).thenReturn(NEWEST);
        when(coverageBatchProcessor.appendChunk(userId, token, CURSOR, NEWEST, 5_000)).thenReturn(CHUNK);
        when(coverageBatchProcessor.appendChunk(userId, token, CHUNK, NEWEST, 5_000)).thenReturn(null);
        when(coverageBatchProcessor.isRollupRebuildNeeded(userId)).thenReturn(true);

        assertThat(coverageService.processUserCoverage(userId, token)).isTrue();

        InOrder order = inOrder(coverageBatchProcessor);
        order.verify(coverageBatchProcessor).startPhase(userId, token, CoverageProgressPhase.PLANNING);
        order.verify(coverageBatchProcessor).planFullBuild(userId, token);
        order.verify(coverageBatchProcessor).startMonth(userId, token, MARCH.month());
        order.verify(coverageBatchProcessor).rebuildMonth(userId, token, MARCH, 10_000);
        order.verify(coverageBatchProcessor).startMonth(userId, token, APRIL.month());
        order.verify(coverageBatchProcessor).rebuildMonth(userId, token, APRIL, 10_000);
        order.verify(coverageBatchProcessor).startPhase(userId, token, CoverageProgressPhase.APPENDING);
        order.verify(coverageBatchProcessor).appendChunk(userId, token, CURSOR, NEWEST, 5_000);
        order.verify(coverageBatchProcessor).appendChunk(userId, token, CHUNK, NEWEST, 5_000);
        order.verify(coverageBatchProcessor).startPhase(userId, token, CoverageProgressPhase.UPDATING_MAP);
        order.verify(coverageBatchProcessor).rebuildLifetimeTiles(userId, token);
    }

    @Test
    void processUserCoverage_trackedUserWithNothingMarked_onlyAppends() {
        when(coverageBatchProcessor.isCoverageEnabled(userId)).thenReturn(true);
        when(coverageBatchProcessor.findProcessingCursor(userId)).thenReturn(CURSOR);
        when(coverageBatchProcessor.findAppendUpperBound(userId, CURSOR)).thenReturn(null);

        assertThat(coverageService.processUserCoverage(userId, token)).isTrue();

        verify(coverageBatchProcessor, never()).planFullBuild(any(), any());
        verify(coverageBatchProcessor, never()).rebuildMonth(any(), any(), any(), anyInt());
        verify(coverageBatchProcessor, never()).appendChunk(any(), any(), any(), any(), anyInt());
        verify(coverageBatchProcessor, never()).rebuildLifetimeTiles(any(), any());
    }

    @Test
    void processUserCoverage_coverageTurnedOffBetweenMonths_stopsAndLeavesTheRestMarked() {
        when(coverageBatchProcessor.isCoverageEnabled(userId)).thenReturn(true, true, false);
        when(coverageBatchProcessor.findNextDirtyMonth(userId)).thenReturn(MARCH);

        assertThat(coverageService.processUserCoverage(userId, token)).isFalse();

        verify(coverageBatchProcessor).rebuildMonth(userId, token, MARCH, 10_000);
        verify(coverageBatchProcessor, never()).findAppendUpperBound(any(), any());
        verify(coverageBatchProcessor, never()).rebuildLifetimeTiles(any(), any());
    }

    @Test
    void processUserCoverage_coverageOff_writesNothing() {
        when(coverageBatchProcessor.isCoverageEnabled(userId)).thenReturn(false);

        assertThat(coverageService.processUserCoverage(userId, token)).isFalse();

        verify(coverageBatchProcessor, never()).planFullBuild(any(), any());
        verify(coverageBatchProcessor, never()).findNextDirtyMonth(any());
    }

    @Test
    void processUserCoverage_lostFlag_propagatesSoTheRunStops() {
        when(coverageBatchProcessor.isCoverageEnabled(userId)).thenReturn(true);
        when(coverageBatchProcessor.findNextDirtyMonth(userId)).thenReturn(MARCH);
        org.mockito.Mockito.doThrow(new CoverageLeaseLostException(userId))
                .when(coverageBatchProcessor).rebuildMonth(userId, token, MARCH, 10_000);

        assertThatThrownBy(() -> coverageService.processUserCoverage(userId, token))
                .isInstanceOf(CoverageLeaseLostException.class);
    }

    @Test
    void processUserCoverage_invalidChunkSize_failsBeforeAnyWork() {
        coverageService.monthChunkPoints = 0;

        assertThatThrownBy(() -> coverageService.processUserCoverage(userId, token))
                .isInstanceOf(IllegalArgumentException.class)
                .hasMessageContaining("month-chunk-points");
        verify(coverageBatchProcessor, never()).isCoverageEnabled(any());
    }

    @Test
    void getCoverageSummary_whileRebuilding_throws() {
        when(coverageRepository.isRebuilding(userId)).thenReturn(true);

        assertThatThrownBy(() -> coverageService.getCoverageSummary(userId, 20))
                .isInstanceOf(CoverageRebuildingException.class);
        verify(coverageRepository, never()).countCoverageCells(any(), anyInt());
    }

    @Test
    void getCoverageSummary_countsCellsOfTheGrid() {
        when(coverageRepository.countCoverageCells(userId, 20)).thenReturn(2_500L);

        assertThat(coverageService.getCoverageSummary(userId, 20).areaSquareKm()).isEqualTo(1.0);
    }

    @Test
    void setUserCoverageEnabled_on_requestsAFullBuildUnlessTracked() {
        UserEntity user = new UserEntity();
        when(userRepository.findById(userId)).thenReturn(user);

        coverageService.setUserCoverageEnabled(userId, true);

        assertThat(user.isCoverageEnabled()).isTrue();
        verify(coverageRepository).requestFullBuildIfUntracked(userId);
    }

    @Test
    void setUserCoverageEnabled_off_requestsNothing() {
        UserEntity user = new UserEntity();
        user.setCoverageEnabled(true);
        when(userRepository.findById(userId)).thenReturn(user);

        coverageService.setUserCoverageEnabled(userId, false);

        assertThat(user.isCoverageEnabled()).isFalse();
        verify(coverageRepository, never()).requestFullBuildIfUntracked(any());
    }

    private static CoverageProcessingCursor cursor(String timestamp, long pointId) {
        return new CoverageProcessingCursor(Instant.parse(timestamp), pointId);
    }
}
