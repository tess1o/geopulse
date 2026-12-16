import { describe, expect, it } from 'vitest'
import { computeTimelineSummary } from './timelineSummary'

describe('timeline summary', () => {
  const trip = { type: 'trip', timestamp: '2026-10-13T23:00:00Z', tripDuration: 7200, distanceMeters: 20000 }
  const stay = { type: 'stay', locationName: 'Home', stayDuration: 3600 }
  it('counts events once, distinct places, distance and known moving time only', () => {
    expect(computeTimelineSummary([trip, stay, { ...stay }, { type: 'dataGap', durationSeconds: 500 }, { type: 'trip', tripDuration: null }]))
      .toEqual({ distance: 20000, movingTime: 7200, stays: 2, places: 1 })
  })
  it('clips overnight moving time and distance to the day portion', () => {
    const bounds = () => ({ start: Date.parse('2026-10-14T00:00:00Z'), end: Date.parse('2026-10-15T00:00:00Z') })
    expect(computeTimelineSummary([trip], bounds)).toEqual({ distance: 10000, movingTime: 3600, stays: 0, places: 0 })
  })
  it('excludes unknown durations and handles an empty range', () => {
    expect(computeTimelineSummary([{ ...trip, tripDuration: undefined }, { ...trip, tripDuration: -1 }]).movingTime).toBe(0)
    expect(computeTimelineSummary([])).toEqual({ distance: 0, movingTime: 0, stays: 0, places: 0 })
  })
  it('handles a 25-hour day and distinct place identities', () => {
    const start = Date.parse('2026-10-25T00:00:00Z')
    const end = Date.parse('2026-10-26T01:00:00Z')
    const item = { ...trip, timestamp: '2026-10-24T23:00:00Z', tripDuration: 27 * 3600, distanceMeters: 27000 }
    const summary = computeTimelineSummary([item, { ...stay, favoriteId: 1 }, { ...stay, favoriteId: 1 }, { ...stay, favoriteId: 2 }])
    expect(summary.places).toBe(2)
    expect(computeTimelineSummary([item], () => ({ start, end }))).toEqual({ distance: 25000, movingTime: 25 * 3600, stays: 0, places: 0 })
  })
  it('clips distance with explicit endpoints while excluding an unknown moving duration', () => {
    const item = { ...trip, tripDuration: null, endTime: '2026-10-14T01:00:00Z' }
    const bounds = () => ({ start: Date.parse('2026-10-14T00:00:00Z'), end: Date.parse('2026-10-15T00:00:00Z') })
    expect(computeTimelineSummary([item], bounds)).toEqual({ distance: 10000, movingTime: 0, stays: 0, places: 0 })
  })
})
