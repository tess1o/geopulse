import { defineStore } from 'pinia'
import apiService from '../utils/apiService'
import dayjs from 'dayjs';
import { normalizeApiError } from '@/utils/apiErrorDetail'
import { mergeLocationPaths } from '@/utils/timelineLoadWindows'

export const useLocationStore = defineStore('location', {
    state: () => ({
        locationPath: null,
        error: null
    }),

    getters: {
        // Direct access getter
        getLocationPath: (state) => state.locationPath,

        // Computed getters for additional functionality
        hasLocationPath: (state) => !!state.locationPath,
        hasLocationData: (state) => {
            return state.locationPath &&
                state.locationPath.points &&
                state.locationPath.points.length > 0
        },

        // Get location points
        getLocationPoints: (state) => {
            return state.locationPath?.points || []
        },

        // Get location path metadata
        getPathMetadata: (state) => {
            if (!state.locationPath) return null
            return {
                totalPoints: state.locationPath.points?.length || 0,
                startTime: state.locationPath.startTime,
                endTime: state.locationPath.endTime,
                // Add any other metadata from your API response
            }
        },

        // Get location bounds (useful for map centering)
        getLocationBounds: (state) => {
            const points = state.locationPath?.points || []
            if (points.length === 0) return null

            const lats = points.map(p => p.lat || p.latitude).filter(Boolean)
            const lons = points.map(p => p.lon || p.longitude).filter(Boolean)

            if (lats.length === 0 || lons.length === 0) return null

            return {
                north: Math.max(...lats),
                south: Math.min(...lats),
                east: Math.max(...lons),
                west: Math.min(...lons)
            }
        },

        // Get points within a time range
        getPointsInTimeRange: (state) => (startTime, endTime) => {
            const points = state.locationPath?.points || []
            const start = dayjs(startTime);
            const end = dayjs(endTime);
            return points.filter(point => {
                const pointTime = dayjs(point.timestamp)
                return pointTime.isAfter(start) && pointTime.isBefore(end)
            })
        }
    },

    actions: {
        // Set location path data (replaces mutations)
        setLocationPath(path) {
            this.locationPath = path
        },

        // API Actions
        // `append` joins the range to the loaded path (a long range loaded a few days at a time).
        async fetchLocationPath(startTime, endTime, { append = false } = {}) {
            try {
                const path = await apiService.get('/gps/points/path', {
                    from: startTime,
                    to: endTime
                })

                this.setLocationPath(append ? mergeLocationPaths(this.locationPath, path) : path)
                return path
            } catch (error) {
                this.error = normalizeApiError(error, 'Failed to load location path')
                throw this.error
            }
        },

        // Convenience methods
        async refreshLocationPath(startTime, endTime) {
            // Same as fetchLocationPath but clearer intent
            return this.fetchLocationPath(startTime, endTime)
        },

        // Utility methods for common operations
        async getLastKnownPosition() {
            try {
                const data = await apiService.get('/gps/points/latest');
                if (!data) return null
                return {
                    lat: data.coordinates.lat,
                    lon: data.coordinates.lng,
                    timestamp: data.timestamp,
                    telemetryCurrentPopup: data.telemetryCurrentPopup || []
                }
            } catch (error) {
                this.error = normalizeApiError(error, 'Failed to load last known position')
                throw this.error
            }
        },
    }
})
