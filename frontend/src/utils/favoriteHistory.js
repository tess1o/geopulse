/**
 * Favorite histories: the versions of one place over time.
 *
 * Every favorite is a version of a history (`historyId`). A version applies from `validFrom` (inclusive) until
 * `validUntil` (exclusive); a missing bound is unbounded. Periods of one history never overlap; there may be gaps.
 * A version that ends where the next one starts was replaced by it; one followed by a gap or by nothing ended.
 */

export const STATUS = Object.freeze({ ACTIVE: 'ACTIVE', PAST: 'PAST', SCHEDULED: 'SCHEDULED' })

/** Status filters of the favorites list, Active now first. */
export const STATUS_FILTERS = Object.freeze(['active', 'scheduled', 'past', 'all'])

/** Removal of one period must offer the history choices whenever another period belongs to the same place. */
export const hasOtherHistoryPeriods = (favorite, versions) => Boolean(favorite?.historyId
  && versions.some(other => other.id !== favorite.id && other.historyId === favorite.historyId))

const time = (instant) => (instant != null ? new Date(instant).getTime() : null)

/** Compare imported instants without losing fractional seconds beyond JavaScript's millisecond precision. */
export const compareInstants = (a, b) => {
  const nanos = value => BigInt(time(value)) * 1000000n
    + BigInt((typeof value === 'string' ? value.match(/\.(\d+)/)?.[1] || '' : '').padEnd(9, '0').slice(3, 9) || '0')
  const left = nanos(a), right = nanos(b)
  return left < right ? -1 : left > right ? 1 : 0
}

/** Whether the version applies at the instant (an ISO string, Date or epoch milliseconds). */
export const appliesAt = (version, instant) => {
  const at = time(instant)
  const from = time(version?.validFrom)
  const until = time(version?.validUntil)
  return (from === null || at >= from) && (until === null || at < until)
}

/** The version's status at the instant, as the server computes it for now. */
export const statusAt = (version, instant = Date.now()) => {
  const at = time(instant)
  if (version?.validUntil && at >= time(version.validUntil)) return STATUS.PAST
  if (version?.validFrom && at < time(version.validFrom)) return STATUS.SCHEDULED
  return STATUS.ACTIVE
}

/** Oldest period first; an unbounded start first of all. */
export const compareVersions = (a, b) => {
  const fromA = time(a.validFrom)
  const fromB = time(b.validFrom)
  if (fromA === null && fromB !== null) return -1
  if (fromB === null && fromA !== null) return 1
  if (fromA !== null && fromB !== null) {
    const order = compareInstants(a.validFrom, b.validFrom)
    if (order) return order
  }
  return a.id - b.id
}

/**
 * The version that stands for a history in lists: the one that applies now, else the next scheduled one, else the
 * most recent past one.
 */
export const representativeOf = (versions, now = Date.now()) => {
  const ordered = [...versions].sort(compareVersions)
  return ordered.find(version => statusAt(version, now) === STATUS.ACTIVE)
    || ordered.find(version => statusAt(version, now) === STATUS.SCHEDULED)
    || ordered[ordered.length - 1]
    || null
}

/**
 * Favorites grouped into histories, each with its versions oldest first and the version that stands for it.
 * Versions without a history (not saved yet) are histories of their own.
 */
export const groupHistories = (versions, now = Date.now()) => {
  const groups = new Map()
  for (const version of versions || []) {
    const key = version.historyId || `version-${version.id ?? version.tempId}`
    if (!groups.has(key)) groups.set(key, [])
    groups.get(key).push(version)
  }
  return [...groups.entries()].map(([historyId, members]) => {
    const ordered = [...members].sort(compareVersions)
    return {
      historyId,
      revision: ordered[0]?.historyRevision ?? null,
      versions: ordered,
      representative: representativeOf(ordered, now),
      statuses: new Set(ordered.map(version => statusAt(version, now)))
    }
  })
}

/** Whether a history belongs under a status filter of the favorites list. */
export const matchesStatusFilter = (group, filter) => {
  switch (filter) {
    case 'active': return group.statuses.has(STATUS.ACTIVE)
    case 'scheduled': return group.statuses.has(STATUS.SCHEDULED)
    case 'past': return group.statuses.has(STATUS.PAST)
    default: return true
  }
}

/** Whether a history has a version whose name contains the text, so a place is found by any of its names. */
export const matchesName = (group, text) => {
  const needle = (text || '').trim().toLowerCase()
  return !needle || group.versions.some(version => (version.name || '').toLowerCase().includes(needle))
}

/** The version that takes over where this one ends, if any. */
export const successorOf = (version, versions) =>
  version?.validUntil
    ? versions.find(other => other.id !== version.id && other.validFrom && compareInstants(other.validFrom, version.validUntil) === 0) || null
    : null

/** The version this one takes over from, if any. */
export const predecessorOf = (version, versions) =>
  version?.validFrom
    ? versions.find(other => other.id !== version.id && other.validUntil && compareInstants(other.validUntil, version.validFrom) === 0) || null
    : null

