import { describe, expect, it } from 'vitest'
import { buildSearchMatchesMap, matchKey } from './searchMatchesMap'

const at = { latitude: 49.84, longitude: 24.03 }
const stay = (id, matched, extra) => ({ kind: 'STAY', id, matched, title: `Stay ${id}`, startUtc: '2026-08-09T10:00:00Z', ...at, ...extra })

describe('search matches map', () => {
  it('shows the matched, located evidence of every day', () => {
    const days = [
      { date: '2026-12-03', evidence: [stay(1, ['places'], { metrics: { durationSeconds: 900 } }), stay(2, [])] },
      { date: '2026-08-09', evidence: [stay(3, ['places']), stay(4, ['places'], { latitude: null }),
        { kind: 'NOTE', id: 5, matched: ['text'], title: 'Lunch', snippet: 'Noodles', startUtc: '2026-08-09T11:00:00Z', ...at }] }
    ]
    const map = buildSearchMatchesMap(days)
    expect(map.timeline.map(item => item.id)).toEqual([1, 3])
    expect(map.timeline[0]).toMatchObject({ type: 'stay', locationName: 'Stay 1', stayDuration: 900, ...at })
    expect(map.notes).toEqual([expect.objectContaining({ id: 5, contentMarkdown: 'Noodles' })])
    expect(map.byKey.get(matchKey(map.timeline[1]))).toEqual({ day: days[1], item: days[1].evidence[0] })
  })

  it('shows where a day was when it matched on something without a place', () => {
    const map = buildSearchMatchesMap([{ date: '2026-08-09', evidence: [stay(1, []),
      { kind: 'TRIP', id: 1, matched: [], title: 'WALK', startUtc: '2026-08-09T12:00:00Z', metrics: { durationSeconds: 60, distanceMeters: 80 }, ...at },
      { kind: 'WEATHER', id: 9, matched: ['weather'], ...at }] }])
    expect(map.timeline).toEqual([
      expect.objectContaining({ id: 1, type: 'stay' }),
      expect.objectContaining({ id: 1, type: 'trip', movementType: 'WALK', tripDuration: 60, totalDistanceMeters: 80 })
    ])
  })

  it('draws a stay over midnight once, on the day it started', () => {
    const days = [
      { date: '2026-08-10', evidence: [stay(1, ['places'], { startUtc: '2026-08-10T00:00:00Z' })] },
      { date: '2026-08-09', evidence: [stay(1, ['places'], { startUtc: '2026-08-09T21:00:00Z' })] }
    ]
    const map = buildSearchMatchesMap(days)
    expect(map.timeline).toHaveLength(1)
    expect(map.timeline[0].timestamp).toBe('2026-08-09T21:00:00Z')
    expect(map.byKey.get('stay:1').day.date).toBe('2026-08-09')
  })
})
