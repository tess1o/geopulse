import { defineStore } from 'pinia'
import apiService from '@/utils/apiService'
import { normalizeApiError } from '@/utils/apiErrorDetail'

export const useCoverageStore = defineStore('coverage', {
  state: () => ({
    summaryByGrid: {},
    summaryLoading: false,
    summaryError: null,
    status: null,
    statusLoading: false,
    statusError: null,
    // A background refresh failed; the status shown is the last one received.
    statusStale: false,
    settingsUpdating: false
  }),

  getters: {
    getSummaryByGrid: (state) => (grid) => state.summaryByGrid[grid] || null,
    isSummaryLoading: (state) => state.summaryLoading,
    getSummaryError: (state) => state.summaryError,
    getStatus: (state) => state.status,
    isStatusLoading: (state) => state.statusLoading,
    getStatusError: (state) => state.statusError,
    isSettingsUpdating: (state) => state.settingsUpdating
  },

  actions: {
    async fetchCoverageStatus(options = {}) {
      const silent = options?.silent === true

      try {
        if (!silent) {
          this.statusLoading = true
          this.statusError = null
        }

        const data = await apiService.get('/coverage/status')
        this.status = data
        this.statusError = null
        this.statusStale = false
        return data
      } catch (error) {
        console.error('Error fetching coverage status:', error)
        if (!silent || !this.status) {
          this.statusError = normalizeApiError(error, 'Failed to fetch coverage status')
        }
        this.statusStale = silent && !!this.status
        return silent ? this.status : null
      } finally {
        if (!silent) {
          this.statusLoading = false
        }
      }
    },

    async updateCoverageSettings(enabled) {
      this.settingsUpdating = true
      this.statusError = null
      try {
        const data = await apiService.put('/coverage/settings', { enabled })
        if (data) {
          this.status = data
          this.statusStale = false
        }
        return data
      } catch (error) {
        console.error('Error updating coverage settings:', error)
        this.statusError = normalizeApiError(error, 'Failed to update coverage settings')
        throw this.statusError
      } finally {
        this.settingsUpdating = false
      }
    },

    async recalculateCoverage() {
      this.settingsUpdating = true
      this.statusError = null
      try {
        const data = await apiService.post('/coverage/recalculations', {})
        if (data) {
          this.status = data
          this.statusStale = false
        }
        return data
      } catch (error) {
        console.error('Error recalculating coverage:', error)
        this.statusError = normalizeApiError(error, 'Failed to recalculate coverage')
        throw this.statusError
      } finally {
        this.settingsUpdating = false
      }
    },

    /** The `[cellX, cellY, count]` cells of a map tile; the map layers own tile state, so nothing is kept here. */
    async fetchCoverageTile(z, x, y, grid) {
      const data = await apiService.get(`/coverage/tiles/${z}/${x}/${y}`, { grid })
      if (!Array.isArray(data?.cells)) {
        throw new Error('Invalid coverage tile response')
      }
      return data.cells
    },

    async fetchCoverageSummary(grid, options = {}) {
      if (this.summaryByGrid[grid]) {
        return this.summaryByGrid[grid]
      }

      const silent = options?.silent === true

      try {
        if (!silent) {
          this.summaryLoading = true
          this.summaryError = null
        }

        const data = await apiService.get('/coverage/summary', { grid })
        if (data) {
          this.summaryByGrid[grid] = data
        }
        return data
      } catch (error) {
        console.error('Error fetching coverage summary:', error)
        if (!silent) {
          this.summaryError = normalizeApiError(error, 'Failed to fetch coverage summary')
        }
        return null
      } finally {
        if (!silent) {
          this.summaryLoading = false
        }
      }
    },

    invalidateSummary(grid) {
      if (grid) {
        delete this.summaryByGrid[grid]
        return
      }
      this.summaryByGrid = {}
    }
  }
})
