package org.github.tess1o.geopulse.coverage.model;

/** A tile of 64 x 64 cells of one grid. */
public record CoverageTileKey(int gridMeters, long tileX, long tileY) {
}
