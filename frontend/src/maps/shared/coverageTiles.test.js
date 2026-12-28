import { describe, expect, it, vi } from 'vitest'
import L from 'leaflet'
import {
  coverageCellOpacity,
  coverageGridForZoom,
  coverageTileKeysInView,
  createCoverageTileTracker,
  drawCoverageTile,
  tileSpanMeters
} from './coverageTiles'

describe('coverage grid for a tile zoom', () => {
  // The zoom bands the page used before tiles, for 256 px tiles.
  const previousAuto = zoom => zoom <= 4 ? 40000 : zoom <= 6 ? 20000 : zoom <= 8 ? 5000 : zoom <= 10 ? 1000
    : zoom <= 12 ? 250 : zoom <= 14 ? 50 : 20

  it.each(Array.from({ length: 23 }, (_, zoom) => zoom))('keeps the previous Auto grid at zoom %s', zoom => {
    expect(coverageGridForZoom(zoom)).toBe(previousAuto(zoom))
    expect(coverageGridForZoom(zoom, 'auto')).toBe(previousAuto(zoom))
  })

  it('moves one grid step finer or coarser than Auto', () => {
    expect(coverageGridForZoom(14, 'more')).toBe(20)
    expect(coverageGridForZoom(13, 'more')).toBe(20)
    expect(coverageGridForZoom(12, 'more')).toBe(50)
    expect(coverageGridForZoom(11, 'more')).toBe(50)
    expect(coverageGridForZoom(8, 'more')).toBe(1000)
    expect(coverageGridForZoom(13, 'less')).toBe(250)
    expect(coverageGridForZoom(5, 'less')).toBe(40000)
  })

  it('stays within the grids and what the backend serves for the zoom', () => {
    expect(coverageGridForZoom(18, 'more')).toBe(20)
    expect(coverageGridForZoom(3, 'less')).toBe(40000)
    // One step finer than 40 km would be under half a pixel at zoom 1 and 0.
    expect(coverageGridForZoom(2, 'more')).toBe(20000)
    expect(coverageGridForZoom(1, 'more')).toBe(40000)
    expect(coverageGridForZoom(0, 'more')).toBe(40000)
    for (let zoom = 2; zoom <= 22; zoom += 1) {
      expect(tileSpanMeters(zoom) / coverageGridForZoom(zoom, 'more')).toBeLessThanOrEqual(512)
    }
  })
})

describe('coverage cell shade', () => {
  it('scales with crossings on the same scale for every grid', () => {
    // A crossing leaves (grid + 40) / 10 samples.
    expect(coverageCellOpacity(6, 20, 0.15, 0.85)).toBeCloseTo(coverageCellOpacity(4004, 40000, 0.15, 0.85), 9)
    expect(coverageCellOpacity(0, 20, 0.15, 0.85)).toBe(0.15)
    expect(coverageCellOpacity(600, 20, 0.15, 0.85)).toBeCloseTo(0.85, 9)
    expect(coverageCellOpacity(6000, 20, 0.15, 0.85)).toBe(0.85)
    expect(coverageCellOpacity(6, 20, 0.15, 0.85)).toBeLessThan(coverageCellOpacity(60, 20, 0.15, 0.85))
  })
})

