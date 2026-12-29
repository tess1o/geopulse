import { useTimezone } from '@/composables/useTimezone'
import { intlLocale } from '@/locales'

// Search days are calendar days ("YYYY-MM-DD"), so they are formatted as such, without a timezone shift.
const calendarDay = date => new Date(`${date}T00:00:00Z`)

const format = (date, options) => {
  const locale = intlLocale()
  // English names the month either way round; follow the date format the user picked.
  const dayFirst = locale.startsWith('en') && useTimezone().getDateFormat().startsWith('DMY')
  return new Intl.DateTimeFormat(dayFirst ? 'en-GB' : locale, { ...options, timeZone: 'UTC' }).format(calendarDay(date))
}

/** "Mon, 14 Dec" */
export const formatSearchDay = date => format(date, { weekday: 'short', day: 'numeric', month: 'short' })

/** "Mon, 14 Dec 2026" */
export const formatSearchDayWithYear = date =>
  format(date, { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' })

/** "December 2026" */
export const formatSearchMonth = date => format(date, { month: 'long', year: 'numeric' })

/** Days (newest first) under their months: [{ month: "2026-12", days: [...] }]. */
export function groupDaysByMonth(days) {
  const groups = []
  for (const day of days) {
    const month = day.date.slice(0, 7)
    if (groups.at(-1)?.month !== month) groups.push({ month, days: [] })
    groups.at(-1).days.push(day)
  }
  return groups
}
