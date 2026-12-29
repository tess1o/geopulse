import { describe, expect, it } from 'vitest'
import { createRouter, createMemoryHistory } from 'vue-router'
import { decodeSearchQuery, encodeSearchQuery, queryToChips, chipsToQuery, widenFilter } from './timelineSearchQuery'

const query = {
  version: 1,
  text: 'Café & 北京 / # one',
  fromDate: '2026-03-07',
  toDate: '2026-03-09',
  places: [{ type: 'CITY', name: 'Paris', country: 'France' }, { type: 'FAVORITE', id: 4 }],
  stay: { minDurationSeconds: 600 },
  trip: { types: ['RUNNING', 'WALK'], minDistanceMeters: 1200, minDurationSeconds: 0 },
  labelIds: [3, 6],
  hasNote: false,
  weather: { conditions: ['SUNNY', 'RAIN'], minTempC: 0, maxTempC: 12 }
}

describe('timeline search links', () => {
  it('round-trips a query through a shared URL', () => {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/app/search', component: {} }] })
    const href = router.resolve({ path: '/app/search', query: { q: encodeSearchQuery(query) } }).href
    expect(decodeSearchQuery(router.resolve(href).query.q)).toEqual({ query, invalid: false })
  })

  it.each(['{', 'null', '[]', '{"version":2}', '{"labelIds":"abc"}', ['{}', '{}']])('recovers from an invalid q (%j)', q => {
    expect(decodeSearchQuery(q)).toEqual({ query: { version: 1 }, invalid: true })
  })

  it('keeps a link to days without photos', () => {
    const withoutPhotos = { version: 1, photos: { hasPhotos: false } }
    expect(decodeSearchQuery(encodeSearchQuery(withoutPhotos))).toEqual({ query: withoutPhotos, invalid: false })
    expect(chipsToQuery(queryToChips(withoutPhotos))).toEqual(withoutPhotos)
  })

  it('starts with all days when q is absent', () => {
    expect(decodeSearchQuery()).toEqual({ query: { version: 1 }, invalid: false })
  })

  it('round-trips filters through removable chips, including false and zero', () => {
    const chips = queryToChips(query)
    expect(chips.map(chip => chip.kind)).toEqual(['text', 'dates', 'place', 'trip', 'weather', 'label', 'note'])
    expect(chipsToQuery(chips)).toEqual(query)
    const { places, stay, ...withoutPlace } = query
    expect(chipsToQuery(chips.filter(chip => chip.kind !== 'place'))).toEqual(withoutPlace)
  })

  it('widens a filter by what is added, without repeating it', () => {
    const paris = { type: 'CITY', name: 'Paris', country: 'France' }
    const home = { type: 'FAVORITE', id: 4, name: 'Home' }
    expect(widenFilter({}, { places: [paris] })).toEqual({ places: [paris] })
    expect(widenFilter({ places: [paris], stay: { minDurationSeconds: 60 } }, { places: [{ ...paris }, home] }))
      .toEqual({ places: [paris, home], stay: { minDurationSeconds: 60 } })
    expect(widenFilter({ labelIds: [3] }, { labelIds: [3, 7] })).toEqual({ labelIds: [3, 7] })
    expect(widenFilter({ trip: { types: ['CAR'], minDistanceMeters: 5 } }, { trip: { types: ['WALK'] } }))
      .toEqual({ trip: { types: ['CAR', 'WALK'], minDistanceMeters: 5 } })
    expect(widenFilter({ hasNote: false }, { hasNote: true })).toEqual({ hasNote: true })
  })

  it('keeps both photo conditions in one chip', () => {
    const photoQuery = { version: 1, photos: { hasPhotos: true, text: 'Fjäll & 雪' } }
    expect(decodeSearchQuery(encodeSearchQuery(photoQuery))).toEqual({ query: photoQuery, invalid: false })
    const chips = queryToChips(photoQuery)
    expect(chips).toEqual([{ kind: 'photos', fields: { photos: { hasPhotos: true, text: 'Fjäll & 雪' } } }])
    expect(chipsToQuery(chips)).toEqual(photoQuery)
    expect(decodeSearchQuery('{"photos":null}')).toEqual({ query: { version: 1 }, invalid: false })
  })
})
