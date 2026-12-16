import { describe, expect, it } from 'vitest'
import { appliesAt, statusAt, groupHistories, matchesName, matchesStatusFilter, endingOf, gapsOf, favoritesForPeriod, rankByValidity, hasOtherHistoryPeriods } from './favoriteHistory'

const before = '2026-01-01T00:00:00Z'
const change = '2026-06-01T12:00:00Z'
const after = '2027-01-01T00:00:00Z'
const old = { id: 1, historyId: 'shop', name: 'Coffee', validUntil: change }
const next = { id: 2, historyId: 'shop', name: 'Salon', validFrom: change }

describe('favorite version periods', () => {
  it('uses half-open intervals, including the Unix epoch', () => {
    expect(appliesAt(old, change)).toBe(false)
    expect(appliesAt(next, change)).toBe(true)
    expect(appliesAt({ validFrom: '1970-01-01T00:00:00Z' }, 0)).toBe(true)
    expect(statusAt(old, change)).toBe('PAST')
    expect(statusAt(next, before)).toBe('SCHEDULED')
  })
  it('groups ordered versions and finds a place by its historical name', () => {
    const [group] = groupHistories([next, old], after)
    expect(group.versions).toEqual([old, next])
    expect(group.representative).toEqual(next)
    expect(matchesName(group, ' coffee ')).toBe(true)
    expect(matchesStatusFilter(group, 'active')).toBe(true)
    expect(matchesStatusFilter(group, 'past')).toBe(true)
  })
  it('keeps a gap inactive and uses future tense until the transition', () => {
    const later = { ...next, validFrom: after }
    const [group] = groupHistories([old, later], change)
    expect(matchesStatusFilter(group, 'active')).toBe(false)
    expect(group.representative).toEqual(later)
    expect(gapsOf([later, old])).toEqual([{ from: change, until: after }])
    expect(endingOf(old, [old, next], before).kind).toBe('willBeReplaced')
    expect(endingOf(old, [old, next], after).kind).toBe('replaced')
    expect(endingOf(old, [old, later], after).kind).toBe('ended')
  })
  it('shows range intersections plus explicit references, including a stay starting before the range', () => {
    const irrelevant = { id: 3, validFrom: after, latitude: 85, longitude: 170 }
    const favorites = [old, next, irrelevant]
    const period = { start: change, end: '2026-06-02T23:59:59.999Z' }
    expect(favoritesForPeriod(favorites, period)).toEqual([next])
    expect(favoritesForPeriod(favorites, period, new Set([old.id]))).toEqual([old, next])
    expect(favoritesForPeriod(favorites, period, new Set([irrelevant.id]))).toEqual([next, irrelevant])
  })
  it('ranks valid choices first without hiding deliberately selectable inactive versions', () => {
    expect(rankByValidity([next, old], before)).toEqual([old, next])
    expect(rankByValidity([old, next], change)).toEqual([next, old])
  })
})

it('routes point and area periods of one history through the same multi-period removal rule', () => {
  expect(hasOtherHistoryPeriods(old, [old])).toBe(false)
  expect(hasOtherHistoryPeriods(old, [old, { ...next, type: 'AREA' }])).toBe(true)
  expect(hasOtherHistoryPeriods(old, [old, { ...next, historyId: 'other' }])).toBe(false)
  expect(hasOtherHistoryPeriods({ id: 3 }, [old, next])).toBe(false)
})
