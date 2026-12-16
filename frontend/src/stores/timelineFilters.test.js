import { beforeEach, describe, expect, it } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { filterTimelineItems, useTimelineFiltersStore } from './timelineFilters'

const items = [
  { type: 'stay', locationName: 'Kyiv Central' },
  { type: 'trip', startLocationName: 'Home', endLocationName: 'Office', movementType: 'BICYCLE' },
  { type: 'dataGap', startTime: '2026-01-01T00:00:00Z' }
]
describe('timeline filters', () => {
  beforeEach(() => setActivePinia(createPinia()))
  it('filters types without mutating data and preserves UNKNOWN trips', () => {
    expect(filterTimelineItems(items, {})).toEqual(items)
    expect(filterTimelineItems(items, { showStays: false, showDataGaps: false })).toEqual([items[1]])
    const unknown = { type: 'trip', movementType: 'UNKNOWN' }
    expect(filterTimelineItems([unknown], { showDataGaps: false })).toEqual([unknown])
    expect(items).toHaveLength(3)
  })
  it.each([[' KYIV ', 0], ['office', 1], ['home', 1], ['bicycle', 1]])('matches names and movement case insensitively: %s', (query, index) => {
    expect(filterTimelineItems(items, { query })).toEqual([items[index]])
  })
  it('counts active constraints and clears them', () => {
    const filters = useTimelineFiltersStore()
    expect(filters.isActive).toBe(false)
    filters.showTrips = false
    filters.showDataGaps = false
    filters.query = 'home'
    expect(filters.activeCount).toBe(3)
    expect(filters.isActive).toBe(true)
    filters.clear()
    expect(filters.activeCount).toBe(0)
    expect(filters.query).toBe('')
    expect(filters.showTrips).toBe(true)
  })
  it('searches the API trip origin and destination names', () => {
    const trip = { type: 'trip', origin: { locationName: 'Apartment' }, destination: { locationName: 'Station' } }
    expect(filterTimelineItems([trip], { query: 'apartment' })).toEqual([trip])
    expect(filterTimelineItems([trip], { query: 'STATION' })).toEqual([trip])
  })
})
