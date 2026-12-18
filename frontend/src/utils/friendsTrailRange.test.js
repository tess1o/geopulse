import dayjs from 'dayjs'
import utc from 'dayjs/plugin/utc'
import timezonePlugin from 'dayjs/plugin/timezone'
import { describe, expect, it } from 'vitest'
import { getFriendTrailRangeRequest } from './friendsTrailRange'

dayjs.extend(utc)
dayjs.extend(timezonePlugin)

describe('friend trail range request', () => {
  it.each([['1h', 60], ['6h', 360]])('asks for a fixed window for %s', (trailRange, minutes) => {
    expect(getFriendTrailRangeRequest({ trailRange })).toEqual({ trailRange, minutes, nowIso: null })
  })

  it('asks for minutes since midnight in the user timezone for today', () => {
    const now = dayjs.utc('2026-12-18T10:30:00Z').tz('Europe/Kyiv')
    expect(getFriendTrailRangeRequest({ trailRange: 'today', nowInUserTimezone: now })).toEqual({
      trailRange: 'today',
      minutes: 750,
      nowIso: '2026-12-18T10:30:00.000Z'
    })
  })

  it('never sends an end time, so the server always anchors the trail to now', () => {
    const now = dayjs.utc('2026-12-18T10:30:00Z').tz('America/New_York')
    for (const trailRange of ['1h', '6h', 'today']) {
      expect(getFriendTrailRangeRequest({ trailRange, nowInUserTimezone: now })).not.toHaveProperty('endTime')
    }
  })
})
