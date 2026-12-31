/**
 * Wording and links of a memory card, from the facts the backend returns (see docs/design/memory-inbox.md).
 * Card dates are local calendar dates (`YYYY-MM-DD`) where the user was; they are formatted as calendar dates and
 * never converted through a timezone. Sentences are whole messages per locale, never stitched from fragments, and
 * claim only what the facts say: "recorded", nights away (not nights in one city), travel recorded (not one flight).
 */
import { t } from '@/locales'
import { formatDistanceForUnit } from '@/utils/measurementFormatters'

const isLeapYear = (year) => (year % 4 === 0 && year % 100 !== 0) || year % 400 === 0

/** `YYYY-MM-DD` to {year, month, day}; null when malformed. */
const parseDate = (value) => {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(String(value || ''))
  return match ? { year: Number(match[1]), month: Number(match[2]), day: Number(match[3]) } : null
}

const toIso = ({ year, month, day }) =>
  `${String(year).padStart(4, '0')}-${String(month).padStart(2, '0')}-${String(day).padStart(2, '0')}`

/** The same date {@code years} later; Feb 29 becomes Feb 28 in a year that is not a leap year. */
export const plusYears = (isoDate, years) => {
  const date = parseDate(isoDate)
  if (!date) return null
  const year = date.year + years
  const day = date.month === 2 && date.day === 29 && !isLeapYear(year) ? 28 : date.day
  return toIso({ year, month: date.month, day })
}

const nextDay = (isoDate) => {
  const date = parseDate(isoDate)
  const next = new Date(Date.UTC(date.year, date.month - 1, date.day + 1))
  return next.toISOString().slice(0, 10)
}

/** Whether {@code today} is an anniversary of one of the card's local dates (at most 400 dates are checked). */
export const isOnThisDay = (card, today) => {
  if (!card?.localStart || !today || !card.yearsAgo) return false
  const last = card.localEnd || card.localStart
  let day = card.localStart
  for (let checked = 0; checked < 400 && day <= last; checked++) {
    if (plusYears(day, card.yearsAgo) === today) return true
    day = nextDay(day)
  }
  return false
}

/** Today's date in {@code timeZone}, as `YYYY-MM-DD`. */
export const todayIn = (timeZone, now = new Date()) => {
  try {
    return new Intl.DateTimeFormat('en-CA', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit' }).format(now)
  } catch {
    return now.toISOString().slice(0, 10)
  }
}

/** A calendar date in the reader's language, without any timezone conversion. */
export const formatCalendarDate = (isoDate, locale, options = { day: 'numeric', month: 'short', year: 'numeric' }) => {
  const date = parseDate(isoDate)
  if (!date) return ''
  return new Intl.DateTimeFormat(locale, { ...options, timeZone: 'UTC' })
    .format(new Date(Date.UTC(date.year, date.month - 1, date.day)))
}

/** "14 Dec 2023" or "14 – 17 Dec 2023". */
export const formatDateRange = (start, end, locale) => {
  if (!start) return ''
  if (!end || end === start) return formatCalendarDate(start, locale)
  const from = parseDate(start)
  const to = parseDate(end)
  try {
    const format = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })
    return format.formatRange(new Date(Date.UTC(from.year, from.month - 1, from.day)),
      new Date(Date.UTC(to.year, to.month - 1, to.day)))
  } catch {
    return `${formatCalendarDate(start, locale)} – ${formatCalendarDate(end, locale)}`
  }
}

/** Icon and colour family of each kind of memory; the kind is always named in text too. */
const KINDS = {
  JOURNEY: { icon: 'pi pi-send', tone: 'journey' },
  LONG_TRIP: { icon: 'pi pi-directions', tone: 'journey' },
  CITY_VISIT: { icon: 'pi pi-map-marker', tone: 'city' },
  PLACE_VISIT: { icon: 'pi pi-map-marker', tone: 'city' },
  NOTE: { icon: 'pi pi-pencil', tone: 'personal' },
  NAMED_TRIP: { icon: 'pi pi-briefcase', tone: 'personal' },
  LABEL: { icon: 'pi pi-tag', tone: 'personal' },
  FIRST_COUNTRY: { icon: 'pi pi-flag', tone: 'first' },
  FIRST_CITY: { icon: 'pi pi-flag', tone: 'first' },
  PLACE: { icon: 'pi pi-compass', tone: 'rediscover' },
  WEEK: { icon: 'pi pi-calendar', tone: 'city' }
}

