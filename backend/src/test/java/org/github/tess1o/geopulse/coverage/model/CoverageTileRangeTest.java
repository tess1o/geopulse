package org.github.tess1o.geopulse.coverage.model;

import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

@Tag("unit")
class CoverageTileRangeTest {

    /** Tile 12/1206/1540 holds the cells around (-74.0, 40.7); cell x -8229 crosses into the tile to the east. */
    @Test
    void coversEveryCellThatIntersectsTheTile() {
        assertThat(CoverageTileRange.of(12, 1206, 1540, 1000))
                .isEqualTo(new CoverageTileRange(1000, -8239, -8229, 4960, 4970));
        assertThat(CoverageTileRange.of(12, 1207, 1540, 1000))
                .isEqualTo(new CoverageTileRange(1000, -8229, -8219, 4960, 4970));
    }

    @Test
    void theWholeWorldFitsTheCoarsestGrid() {
        assertThat(CoverageTileRange.of(0, 0, 0, 40000))
                .isEqualTo(new CoverageTileRange(40000, -501, 500, -501, 500));
    }

    @Test
    void acceptsGridsDownToHalfAPixelOfA256PixelTile() {
        // 20 km cells are 0.51 px at zoom 2 and 50 m cells 0.65 px at zoom 11.
        assertThat(CoverageTileRange.of(2, 0, 0, 20000).maxCellX()).isEqualTo(-501);
        assertThat(CoverageTileRange.of(11, 0, 0, 50).minCellX()).isEqualTo(-400751);
    }

    @Test
    void rejectsGridsTooFineForTheZoom() {
        assertThatThrownBy(() -> CoverageTileRange.of(1, 0, 0, 20000))
                .isInstanceOf(IllegalArgumentException.class)
                .hasMessageContaining("too fine");
        assertThatThrownBy(() -> CoverageTileRange.of(11, 0, 0, 20))
                .isInstanceOf(IllegalArgumentException.class)
                .hasMessageContaining("too fine");
    }

    @Test
    void rejectsTilesOutsideTheZoom() {
        assertThatThrownBy(() -> CoverageTileRange.of(2, 4, 0, 40000)).isInstanceOf(IllegalArgumentException.class);
        assertThatThrownBy(() -> CoverageTileRange.of(2, 0, -1, 40000)).isInstanceOf(IllegalArgumentException.class);
        assertThatThrownBy(() -> CoverageTileRange.of(-1, 0, 0, 40000)).isInstanceOf(IllegalArgumentException.class);
        assertThatThrownBy(() -> CoverageTileRange.of(25, 0, 0, 20)).isInstanceOf(IllegalArgumentException.class);
    }
}
