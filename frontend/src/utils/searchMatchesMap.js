const MAP_KINDS = ['STAY', 'TRIP', 'NOTE']

export const matchKey = ({ type, id }) => `${type}:${id}`

const toEvent = item => {
  const event = {
    id: item.id,
    type: item.kind.toLowerCase(),
    timestamp: item.startUtc,
    latitude: item.latitude,
    longitude: item.longitude
  }
  return item.kind === 'STAY'
    ? { ...event, locationName: item.title, stayDuration: item.metrics?.durationSeconds }
    : { ...event, movementType: item.title, tripDuration: item.metrics?.durationSeconds, totalDistanceMeters: item.metrics?.distanceMeters }
}

const toNote = item => ({
  id: item.id,
  title: item.title,
  eventTime: item.startUtc,
  contentMarkdown: item.snippet,
  latitude: item.latitude,
  longitude: item.longitude
})

/** The evidence of a day with a place on the map: what matched, or all of it when the match has no place of its own. */
export function locatedEvidence(day) {
  const located = day.evidence.filter(item => MAP_KINDS.includes(item.kind) && item.latitude != null && item.longitude != null)
  const matched = located.filter(item => item.matched.length)
  return matched.length ? matched : located
}

/**
 * What the search map shows before a day is chosen: the located evidence that matched, from every listed day. A day
 * that matched on something without a place of its own (weather, a label, photos) shows all its located evidence.
 * `byKey` leads from a marker (matchKey) back to its day and evidence.
 */
export function buildSearchMatchesMap(days) {
  const byKey = new Map()
  // Days come newest first, so an event over midnight ends up on the day it started, with its real start time.
  for (const day of days) {
    for (const item of locatedEvidence(day)) {
      byKey.set(matchKey({ type: item.kind.toLowerCase(), id: item.id }), { day, item })
    }
  }
  const items = [...byKey.values()].map(match => match.item)
  return {
    timeline: items.filter(item => item.kind !== 'NOTE').map(toEvent),
    notes: items.filter(item => item.kind === 'NOTE').map(toNote),
    path: null,
    dayRange: null,
    byKey
  }
}
