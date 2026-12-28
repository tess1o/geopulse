package org.github.tess1o.geopulse.coverage;

import io.quarkus.runtime.annotations.RegisterForReflection;
import org.github.tess1o.geopulse.coverage.model.CoverageBatchBound;
import org.github.tess1o.geopulse.coverage.model.CoverageCells;
import org.github.tess1o.geopulse.coverage.model.CoverageDirtyMonth;
import org.github.tess1o.geopulse.coverage.model.CoverageFailure;
import org.github.tess1o.geopulse.coverage.model.CoverageProcessingCursor;
import org.github.tess1o.geopulse.coverage.model.CoverageProgress;
import org.github.tess1o.geopulse.coverage.model.CoverageProgressPhase;
import org.github.tess1o.geopulse.coverage.model.CoverageSettingsRequest;
import org.github.tess1o.geopulse.coverage.model.CoverageSummary;
import org.github.tess1o.geopulse.coverage.model.CoverageStatus;
import org.github.tess1o.geopulse.coverage.model.CoverageStatusSnapshot;
import org.github.tess1o.geopulse.coverage.model.CoverageTile;
import org.github.tess1o.geopulse.coverage.model.CoverageTileKey;

@RegisterForReflection(targets = {
        CoverageBatchBound.class,
        CoverageCells.class,
        CoverageDirtyMonth.class,
        CoverageFailure.class,
        CoverageProcessingCursor.class,
        CoverageProgress.class,
        CoverageProgressPhase.class,
        CoverageSettingsRequest.class,
        CoverageSummary.class,
        CoverageStatus.class,
        CoverageStatusSnapshot.class,
        CoverageTile.class,
        CoverageTileKey.class
})
public class CoverageNativeConfig {
}