describe('drawing a coverage tile', () => {
  const recordingContext = () => {
    const rects = []
    const context = {
      globalAlpha: 1,
      clearRect: vi.fn(),
      fillRect: vi.fn((x, y, width, height) => rects.push({ x, y, width, height, alpha: context.globalAlpha }))
    }
    return { context, rects }
  }

  it('places cells where Leaflet projects them, with shared edges', () => {
    const z = 15
    const grid = 20
    const size = 512
    const origin = L.CRS.EPSG3857.project(L.latLng(50.45, 30.52))
    const cellX = Math.floor(origin.x / grid)
    const cellY = Math.floor(origin.y / grid)
    // The tile holding the cell's north-west corner.
    const corner = L.CRS.EPSG3857.unproject(L.point(cellX * grid, (cellY + 1) * grid))
    const tilePoint = L.CRS.EPSG3857.latLngToPoint(corner, z).divideBy(256).floor()
    const { context, rects } = recordingContext()

    drawCoverageTile(context, [[cellX, cellY, 6], [cellX + 1, cellY, 600], [cellX, cellY - 1, 1]],
      { z, x: tilePoint.x, y: tilePoint.y, grid, size, color: '#1d4ed8', minOpacity: 0.15, maxOpacity: 0.85 })

    const expectedNorthWest = L.CRS.EPSG3857.latLngToPoint(corner, z).subtract(tilePoint.multiplyBy(256)).multiplyBy(2)
    expect(context.clearRect).toHaveBeenCalledWith(0, 0, size, size)
    expect(rects[0].x).toBe(Math.round(expectedNorthWest.x))
    expect(rects[0].y).toBe(Math.round(expectedNorthWest.y))
    // 20 m at zoom 15 is 4.19 px of a 256 px tile, drawn here at twice the size.
    expect(rects[0].width).toBeGreaterThanOrEqual(8)
    expect(rects[0].width).toBeLessThanOrEqual(9)
    expect(rects[1].x).toBe(rects[0].x + rects[0].width)
    expect(rects[2].y).toBe(rects[0].y + rects[0].height)
    expect(rects[1].alpha).toBe(0.85)
    expect(rects[2].alpha).toBeLessThan(rects[0].alpha)
    expect(context.globalAlpha).toBe(1)
  })

  it('draws cells smaller than a pixel as a pixel', () => {
    const { context, rects } = recordingContext()
    drawCoverageTile(context, [[0, -1, 1]],
      { z: 2, x: 2, y: 2, grid: 20000, size: 256, color: '#000', minOpacity: 0.15, maxOpacity: 0.85 })
    expect(rects).toEqual([expect.objectContaining({ x: 0, y: 0, width: 1, height: 1 })])
  })
})

describe('coverage tiles in view', () => {
  it('lists the tiles that intersect the bounds', () => {
    const keys = coverageTileKeysInView({ west: -74.1, south: 40.6, east: -73.9, north: 40.8 }, 12)
    expect(keys).toHaveLength(16)
    expect(keys[0]).toBe('12/1204/1538')
    expect(keys.at(-1)).toBe('12/1207/1541')
    expect(keys).toContain('12/1206/1540')
  })

  it('wraps columns across the antimeridian and holds each column once for views wider than the world', () => {
    expect(coverageTileKeysInView({ west: 170, south: -10, east: 190, north: 10 }, 2))
      .toEqual(['2/3/1', '2/3/2', '2/0/1', '2/0/2'])
    expect(coverageTileKeysInView({ west: -400, south: -10, east: 400, north: 10 }, 1))
      .toEqual(['1/0/0', '1/0/1', '1/1/0', '1/1/1'])
    expect(coverageTileKeysInView({ west: -180, south: -90, east: 180, north: 90 }, 0)).toEqual(['0/0/0'])
  })
})

describe('coverage tile tracker', () => {
  it('reports loading, failed and empty views from the tiles in view', () => {
    const tracker = createCoverageTileTracker()
    tracker.started()
    tracker.started()
    expect(tracker.state(['a', 'b'])).toEqual({ loading: true, error: false, empty: false })

    tracker.settled('a', 0)
    tracker.settled('b', 0)
    expect(tracker.state(['a', 'b'])).toEqual({ loading: false, error: false, empty: true })
    expect(tracker.state(['a', 'c']).empty).toBe(false)

    tracker.started()
    tracker.failed('c')
    expect(tracker.state(['a', 'c'])).toEqual({ loading: false, error: true, empty: false })
    expect(tracker.state(['a']).error).toBe(false)

    tracker.started()
    tracker.reset()
    tracker.settled(null, 5)
    expect(tracker.state(['a'])).toEqual({ loading: false, error: false, empty: false })
  })
})
