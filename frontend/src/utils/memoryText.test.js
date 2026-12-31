import { afterEach, describe, expect, it } from 'vitest'
import { i18n, loadLocale } from '@/locales'
import {
  badgeLines,
  editionOf,
  formatDateRange,
  headlineOf,
  hideLabel,
  isOnThisDay,
  kindLabel,
  kindOf,
  plusYears,
  primaryAction,
  shiftEdition,
  storyLines,
  whenText,
  yearsSpan
} from './memoryText'

const journey = {
  type: 'PAST_WEEK',
  subject: 'JOURNEY',
  yearsAgo: 3,
  localStart: '2023-12-14',
  localEnd: '2023-12-17',
  headline: 'Lisbon',
  facts: { nights: 4, nightsAtLeast: false, distanceKm: 7000, distanceFromHomeKm: 3456, movementType: 'FLIGHT' },
  badges: [{ type: 'FIRST_COUNTRY', name: 'Portugal' }],
  action: { type: 'TIMELINE', start: '2023-12-14', end: '2023-12-17', focusTime: '2023-12-14T15:20:00Z' }
}

describe('memoryText', () => {
  afterEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('moves leap days to February 28 in other years', () => {
    expect(plusYears('2024-02-29', 1)).toBe('2025-02-28')
    expect(plusYears('2024-02-29', 4)).toBe('2028-02-29')
    expect(plusYears('2023-12-14', 3)).toBe('2026-12-14')
  })

  it('says "on this day" on any anniversary of the memory and "this week" otherwise', () => {
    expect(isOnThisDay(journey, '2026-12-16')).toBe(true)
    expect(isOnThisDay(journey, '2026-12-18')).toBe(false)
    expect(isOnThisDay({ ...journey, localStart: '2024-02-29', localEnd: '2024-02-29', yearsAgo: 1 }, '2025-02-28')).toBe(true)
    expect(whenText(journey, { current: true, today: '2026-12-16' })).toBe('On this day, 3 years ago')
    expect(whenText(journey, { current: true, today: '2026-12-19' })).toBe('This week, 3 years ago')
  })

  it('never says "today" in an earlier edition, and gives a place to rediscover no date', () => {
    expect(whenText(journey, { current: false, today: '2026-12-16' })).toBe('3 years earlier')
    expect(whenText({ ...journey, yearsAgo: 1 }, { current: false })).toBe('1 year earlier')
    expect(whenText({ type: 'ANNIVERSARY', yearsAgo: 4, localStart: '2022-12-01' }, { current: true, today: '2026-12-16' }))
      .toBe('4 years ago')
    expect(whenText({ type: 'REDISCOVER', yearsAgo: 1 }, { current: true })).toBe('')
  })

  it('names each kind and gives it an icon and a colour family', () => {
    expect(kindLabel(journey)).toBe('Journey')
    expect(kindLabel({ subject: 'PLACE' })).toBe('Rediscover')
    expect(kindLabel({ subject: 'FIRST_COUNTRY' })).toBe('First recorded visit')
    expect(kindOf(journey)).toEqual({ icon: 'pi pi-send', tone: 'journey' })
    expect(kindOf({ subject: 'NOTE' }).tone).toBe('personal')
  })

  it('tells a journey only what its facts say: nights away and travel recorded, not one flight', () => {
    expect(storyLines(journey, { locale: 'en' })).toEqual([
      'You spent 4 nights away.',
      '7,000 km of travel recorded, mostly by plane.',
      '3,456 km from home.'
    ])
    expect(storyLines({ ...journey, facts: { nights: 1, nightsAtLeast: true } }, { locale: 'en' }))
      .toEqual(['You spent at least 1 night away.'])
    expect(storyLines({ ...journey, facts: { nights: 0, distanceKm: 120, movementType: 'UNKNOWN' } }, { locale: 'en' }))
      .toEqual(['A day out, back home the same day.', '120 km of travel recorded.'])
    expect(storyLines({ ...journey, facts: { distanceKm: 5 } }, { locale: 'en', unit: 'MILES' }))
      .toEqual(['3 mi of travel recorded.'])
  })

  it('tells city visits, first visits, trips and places to rediscover', () => {
    expect(storyLines({ subject: 'CITY_VISIT', facts: { durationMinutes: 130, distanceFromHomeKm: 25 } }, { locale: 'en' }))
      .toEqual(['You spent 2 hours here.', '25 km from home.'])
    expect(storyLines({ subject: 'CITY_VISIT', facts: { durationMinutes: 45 } }, { locale: 'en' }))
      .toEqual(['You spent 45 minutes here.'])
    expect(storyLines({ subject: 'FIRST_COUNTRY', facts: {} }, { locale: 'en' }))
      .toEqual(['Your first recorded day in this country.'])
    expect(storyLines({ subject: 'NAMED_TRIP', localStart: '2022-12-16', facts: { nights: 6 } }, { locale: 'en' }))
      .toEqual(['It started on Dec 16, 2022.', 'You spent 6 nights away.'])
    expect(storyLines({ subject: 'PLACE', facts: { visitDays: 8, firstVisit: '2025-03-02', lastVisit: '2025-06-20' } }, { locale: 'en' }))
      .toEqual(['You came here on 8 days between March 2025 and June 2025.', 'No visit recorded since then.'])
  })

  it('tells a week: its places, the longest visit, the way travelled and how far it went', () => {
    const week = {
      type: 'PAST_WEEK', subject: 'WEEK', yearsAgo: 1, localStart: '2025-12-14', localEnd: '2025-12-20',
      facts: { placeCount: 9, distanceKm: 42, movementType: 'CAR', distanceFromHomeKm: 4, longestVisit: { name: 'City Theatre', durationMinutes: 104, date: '2025-12-14' } }
    }
    expect(headlineOf(week)).toBe('Your week a year ago')
    expect(headlineOf({ ...week, yearsAgo: 3 }, { current: false })).toBe('Your week 3 years earlier')
    expect(headlineOf(journey)).toBe('Lisbon')
    expect(whenText(week, { current: true, today: '2026-12-15' })).toBe('')
    expect(kindOf(week).icon).toBe('pi pi-calendar')
    expect(storyLines(week, { locale: 'en' })).toEqual([
      'You visited 9 places.',
      'Away from your usual places, you were longest at City Theatre: 2 hours on Sunday.',
      '42 km of travel recorded, mostly by car.',
      'Up to 4 km from home.'
    ])
    expect(storyLines({ ...week, facts: { placeCount: 1, longestVisit: { name: 'Cafe', durationMinutes: 45, date: '2025-12-20' } } }, { locale: 'en' }))
      .toEqual(['You visited 1 place.', 'Away from your usual places, you were longest at Cafe: 45 minutes on Saturday.'])
    expect(storyLines({ ...week, facts: { placeCount: 0 } }, { locale: 'en' })).toEqual(['No places recorded other than home.'])
  })

  it('tells a visit to a place without a city like one to a city', () => {
    const visit = { subject: 'PLACE_VISIT', facts: { durationMinutes: 266, distanceFromHomeKm: 13 } }
    expect(storyLines(visit, { locale: 'en' })).toEqual(['You spent 4 hours here.', '13 km from home.'])
    expect(kindLabel(visit)).toBe('Visit')
  })

  it('uses the Ukrainian plural forms', async () => {
    await loadLocale('uk')
    i18n.global.locale.value = 'uk'
    const nights = (count) => storyLines({ subject: 'JOURNEY', facts: { nights: count } }, { locale: 'uk' })[0]

    expect(nights(1)).toBe('Ви провели поза домом 1 ніч.')
    expect(nights(2)).toBe('Ви провели поза домом 2 ночі.')
    expect(nights(5)).toBe('Ви провели поза домом 5 ночей.')
    expect(nights(11)).toBe('Ви провели поза домом 11 ночей.')
    expect(nights(21)).toBe('Ви провели поза домом 21 ніч.')
    expect(nights(22)).toBe('Ви провели поза домом 22 ночі.')
  })

  it('words first-visit badges and the years of an edition', () => {
    expect(badgeLines(journey)).toEqual([{ type: 'FIRST_COUNTRY', name: 'Portugal', text: 'First recorded visit to Portugal' }])
    expect(yearsSpan([journey, { type: 'ANNIVERSARY', localStart: '2019-12-15' }, { type: 'REDISCOVER', localStart: '2025-06-20' }], '2026-12-13'))
      .toBe('2019 – 2023')
    expect(yearsSpan([journey], '2026-12-13')).toBe('2023')
    expect(yearsSpan([{ type: 'REDISCOVER', localStart: '2025-06-20' }], '2026-12-13')).toBe('')
  })

  it('opens the Timeline on the memory dates, a named trip or a place', () => {
    expect(primaryAction(journey)).toEqual({
      label: 'Open those days',
      to: { path: '/app/timeline', query: { start: '2023-12-14', end: '2023-12-17', focusTime: '2023-12-14T15:20:00Z' } }
    })
    expect(primaryAction({ subject: 'NOTE', action: { type: 'TIMELINE', start: '2023-12-14', end: '2023-12-14' } }))
      .toEqual({ label: 'Open that day', to: { path: '/app/timeline', query: { start: '2023-12-14', end: '2023-12-14' } } })
    expect(primaryAction({ action: { type: 'TRIP', tripId: 7 } }).to).toBe('/app/trips/7')
    expect(primaryAction({ action: { type: 'PLACE', placeType: 'geocoding', placeId: 9 } }).to)
      .toBe('/app/place-details/geocoding/9')
  })

  it('names what each Hide choice hides', () => {
    expect(hideLabel({ kind: 'EVENT' })).toBe('Hide this memory')
    expect(hideLabel({ kind: 'CITY', label: 'Lisbon' })).toBe('Don’t show memories from Lisbon')
    expect(hideLabel({ kind: 'DATES' })).toBe('Hide memories from these dates…')
  })

  it('formats dates as calendar dates and moves between editions by weeks', () => {
    expect(formatDateRange('2023-12-14', '2023-12-14', 'en')).toBe('Dec 14, 2023')
    expect(formatDateRange('2023-12-14', '2023-12-17', 'en')).toContain('14')
    expect(shiftEdition('2026-12-13', -1)).toBe('2026-12-06')
    expect(shiftEdition('2026-12-27', 1)).toBe('2027-01-03')
    expect(editionOf('2026-12-17')).toBe('2026-12-13')
    expect(editionOf('2026-12-13')).toBe('2026-12-13')
    expect(editionOf('2027-01-02')).toBe('2026-12-27')
  })
})
