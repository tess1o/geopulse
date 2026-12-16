export function computeTimelineSummary(items, getBounds) {
  const summary = { distance: 0, movingTime: 0, stays: 0, places: 0 }
  const places = new Set()
  for (const item of items) {
    const duration = item.tripDuration ?? item.stayDuration
    let fraction = 1
    if (getBounds) {
      const start = Date.parse(item.timestamp || item.startTime)
      const end = item.endTime ? Date.parse(item.endTime) : start + (Number.isFinite(duration) && duration > 0 ? duration * 1000 : 0)
      const bounds = getBounds(item)
      const overlap = Math.max(0, Math.min(end, Number(bounds.end)) - Math.max(start, Number(bounds.start)))
      // Without per-point distances, split a crossing trip's distance in proportion to elapsed time.
      fraction = end > start ? overlap / (end - start) : (start >= Number(bounds.start) && start < Number(bounds.end) ? 1 : 0)
    }
    if (fraction <= 0) continue
    if (item.type === 'trip') {
      if (Number.isFinite(item.distanceMeters) && item.distanceMeters > 0) summary.distance += item.distanceMeters * fraction
      if (Number.isFinite(item.tripDuration) && item.tripDuration > 0) summary.movingTime += item.tripDuration * fraction
    } else if (item.type === 'stay') {
      summary.stays++
      const place = item.favoriteId != null ? `favorite:${item.favoriteId}`
        : item.geocodingId != null ? `geocoding:${item.geocodingId}` : item.locationName?.trim().toLocaleLowerCase()
          || (Number.isFinite(item.latitude) && Number.isFinite(item.longitude) ? `${item.latitude},${item.longitude}` : null)
      if (place) places.add(place)
    }
  }
  summary.movingTime = Math.round(summary.movingTime)
  summary.places = places.size
  return summary
}