export const kindOf = (card) => KINDS[card?.subject] || { icon: 'pi pi-images', tone: 'journey' }

export const kindLabel = (card) => t(`memories.card.kinds.${card.subject}`)

/** What the memory is called. A whole week has no name of its own, so it is named by how long ago it was. */
export const headlineOf = (card, { current = true } = {}) => {
  if (card.subject !== 'WEEK') return card.headline
  return t(current ? 'memories.card.weekAgo' : 'memories.card.weekEarlier', { count: card.yearsAgo }, card.yearsAgo)
}

/** When it was, relative to the edition: "On this day, 3 years ago", or "3 years earlier" in an older edition. */
export const whenText = (card, { current, today }) => {
  const years = card.yearsAgo
  // The headline of a week says it already.
  if (card.type === 'REDISCOVER' || card.subject === 'WEEK' || !years) return ''
  if (!current) return t('memories.card.earlier', { count: years }, years)
  if (isOnThisDay(card, today)) return t('memories.card.onThisDay', { count: years }, years)
  return card.type === 'PAST_WEEK'
    ? t('memories.card.thisWeek', { count: years }, years)
    : t('memories.card.yearsAgo', { count: years }, years)
}

const MODES = ['WALK', 'RUNNING', 'BICYCLE', 'CAR', 'MOTORCYCLE', 'PUBLIC_TRANSPORT', 'TRAIN', 'FLIGHT', 'BOAT']

/** The sentences that tell the memory, from its facts; none are invented when a fact is missing. */
export const storyLines = (card, { locale, unit } = {}) => {
  const facts = card.facts || {}
  const distance = (km) => formatDistanceForUnit(km * 1000, { unit, rounded: true })
  const mode = MODES.includes(facts.movementType) ? t(`memories.card.modes.${facts.movementType}`) : null
  const lines = []
  const travelLine = () => {
    if (facts.distanceKm > 0) {
      lines.push(mode
        ? t('memories.card.story.travelBy', { distance: distance(facts.distanceKm), mode })
        : t('memories.card.story.travel', { distance: distance(facts.distanceKm) }))
    }
  }
  const journeyLines = () => {
    if (facts.nights > 0) {
      lines.push(facts.nightsAtLeast
        ? t('memories.card.story.atLeastNightsAway', { count: facts.nights }, facts.nights)
        : t('memories.card.story.nightsAway', { count: facts.nights }, facts.nights))
    } else if (facts.nights === 0) {
      lines.push(t('memories.card.story.dayOut'))
    }
    travelLine()
    if (facts.distanceFromHomeKm > 0) {
      lines.push(t('memories.card.story.fromHome', { distance: distance(facts.distanceFromHomeKm) }))
    }
  }
  switch (card.subject) {
    case 'JOURNEY':
      journeyLines()
      break
    case 'NAMED_TRIP':
    case 'LABEL':
      lines.push(t('memories.card.story.started', { date: formatCalendarDate(card.localStart, locale) }))
      journeyLines()
      break
    case 'CITY_VISIT':
    case 'PLACE_VISIT': {
      const minutes = facts.durationMinutes || 0
      if (minutes >= 60) {
        const hours = Math.round(minutes / 60)
        lines.push(t('memories.card.story.hoursHere', { count: hours }, hours))
      } else if (minutes > 0) {
        lines.push(t('memories.card.story.minutesHere', { count: minutes }, minutes))
      }
      if (facts.distanceFromHomeKm > 0) {
        lines.push(t('memories.card.story.fromHome', { distance: distance(facts.distanceFromHomeKm) }))
      }
      break
    }
    case 'WEEK': {
      lines.push(facts.placeCount > 0
        ? t('memories.card.story.weekPlaces', { count: facts.placeCount }, facts.placeCount)
        : t('memories.card.story.weekAtHome'))
      const visit = facts.longestVisit
      if (visit) {
        const day = formatCalendarDate(visit.date, locale, { weekday: 'long' })
        const hours = Math.round(visit.durationMinutes / 60)
        lines.push(visit.durationMinutes >= 60
          ? t('memories.card.story.weekLongestHours', { place: visit.name, day, count: hours }, hours)
          : t('memories.card.story.weekLongestMinutes', { place: visit.name, day, count: visit.durationMinutes }, visit.durationMinutes))
      }
      travelLine()
      if (facts.distanceFromHomeKm > 0) {
        lines.push(t('memories.card.story.weekFarthest', { distance: distance(facts.distanceFromHomeKm) }))
      }
      break
    }
    case 'LONG_TRIP':
      if (facts.distanceKm > 0) {
        lines.push(mode
          ? t('memories.card.story.longTripBy', { distance: distance(facts.distanceKm), mode })
          : t('memories.card.story.longTrip', { distance: distance(facts.distanceKm) }))
      }
      break
    case 'FIRST_COUNTRY':
      lines.push(t('memories.card.story.firstCountry'))
      break
    case 'FIRST_CITY':
      lines.push(t('memories.card.story.firstCity'))
      break
    case 'PLACE':
      if (facts.visitDays && facts.firstVisit && facts.lastVisit) {
        const month = { month: 'long', year: 'numeric' }
        lines.push(t('memories.card.story.rediscover', {
          count: facts.visitDays,
          from: formatCalendarDate(facts.firstVisit, locale, month),
          to: formatCalendarDate(facts.lastVisit, locale, month)
        }, facts.visitDays))
        lines.push(t('memories.card.story.noVisitSince'))
      }
      break
    default:
      break
  }
  return lines
}

