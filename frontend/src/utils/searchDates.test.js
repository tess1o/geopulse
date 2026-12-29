import { afterEach, describe, expect, it } from 'vitest'
import { useTimezone } from '@/composables/useTimezone'
import { i18n, loadLocale } from '@/locales'
import { formatSearchDay, formatSearchDayWithYear, formatSearchMonth, groupDaysByMonth } from './searchDates'

describe('search dates', () => {
  const timezone = useTimezone()
  const dateFormat = timezone.getDateFormat()
  afterEach(() => {
    timezone.setDateFormat(dateFormat)
    timezone.setTimezone('UTC')
  })

  // The comma depends on the browser's own date data.
  it('writes a day in the order the user picked', () => {
    timezone.setDateFormat('MDY')
    expect(formatSearchDay('2026-12-14')).toBe('Mon, Dec 14')
    timezone.setDateFormat('DMY')
    expect(formatSearchDay('2026-12-14')).toMatch(/^Mon,? 14 Dec$/)
    expect(formatSearchDayWithYear('2026-12-14')).toMatch(/^Mon,? 14 Dec 2026$/)
    expect(formatSearchMonth('2026-12-14')).toBe('December 2026')
  })

  it.each(['Pacific/Kiritimati', 'Pacific/Pago_Pago'])('does not move a calendar day with the timezone (%s)', (zone) => {
    timezone.setTimezone(zone)
    timezone.setDateFormat('DMY')
    expect(formatSearchDay('2026-12-01')).toMatch(/^Tue,? 1 Dec$/)
  })

  it('writes months in the interface language', async () => {
    i18n.global.locale.value = await loadLocale('uk')
    expect(formatSearchMonth('2026-12-14')).toContain('грудень 2026')
  })

  it('groups consecutive days of a month, also across years', () => {
    const days = ['2026-12-14', '2026-12-01', '2025-12-31'].map(date => ({ date }))
    expect(groupDaysByMonth(days)).toEqual([
      { month: '2026-12', days: [days[0], days[1]] },
      { month: '2025-12', days: [days[2]] }
    ])
  })
})
