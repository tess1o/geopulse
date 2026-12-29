const emptyQuery = () => ({ version: 1 })

export const encodeSearchQuery = query => JSON.stringify(query)

const string = value => typeof value === 'string'
const number = value => typeof value === 'number' && Number.isFinite(value)
const integer = Number.isSafeInteger
const boolean = value => typeof value === 'boolean'
const date = value => string(value) && /^\d{4}-\d{2}-\d{2}$/.test(value) &&
  !Number.isNaN(Date.parse(value)) && new Date(value).toISOString().slice(0, 10) === value
const listOf = check => value => Array.isArray(value) && value.every(check)
const record = fields => value => value !== null && typeof value === 'object' && !Array.isArray(value) &&
  Object.entries(value).every(([key, field]) => Object.hasOwn(fields, key) && fields[key](field))

const isQuery = record({
  version: value => value === 1,
  fromDate: date,
  toDate: date,
  text: string,
  places: listOf(record({ type: string, id: integer, name: string, country: string })),
  stay: record({ minDurationSeconds: integer }),
  trip: record({ types: listOf(string), minDistanceMeters: integer, minDurationSeconds: integer }),
  labelIds: listOf(integer),
  hasNote: boolean,
  weather: record({ conditions: listOf(string), minTempC: number, maxTempC: number }),
  photos: value => value === null || record({ hasPhotos: boolean, text: string })(value)
})

export function decodeSearchQuery(q) {
  if (q === undefined) return { query: emptyQuery(), invalid: false }
  try {
    const query = string(q) ? JSON.parse(q) : null
    if (isQuery(query)) {
      if (query.photos === null || (query.photos && !Object.keys(query.photos).length)) delete query.photos
      return { query: { ...emptyQuery(), ...query }, invalid: false }
    }
  } catch {
    // Malformed shared link.
  }
  return { query: emptyQuery(), invalid: true }
}

// The filters of the search page, in the order it shows them, with the query fields each one owns.
export const searchFilters = {
  text: ['text'],
  dates: ['fromDate', 'toDate'],
  place: ['places', 'stay'],
  trip: ['trip'],
  weather: ['weather'],
  photos: ['photos'],
  label: ['labelIds'],
  note: ['hasNote']
}

export function queryToChips(query) {
  return Object.entries(searchFilters).flatMap(([kind, keys]) => {
    const fields = Object.fromEntries(keys.filter(key => query[key] !== undefined).map(key => [key, query[key]]))
    return Object.keys(fields).length ? [{ kind, fields }] : []
  })
}

export function chipsToQuery(chips) {
  const query = emptyQuery()
  for (const { fields } of chips) Object.assign(query, fields)
  return query
}

export function searchPlaceFromLocation({ type, category, id, name, country }) {
  switch (type) {
    case 'place':
      return { type: category === 'favorite' ? 'FAVORITE' : 'GEOCODING', id, name }
    case 'city':
      return { type: 'CITY', name, ...(country ? { country } : {}) }
    case 'country':
      return { type: 'COUNTRY', name }
    default:
      return null
  }
}

export const searchPlaceKey = place => JSON.stringify([place.type, place.id ?? place.name, place.country])

const addToList = (list, added) => {
  const known = new Set(list.map(value => JSON.stringify(value)))
  return [...list, ...added.filter(value => !known.has(JSON.stringify(value)))]
}

/** The fields of a filter with more added to it: lists grow, anything else is replaced. */
export function widenFilter(current, added) {
  const result = { ...current }
  for (const [key, value] of Object.entries(added)) {
    const existing = result[key]
    if (Array.isArray(value) && Array.isArray(existing)) result[key] = addToList(existing, value)
    else if (value && existing && typeof value === 'object' && !Array.isArray(value)) result[key] = widenFilter(existing, value)
    else result[key] = value
  }
  return result
}

export const timelineSearchLocation = fields => ({
  path: '/app/search',
  query: { q: encodeSearchQuery({ ...emptyQuery(), ...fields }) }
})