/**
 * How a version's period ends, for its label: replaced by another version, or ended with nothing after it, already
 * or later on.
 *
 * @returns {{kind: 'replaced'|'willBeReplaced'|'ended'|'ends', at: string, successor: object|null}|null}
 */
export const endingOf = (version, versions, now = Date.now()) => {
  if (!version?.validUntil) return null
  const successor = successorOf(version, versions)
  const past = time(version.validUntil) <= time(now)
  if (successor) return { kind: past ? 'replaced' : 'willBeReplaced', at: version.validUntil, successor }
  return { kind: past ? 'ended' : 'ends', at: version.validUntil, successor: null }
}

/** Periods between versions of a history when none applies, oldest first. */
export const gapsOf = (versions) => {
  const ordered = [...versions].sort(compareVersions)
  const gaps = []
  for (let i = 0; i + 1 < ordered.length; i++) {
    const end = ordered[i].validUntil
    const next = ordered[i + 1].validFrom
    if (end && next && compareInstants(end, next) < 0) gaps.push({ from: end, until: next })
  }
  return gaps
}

/** Whether the version applies some time in the period { start, end } (ISO instants, end inclusive). */
export const overlapsPeriod = (version, period) =>
  (!version?.validUntil || time(version.validUntil) > time(period.start))
  && (!version?.validFrom || time(version.validFrom) <= time(period.end))

/**
 * The favorites a map of a period shows: those that apply some time in it, and any a shown visit is named after, which
 * a correction may have chosen outside its period. Without a period, those that apply now.
 *
 * @param referencedIds ids of the favorites the shown visits are named after
 */
export const favoritesForPeriod = (favorites, period, referencedIds = new Set(), now = Date.now()) =>
  (favorites || []).filter(favorite => referencedIds.has(favorite.id)
    || (period ? overlapsPeriod(favorite, period) : statusAt(favorite, now) === STATUS.ACTIVE))

/**
 * Items that name a favorite, the ones valid at the instant first (keeping their order otherwise), for pickers that
 * suggest a place for a visit at that time.
 */
export const rankByValidity = (items, instant) => {
  if (!instant) return [...items]
  const valid = []
  const others = []
  for (const item of items) {
    (appliesAt(item, instant) ? valid : others).push(item)
  }
  return [...valid, ...others]
}

/**
 * The words for a version's period: "Always", "From …", "Until …" or "… – …".
 *
 * @param translate      i18n translate function
 * @param format formats one bound, an ISO instant
 */
export const periodLabel = (version, translate, format) => {
  const from = version?.validFrom
  const until = version?.validUntil
  if (!from && !until) return translate('favoriteHistory.period.always')
  if (from && !until) return translate('favoriteHistory.period.from', { date: format(from) })
  if (!from && until) return translate('favoriteHistory.period.until', { date: format(until) })
  return translate('favoriteHistory.period.between', { from: format(from), until: format(until) })
}

/** A short status tag for a version, worded for its time: "Replaced by X on …", "Ends on …", "From …". */
export const statusLabel = (version, versions, translate, format, now = Date.now()) => {
  const ending = endingOf(version, versions, now)
  const status = statusAt(version, now)
  if (status === STATUS.SCHEDULED) return translate('favoriteHistory.status.startsOn', { date: format(version.validFrom) })
  if (!ending) return version.validFrom ? translate('favoriteHistory.status.since', { date: format(version.validFrom) }) : null
  switch (ending.kind) {
    case 'replaced': return translate('favoriteHistory.status.replacedBy', { name: ending.successor.name, date: format(ending.at) })
    case 'willBeReplaced': return translate('favoriteHistory.status.willBeReplacedBy', { name: ending.successor.name, date: format(ending.at) })
    case 'ended': return translate('favoriteHistory.status.endedOn', { date: format(ending.at) })
    default: return translate('favoriteHistory.status.endsOn', { date: format(ending.at) })
  }
}

/** The PrimeVue Tag severity for a status. */
export const statusSeverity = (status) => {
  if (status === STATUS.ACTIVE) return 'success'
  if (status === STATUS.SCHEDULED) return 'info'
  return 'secondary'
}

/**
 * The words for an error the history endpoints return, from its code and reason, falling back to the server's text.
 * The server says which versions and dates are involved in the parameters.
 */
export const historyErrorMessage = (error, translate, format) => {
  const code = error?.code
  const parameters = error?.parameters || {}
  const reason = parameters.reason
  const values = {
    name: parameters.name || '',
    otherName: parameters.otherName || '',
    from: parameters.validFrom ? format(parameters.validFrom) : '',
    until: parameters.validUntil ? format(parameters.validUntil) : ''
  }
  if (code === 'FAVORITE_HISTORY_CHANGED') return translate('favoriteHistory.errors.historyChanged')
  if ((code === 'FAVORITE_PERIOD_INVALID' || code === 'FAVORITE_PERIOD_CONFLICT') && reason) {
    const key = `favoriteHistory.errors.reasons.${reason}`
    const text = translate(key, values)
    if (text !== key) return text
  }
  return (error?.detail || translate('favoriteHistory.errors.generic'))
}
