import { defineStore } from 'pinia'

export function filterTimelineItems(items, filters = {}) {
  const query = (filters.query || '').trim().toLocaleLowerCase()
  return (items || []).filter(item => {
    if (item.type === 'stay' && filters.showStays === false) return false
    if (item.type === 'trip' && filters.showTrips === false) return false
    if (item.type === 'dataGap' && filters.showDataGaps === false) return false
    return !query || [item.locationName, item.startLocationName, item.endLocationName,
      item.origin?.locationName, item.destination?.locationName, item.movementType]
      .some(value => typeof value === 'string' && value.toLocaleLowerCase().includes(query))
  })
}

export const useTimelineFiltersStore = defineStore('timelineFilters', {
  state: () => ({ showStays: true, showTrips: true, showDataGaps: true, query: '' }),
  getters: {
    activeCount: state => [!state.showStays, !state.showTrips, !state.showDataGaps, !!state.query.trim()].filter(Boolean).length,
    isActive() { return this.activeCount > 0 }
  },
  actions: {
    clear() { this.$reset() }
  }
})