/** Badges such as "First recorded visit to Portugal". */
export const badgeLines = (card) => (card.badges || []).map(badge => ({
  type: badge.type,
  name: badge.name,
  text: badge.type === 'FIRST_COUNTRY'
    ? t('memories.card.firstCountry', { name: badge.name })
    : t('memories.card.firstCity', { name: badge.name })
}))

/** The years of the memories shown, for the edition summary: "2019 – 2023" or "2021". */
export const yearsSpan = (cards, editionDate) => {
  const editionYear = parseDate(editionDate)?.year
  const years = (cards || []).filter(card => card.type !== 'REDISCOVER' && card.localStart)
    .map(card => parseDate(card.localStart).year)
    .filter(year => !editionYear || year <= editionYear)
  if (years.length === 0) return ''
  const first = Math.min(...years)
  const last = Math.max(...years)
  return first === last ? String(first) : `${first} – ${last}`
}

/** The router location and label of the card's main button. */
export const primaryAction = (card) => {
  const action = card.action || {}
  if (action.type === 'TRIP') {
    return { label: t('memories.card.actions.openTrip'), to: `/app/trips/${action.tripId}` }
  }
  if (action.type === 'PLACE') {
    return { label: t('memories.card.actions.viewVisits'), to: `/app/place-details/${action.placeType}/${action.placeId}` }
  }
  const query = { start: action.start, end: action.end || action.start }
  if (action.focusTime) query.focusTime = action.focusTime
  const label = card.subject === 'LABEL'
    ? t('memories.card.actions.openLabel')
    : query.start === query.end ? t('memories.card.actions.openDay') : t('memories.card.actions.openDays')
  return { label, to: { path: '/app/timeline', query } }
}

/** The label of a Hide menu choice. */
export const hideLabel = (target) => {
  switch (target.kind) {
    case 'MEMORY':
    case 'EVENT':
      return t('memories.hide.memory')
    case 'DATES':
      return t('memories.hide.dates')
    default:
      return t('memories.hide.place', { label: target.label })
  }
}

/** The Sunday a week before or after an edition date. */
export const shiftEdition = (editionDate, weeks) => {
  const date = parseDate(editionDate)
  if (!date) return null
  return new Date(Date.UTC(date.year, date.month - 1, date.day + 7 * weeks)).toISOString().slice(0, 10)
}

/** The edition a date belongs to: the Sunday on or before it. */
export const editionOf = (isoDate) => {
  const date = parseDate(isoDate)
  if (!date) return null
  const day = new Date(Date.UTC(date.year, date.month - 1, date.day))
  day.setUTCDate(day.getUTCDate() - day.getUTCDay())
  return day.toISOString().slice(0, 10)
}

/** The day the first anniversaries can appear: one year after the first recorded date. */
export const firstMemoriesDate = (historyStart) => plusYears(historyStart, 1)
