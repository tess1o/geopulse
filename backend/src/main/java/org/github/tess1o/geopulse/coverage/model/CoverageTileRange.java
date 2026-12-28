package org.github.tess1o.geopulse.coverage.model;

import org.github.tess1o.geopulse.coverage.CoverageDefaults;

/**
 * The cells of one grid that intersect a 256 px map tile {@code z/x/y} in the XYZ scheme over Web Mercator
 * (EPSG:3857), inclusive on both ends. A cell that crosses the tile edge belongs to both tiles it touches.
 */
public record CoverageTileRange(int gridMeters, long minCellX, long maxCellX, long minCellY, long maxCellY) {

    private static final double HALF_WORLD_METERS = 20037508.342789244;

    /**
     * @throws IllegalArgumentException when the tile is outside its zoom, or the grid has more than
     *                                  {@link CoverageDefaults#MAX_TILE_CELLS_PER_SIDE} cells along a tile side
     *                                  and is not the coarsest grid, which is always allowed so the world fits the
     *                                  lowest zooms
     */
    public static CoverageTileRange of(int z, long x, long y, int gridMeters) {
        if (z < 0 || z > CoverageDefaults.MAX_TILE_ZOOM) {
            throw new IllegalArgumentException("Tile zoom must be between 0 and " + CoverageDefaults.MAX_TILE_ZOOM);
        }
        long tiles = 1L << z;
        if (x < 0 || x >= tiles || y < 0 || y >= tiles) {
            throw new IllegalArgumentException("Tile x and y must be between 0 and " + (tiles - 1) + " at zoom " + z);
        }
        double span = 2 * HALF_WORLD_METERS / tiles;
        if (span / gridMeters > CoverageDefaults.MAX_TILE_CELLS_PER_SIDE
                && gridMeters != CoverageDefaults.GRID_SIZES_METERS_ORDERED.getLast()) {
            throw new IllegalArgumentException("Grid " + gridMeters + " m is too fine for zoom " + z);
        }
        double minX = -HALF_WORLD_METERS + x * span;
        double maxY = HALF_WORLD_METERS - y * span;
        return new CoverageTileRange(
                gridMeters,
                (long) Math.floor(minX / gridMeters),
                (long) Math.ceil((minX + span) / gridMeters) - 1,
                (long) Math.floor((maxY - span) / gridMeters),
                (long) Math.ceil(maxY / gridMeters) - 1);
    }
}
