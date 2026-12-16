/**
 * Loading a long timeline range a few days at a time.
 *
 * The server reports how many items a range holds and the most it wants a client to load at once.
 * A range over that limit is split into windows of whole days sized so each holds about the limit,
 * assuming items spread evenly over the days. The first window loads straight away and the rest on
 * request, so a long range opens like a short one instead of behind a warning.
 */

const DEFAULT_LIMIT = 150

/**
 * Split `dayKeys` (consecutive `YYYY-MM-DD` days) into windows of whole days.
 * Returns null when the range fits the limit, or cannot be split because it is a single day.
 */
export const planTimelineLoadWindows = (dayKeys, counts) => {
  const days = Array.isArray(dayKeys) ? dayKeys : []
  const totalItems = Number(counts?.totalItems) || 0
  const limit = Number(counts?.limit) || DEFAULT_LIMIT

  if (totalItems <= limit || days.length < 2) {
    return null
  }

  const itemsPerDay = totalItems / days.length
  const daysPerWindow = Math.max(1, Math.floor(limit / itemsPerDay))
  const windows = []
  for (let index = 0; index < days.length; index += daysPerWindow) {
    const windowDays = days.slice(index, index + daysPerWindow)
    windows.push({ startDay: windowDays[0], endDay: windowDays[windowDays.length - 1], days: windowDays.length })
  }
  return windows.length > 1 ? windows : null
}

const itemKey = (item) => `${item?.type}:${item?.id ?? item?.timestamp}`

const itemTimeMs = (item) => new Date(item?.timestamp).getTime() || 0

const itemDuration = (item) => item?.stayDuration ?? item?.tripDuration ?? item?.durationSeconds ?? 0

/**
 * Loaded items plus a newly loaded window, in time order. An item both windows returned (an
 * overnight stay or trip crossing the window edge) is kept once, as the newer copy.
 */
export const mergeTimelineItems = (existing, incoming) => {
  const merged = new Map()
  for (const item of [...(existing || []), ...(incoming || [])]) {
    merged.set(itemKey(item), item)
  }
  return [...merged.values()].sort((a, b) => itemTimeMs(a) - itemTimeMs(b) || itemDuration(a) - itemDuration(b))
}

/** The smallest `{ start, end }` window covering both; either may be null. */
export const mergeTimeWindows = (first, second) => {
  if (!first) return second || null
  if (!second) return first
  const start = new Date(first.start) <= new Date(second.start) ? first.start : second.start
  const end = new Date(first.end) >= new Date(second.end) ? first.end : second.end
  return { start, end }
}

/**
 * A GPS path for the loaded windows: the backend's segments and points of each window, joined.
 * Windows do not overlap in time, so a track crossing a window edge simply becomes two segments.
 */
export const mergeLocationPaths = (existing, incoming) => {
  if (!existing) return incoming || null
  if (!incoming) return existing
  const points = [...(existing.points || []), ...(incoming.points || [])]
  const segments = [...(existing.segments || []), ...(incoming.segments || [])]
  return {
    ...existing,
    ...incoming,
    points,
    ...(segments.length > 0 ? { segments } : {}),
    startTime: existing.startTime || incoming.startTime,
    endTime: incoming.endTime || existing.endTime
  }
}
