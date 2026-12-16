import dayjs from 'dayjs'
import utc from 'dayjs/plugin/utc'
import timezone from 'dayjs/plugin/timezone'

dayjs.extend(utc)
dayjs.extend(timezone)

/**
 * The instant a local date and time stand for in a timezone, for inputs where people pick a day (and maybe a time) in
 * their profile timezone.
 *
 * @param date YYYY-MM-DD
 * @param time HH:mm, or empty for the start of the day
 * @returns {{instant: string|null, exists: boolean, offset: string|null}} the ISO instant; exists is false for a
 *          time a daylight-saving change skips, which has no instant
 */
export const zonedInstant = (date, time, zone) => {
  if (!date) return { instant: null, exists: false, offset: null }
  const local = `${date}T${time || '00:00'}`
  const zoned = dayjs.tz(local, zone)
  if (!zoned.isValid()) return { instant: null, exists: false, offset: null }
  // A skipped local time comes back shifted: compare the wall clock the instant shows with the one asked for
  const exists = zoned.format('YYYY-MM-DDTHH:mm') === local
  return { instant: exists ? zoned.toISOString() : null, exists, offset: zoned.format('Z') }
}

/** The local date and time of an instant in a timezone. */
export const zonedParts = (instant, zone) => {
  if (!instant) return { date: null, time: null, midnight: true }
  const zoned = dayjs(instant).tz(zone)
  const time = zoned.format('HH:mm')
  return {
    date: zoned.format('YYYY-MM-DD'),
    time,
    midnight: time === '00:00' && zoned.second() === 0 && zoned.millisecond() === 0
  }
}

/** YYYY-MM-DD of a date picked in the browser's calendar, which shows the browser's local day. */
export const calendarDay = (pickerDate) => {
  if (!(pickerDate instanceof Date) || Number.isNaN(pickerDate.getTime())) return null
  const month = String(pickerDate.getMonth() + 1).padStart(2, '0')
  const day = String(pickerDate.getDate()).padStart(2, '0')
  return `${pickerDate.getFullYear()}-${month}-${day}`
}

/** The browser-local Date a calendar shows for a YYYY-MM-DD day. */
export const calendarDate = (day) => {
  if (!day) return null
  const [year, month, date] = day.split('-').map(Number)
  return new Date(year, month - 1, date)
}
