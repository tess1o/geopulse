import { describe, expect, it } from 'vitest'
import { calendarDate, calendarDay, zonedInstant, zonedParts } from './zonedDateTime'

describe('favorite date and time input', () => {
  it('interprets a date-only input as midnight in the profile timezone', () => {
    expect(zonedInstant('2026-06-01', '', 'Europe/Kyiv').instant).toBe('2026-05-31T21:00:00.000Z')
    expect(calendarDay(calendarDate('2026-06-01'))).toBe('2026-06-01')
  })
  it('rejects a skipped DST time and accepts each side of the jump', () => {
    expect(zonedInstant('2026-03-08', '02:30', 'America/New_York')).toMatchObject({ instant: null, exists: false })
    expect(zonedInstant('2026-03-08', '01:30', 'America/New_York').instant).toBe('2026-03-08T06:30:00.000Z')
    expect(zonedInstant('2026-03-08', '03:30', 'America/New_York').instant).toBe('2026-03-08T07:30:00.000Z')
  })
  it('recognizes non-midnight imported seconds', () => {
    expect(zonedParts('2026-05-31T21:00:00.123Z', 'Europe/Kyiv')).toMatchObject({ date: '2026-06-01', time: '00:00', midnight: false })
  })
})
