import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it } from 'vitest'
import { useAuthStore } from '@/stores/auth'
import { keywordFilters } from './searchKeywordFilters'
import { filterLabel, filterParts } from './searchFilterLabels'

describe('filterLabel', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it.each([
    ['text', { text: 'Ternopil' }, 'Mentions: “Ternopil”'],
    ['place', { places: [{ type: 'CITY', name: 'Ternopil', country: 'Ukraine' }] }, 'Visited: Ternopil, Ukraine'],
    ['place', { places: [{ type: 'FAVORITE', id: 3, name: 'Home' }], stay: { minDurationSeconds: 600 } }, 'Visited: Home, at least 10 minutes'],
    ['trip', { trip: { types: ['WALK'], minDistanceMeters: 1000 } }, 'Trip: Walk, at least 1 km'],
    ['label', { labelIds: [7] }, 'Label: Holiday'],
    ['weather', { weather: { conditions: ['SUNNY', 'RAIN'] } }, 'Weather: Sunny, Rain'],
    ['note', { hasNote: true }, 'Has a note'],
    ['note', { hasNote: false }, 'Has no notes'],
    ['photos', { photos: { hasPhotos: true } }, 'With photos'],
    ['photos', { photos: { hasPhotos: false } }, 'Without photos'],
    ['photos', { photos: { hasPhotos: true, text: 'beach' } }, 'Photos: “beach”'],
    ['dates', { fromDate: '2026-03-07', toDate: '2026-03-09' }, 'Dates: 03/07/2026 – 03/09/2026'],
    ['dates', { fromDate: '2026-03-07', toDate: '2026-03-07' }, 'Dates: 03/07/2026'],
    ['place', undefined, 'Visited']
  ])('labels %s %j as %s', (kind, fields, label) => {
    expect(filterLabel(kind, fields, { labelName: () => 'Holiday' })).toBe(label)
  })

  it('splits a label into its name and value, except for phrases', () => {
    expect(filterParts('text', { text: 'Ternopil' })).toEqual({ filter: 'Mentions', value: '“Ternopil”' })
    expect(filterParts('note', { hasNote: true })).toBeNull()
    expect(filterParts('photos', { photos: { hasPhotos: true } })).toBeNull()
  })

  it('shows distances and temperatures in the user\'s units', () => {
    useAuthStore().user = { distanceUnit: 'MILES', temperatureUnit: 'FAHRENHEIT' }
    expect(filterLabel('trip', { trip: { minDistanceMeters: 16093 } })).toBe('Trip: at least 10.00 mi')
    expect(filterLabel('weather', { weather: { minTempC: 10, maxTempC: 30 } })).toBe('Weather: at least 50°F, at most 86°F')
  })

  it('gives keyword suggestions the label of the chip they add', () => {
    for (const filter of [...keywordFilters('walk'), ...keywordFilters('rain'), ...keywordFilters('note')]) {
      expect(filter.label).toBe(filterLabel(filter.kind, filter.fields))
    }
  })
})
