import { describe, expect, it } from 'vitest'
import { mergeLocationPaths, mergeTimelineItems, mergeTimeWindows, planTimelineLoadWindows } from './timelineLoadWindows'

const days = (count) => Array.from({ length: count }, (_, index) => `2026-11-${String(index + 1).padStart(2, '0')}`)

describe('planTimelineLoadWindows', () => {
  it('returns null when the range fits the limit', () => {
    expect(planTimelineLoadWindows(days(30), { totalItems: 150, limit: 150 })).toBeNull()
  })

  it('returns null for a single day, which cannot be split', () => {
    expect(planTimelineLoadWindows(days(1), { totalItems: 400, limit: 150 })).toBeNull()
  })

  it('sizes windows so each holds about the limit', () => {
    const windows = planTimelineLoadWindows(days(30), { totalItems: 300, limit: 150 })
    expect(windows.map(window => window.days)).toEqual([15, 15])
    expect(windows[0]).toMatchObject({ startDay: '2026-11-01', endDay: '2026-11-15' })
    expect(windows[1]).toMatchObject({ startDay: '2026-11-16', endDay: '2026-11-30' })
  })

  it('falls back to one day per window on very busy ranges', () => {
    const windows = planTimelineLoadWindows(days(3), { totalItems: 900, limit: 150 })
    expect(windows).toHaveLength(3)
  })
})

describe('mergeTimelineItems', () => {
  it('keeps an item returned by both windows once and sorts by time', () => {
    const overnight = { type: 'stay', id: 7, timestamp: '2026-11-15T20:00:00Z', stayDuration: 40000 }
    const merged = mergeTimelineItems(
      [{ type: 'trip', id: 1, timestamp: '2026-11-15T08:00:00Z' }, overnight],
      [{ ...overnight }, { type: 'stay', id: 8, timestamp: '2026-11-16T12:00:00Z' }]
    )
    expect(merged.map(item => `${item.type}:${item.id}`)).toEqual(['trip:1', 'stay:7', 'stay:8'])
  })
})

describe('mergeTimeWindows', () => {
  it('covers both windows', () => {
    expect(mergeTimeWindows(
      { start: '2026-11-01T00:00:00Z', end: '2026-11-15T23:59:59Z' },
      { start: '2026-11-16T00:00:00Z', end: '2026-11-30T23:59:59Z' }
    )).toEqual({ start: '2026-11-01T00:00:00Z', end: '2026-11-30T23:59:59Z' })
    expect(mergeTimeWindows(null, { start: 'a', end: 'b' })).toEqual({ start: 'a', end: 'b' })
  })
})

describe('mergeLocationPaths', () => {
  it('joins points and segments of consecutive windows', () => {
    const merged = mergeLocationPaths(
      { points: [{ id: 1 }], segments: [[{ id: 1 }]], startTime: 's1', endTime: 'e1' },
      { points: [{ id: 2 }], segments: [[{ id: 2 }]], startTime: 's2', endTime: 'e2' }
    )
    expect(merged.points).toHaveLength(2)
    expect(merged.segments).toHaveLength(2)
    expect(merged).toMatchObject({ startTime: 's1', endTime: 'e2' })
  })
})
