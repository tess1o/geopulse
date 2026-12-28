// Coverage is drawn as 256 px map tiles in the XYZ scheme over Web Mercator. A tile's cell count is bounded by its
// size and grid, so no tile is ever truncated; the raster and vector maps draw tiles the same way.

// Mirrors CoverageDefaults on the backend.
export const COVERAGE_GRID_SIZES = Object.freeze([20, 50, 250, 1000, 5000, 20000, 40000])
const MAX_TILE_CELLS_PER_SIDE = 512
const SAMPLE_SPACING_METERS = 10
const SAMPLE_RADIUS_METERS = 20

const HALF_WORLD_METERS = 20037508.342789244
const MAX_MERCATOR_LATITUDE = 85.0511287798066
export const COVERAGE_TILE_SIZE = 256

// Auto shows the finest grid whose cells are at least this wide on screen.
const AUTO_MIN_CELL_PIXELS = 2.5
// Grid steps finer (positive) or coarser (negative) than Auto.
export const COVERAGE_DETAIL_LEVELS = Object.freeze({ less: -1, auto: 0, more: 1 })
// Cells crossed this many times or more are drawn fully shaded.
const FULL_SHADE_CROSSINGS = 100

export const tileSpanMeters = z => 2 * HALF_WORLD_METERS / 2 ** z

export const coverageTileKey = (z, x, y) => `${z}/${x}/${y}`

/** The grid drawn on tiles of zoom `z`, never finer than the backend serves for that zoom. */
export const coverageGridForZoom = (z, detail = 'auto') => {
  const span = tileSpanMeters(z)
  const last = COVERAGE_GRID_SIZES.length - 1
  const autoIndex = COVERAGE_GRID_SIZES.findIndex(grid => grid * COVERAGE_TILE_SIZE / span >= AUTO_MIN_CELL_PIXELS)
  const finestIndex = COVERAGE_GRID_SIZES.findIndex(grid => span / grid <= MAX_TILE_CELLS_PER_SIDE)
  const index = (autoIndex === -1 ? last : autoIndex) - (COVERAGE_DETAIL_LEVELS[detail] ?? 0)
  return COVERAGE_GRID_SIZES[Math.min(last, Math.max(finestIndex === -1 ? last : finestIndex, index))]
}

/**
 * Shade from how often paths crossed a cell. A path across a cell leaves a sample every 10 m along the cell and the
 * 20 m radius on both sides, so the scale is the same for every grid, tile and view and tiles meet without seams.
 */
export const coverageCellOpacity = (count, grid, minOpacity, maxOpacity) => {
  if (!Number.isFinite(count) || count <= 0) return minOpacity
  const crossings = count * SAMPLE_SPACING_METERS / (grid + 2 * SAMPLE_RADIUS_METERS)
  const shade = Math.min(1, Math.log1p(crossings) / Math.log1p(FULL_SHADE_CROSSINGS))
  return minOpacity + shade * (maxOpacity - minOpacity)
}

/** Draws `[cellX, cellY, count]` cells of `grid` onto a square canvas of `size` pixels showing tile `z/x/y`. */
export const drawCoverageTile = (context, cells, { z, x, y, grid, size, color, minOpacity, maxOpacity }) => {
  const span = tileSpanMeters(z)
  const scale = size / span
  const left = -HALF_WORLD_METERS + x * span
  const top = HALF_WORLD_METERS - y * span
  context.clearRect(0, 0, size, size)
  context.fillStyle = color
  for (const [cellX, cellY, count] of cells) {
    // Rounded edges are shared by neighbouring cells; a cell is at least a pixel.
    const x0 = Math.round((cellX * grid - left) * scale)
    const x1 = Math.max(x0 + 1, Math.round(((cellX + 1) * grid - left) * scale))
    const y0 = Math.round((top - (cellY + 1) * grid) * scale)
    const y1 = Math.max(y0 + 1, Math.round((top - cellY * grid) * scale))
    context.globalAlpha = coverageCellOpacity(count, grid, minOpacity, maxOpacity)
    context.fillRect(x0, y0, x1 - x0, y1 - y0)
  }
  context.globalAlpha = 1
}

const lonToTileX = (lon, tiles) => Math.floor((lon + 180) / 360 * tiles)
const latToTileY = (lat, tiles) => {
  const radians = Math.max(-MAX_MERCATOR_LATITUDE, Math.min(MAX_MERCATOR_LATITUDE, lat)) * Math.PI / 180
  return Math.floor((1 - Math.log(Math.tan(radians) + 1 / Math.cos(radians)) / Math.PI) / 2 * tiles)
}

/**
 * Keys of the zoom `z` tiles that intersect the bounds, in degrees. Longitudes past ±180, as on a world copy, wrap
 * around; a view wider than the world holds every column once.
 */
export const coverageTileKeysInView = ({ west, south, east, north }, z) => {
  const tiles = 2 ** z
  let minX = lonToTileX(west, tiles)
  let maxX = Math.ceil((east + 180) / 360 * tiles) - 1
  if (maxX - minX + 1 >= tiles) {
    minX = 0
    maxX = tiles - 1
  }
  const clampY = value => Math.min(tiles - 1, Math.max(0, value))
  const minY = clampY(latToTileY(north, tiles))
  const maxY = clampY(latToTileY(south, tiles))
  const keys = []
  for (let x = minX; x <= maxX; x += 1) {
    const column = ((x % tiles) + tiles) % tiles
    for (let y = minY; y <= maxY; y += 1) {
      keys.push(coverageTileKey(z, column, y))
    }
  }
  return keys
}

const FAILED = -1

/**
 * What the loaded tiles say about a view: whether tiles are still loading, whether any in view failed, and whether
 * every tile in view loaded without cells. A tile not loaded yet counts as neither failed nor empty.
 */
export const createCoverageTileTracker = () => {
  const results = new Map()
  let pending = 0
  return {
    started() {
      pending += 1
    },
    /** A request ended; `key` is null when its result no longer applies. */
    settled(key, cellCount) {
      pending = Math.max(0, pending - 1)
      if (key !== null) results.set(key, cellCount)
    },
    failed(key) {
      this.settled(key, FAILED)
    },
    reset() {
      results.clear()
    },
    state(keysInView) {
      const known = keysInView.map(key => results.get(key))
      return {
        loading: pending > 0,
        error: known.includes(FAILED),
        empty: known.length > 0 && known.every(count => count === 0)
      }
    }
  }
}
