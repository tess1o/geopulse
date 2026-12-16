import { t } from '@/locales'
import { periodPreview } from '@/utils/favoritePeriodEdit'
import { compareInstants, predecessorOf } from '@/utils/favoriteHistory'
import {areaGeometryKey, areaPayload} from '@/maps/favoritesManagement/shared/favoritesManagementGeometry'
import {defineStore} from 'pinia'
import apiService from '../utils/apiService'
import {normalizeApiError} from '@/utils/apiErrorDetail'

/** The period of a new favorite, without empty bounds. */
const periodPayload = ({ validFrom, validUntil } = {}) => ({
    ...(validFrom ? { validFrom } : {}),
    ...(validUntil ? { validUntil } : {})
})

const updatePayload = ({ name, city, country, type, structural, position, ...area }) => ({
    name, city, country,
    ...(structural && type === 'AREA' ? areaPayload(area) : {}),
    ...(structural && position ? position : {})
})

export const useFavoritesStore = defineStore('favorites', {
    state: () => ({
        favoritePlaces: {
            areas: [],
            points: []
        },
        pendingFavorites: {
            points: [],  // Array of { name, lat, lon, tempId }
            areas: []    // Array of { name, northEastLat, northEastLon, southWestLat, southWestLon, tempId }
        },
        pendingUpdates: {},
        pendingDeletes: {},
        // Ordered changes of favorite histories, applied after the edits: { tempId, type, favoriteId, ...fields }
        pendingOperations: [],
        pendingBaseRevisions: {},
        pendingErrors: {},
        pendingNeedsReview: false,
        loading: false,
        error: null
    }),

    getters: {
        // Direct access getter
        getFavoritePlaces: (state) => state.favoritePlaces,

        // Get individual arrays
        getFavoritePoints: (state) => state.favoritePlaces.points || [],
        getFavoriteAreas: (state) => state.favoritePlaces.areas || [],

        // Computed getters for additional functionality
        hasFavorites: (state) => {
            const points = state.favoritePlaces.points || []
            const areas = state.favoritePlaces.areas || []
            return points.length > 0 || areas.length > 0
        },

        hasPoints: (state) => (state.favoritePlaces.points || []).length > 0,
        hasAreas: (state) => (state.favoritePlaces.areas || []).length > 0,

        pointsCount: (state) => (state.favoritePlaces.points || []).length,
        areasCount: (state) => (state.favoritePlaces.areas || []).length,
        totalFavoritesCount: (state) => {
            const points = state.favoritePlaces.points || []
            const areas = state.favoritePlaces.areas || []
            return points.length + areas.length
        },

        // Get favorite by ID (searches both points and areas)
        getFavoriteById: (state) => (id) => {
            const points = state.favoritePlaces.points || []
            const areas = state.favoritePlaces.areas || []
            return points.find(point => point.id === id) ||
                areas.find(area => area.id === id)
        },

        // Get point by ID
        getPointById: (state) => (id) => {
            const points = state.favoritePlaces.points || []
            return points.find(point => point.id === id)
        },

        // Get area by ID
        getAreaById: (state) => (id) => {
            const areas = state.favoritePlaces.areas || []
            return areas.find(area => area.id === id)
        },

        // Search favorites by name (searches both points and areas)
        searchFavorites: (state) => (searchTerm) => {
            if (!searchTerm) return state.favoritePlaces
            const term = searchTerm.toLowerCase()
            const points = state.favoritePlaces.points || []
            const areas = state.favoritePlaces.areas || []

            return {
                points: points.filter(point => point.name.toLowerCase().includes(term)),
                areas: areas.filter(area => area.name.toLowerCase().includes(term))
            }
        },

        // Get points within a bounding box
        getPointsInBounds: (state) => (northEast, southWest) => {
            const points = state.favoritePlaces.points || []
            return points.filter(point =>
                point.lat >= southWest.lat &&
                point.lat <= northEast.lat &&
                point.lon >= southWest.lon &&
                point.lon <= northEast.lon
            )
        },

        // Pending favorites getters
        getPendingPoints: (state) => state.pendingFavorites.points || [],
        getPendingAreas: (state) => state.pendingFavorites.areas || [],

        previewFavorites: (state) => [
            ...state.favoritePlaces.points.map(p => ({ ...p, type: 'POINT' })),
            ...state.favoritePlaces.areas.map(a => ({ ...a, type: 'AREA' }))
        ].filter(item => !state.pendingDeletes[item.id])
            .map(item => state.pendingUpdates[item.id] ? { ...item, ...updatePayload(state.pendingUpdates[item.id]) } : item),

        hasPendingFavorites() { return this.pendingCount > 0 },
        pendingCount() { return this.getAllPending.length },
        getAllPending: (state) => [
            ...state.pendingFavorites.points.map(p => ({ ...p, type: 'point', operation: 'add' })),
            ...state.pendingFavorites.areas.map(a => ({ ...a, type: 'area', operation: 'add' })),
            ...Object.values(state.pendingUpdates).filter(item => !state.pendingDeletes[item.id])
                .map(item => ({ ...item, tempId: `update-${item.id}`, operation: 'update' })),
            // Listed under the name of the version they change; a split's new name stays in the operation
            ...state.pendingOperations.map(item => ({ ...item, name: item.versionName, operation: 'history' })),
            ...Object.values(state.pendingDeletes)
                .map(item => ({ ...item, tempId: `delete-${item.id}`, operation: 'delete' }))
        ]
    },

    actions: {
        fail(error, fallback) {
            this.error = normalizeApiError(error, fallback)
            return this.error
        },

        // Set favorites data (replaces mutations)
        setFavoritePlaces(places) {
            // Ensure the structure is correct
            this.favoritePlaces = {
                areas: places.areas || [],
                points: places.points || []
            }
        },

        // API Actions
        async fetchFavoritePlaces() {
            this.loading = true
            this.error = null
            try {
                const favorites = await apiService.get('/favorites')
                this.setFavoritePlaces(favorites)
                return favorites
            } catch (error) {
                throw this.fail(error, 'Failed to load favorites')
            } finally {
                this.loading = false
            }
        },

        /**
         * @param period optional { validFrom, validUntil } as ISO instants: when the favorite applies
         */
        async addPointToFavorites(name, lat, lon, period = {}) {
            this.error = null
            try {
                const response = await apiService.post(`/favorites/points`, {
                    name,
                    lat,
                    lon,
                    ...periodPayload(period)
                })

                // Refresh favorites to get the updated list from backend
                await this.acceptMutation(response)

                return response
            } catch (error) {
                throw this.fail(error, 'Failed to add favorite point')
            }
        },

        async addAreaToFavorites(name, northEastLat, northEastLon, southWestLat, southWestLon, geometry = null,
                                 period = {}) {
            this.error = null
            try {
                const response = await apiService.post(`/favorites/areas`, {
                    name,
                    ...areaPayload({geometry, northEastLat, northEastLon, southWestLat, southWestLon}),
                    ...periodPayload(period)
                })

                // Refresh favorites to get the updated list from backend
                await this.acceptMutation(response)

                return response
            } catch (error) {
                throw this.fail(error, 'Failed to add favorite area')
            }
        },

        /**
         * Change one version: name, city, country, an area's bounds or (options.position) a point's position. Its
         * period is never changed here.
         * @param options optional { position: { latitude, longitude }, expectedRevision }
         */
        async editFavorite(id, name, city, country, bounds = null, options = {}) {
            this.error = null
            try {
                const payload = {
                    name,
                    city,
                    country
                }

                // Include bounds if provided (for area favorites)
                if (bounds) {
                    Object.assign(payload, areaPayload(bounds))
                }
                if (options.position) {
                    payload.latitude = options.position.latitude
                    payload.longitude = options.position.longitude
                }
                if (options.expectedRevision != null) {
                    payload.expectedRevision = options.expectedRevision
                }

                const response = await apiService.put(`/favorites/${id}`, payload)

                // Refresh favorites to get the updated list from backend
                await this.acceptMutation(response)

                return response
            } catch (error) {
                throw this.fail(error, 'Failed to update favorite')
            }
        },

        async deleteFavorite(id, expectedRevision = null) {
            this.error = null
            try {
                const query = expectedRevision != null ? `?expectedRevision=${encodeURIComponent(expectedRevision)}` : ''
                const response = await apiService.delete(`/favorites/${id}${query}`, {})

                // Refresh favorites to get the updated list from backend
                await this.acceptMutation(response)

                return response
            } catch (error) {
                throw this.fail(error, 'Failed to delete favorite')
            }
        },

        // History of a place: its versions over time

        async fetchHistory(historyId) {
            try {
                return await apiService.get(`/favorites/histories/${historyId}`)
            } catch (error) {
                throw this.fail(error, t('favoriteHistory.errors.load'))
            }
        },

        /**
         * Runs a change of a favorite's history and reloads the favorites.
         * @returns {Promise<{jobId, rebuildFrom, queued, favoriteId, histories}>}
         */
        async changeHistory(method, url, body, fallback) {
            this.error = null
            try {
                const result = await apiService[method](url, body)
                await this.acceptMutation(result)
                return result || {}
            } catch (error) {
                throw this.fail(error, fallback)
            }
        },

        /** Use the committed server representation, so a failed follow-up read cannot make a saved change look failed. */
        async acceptMutation(result) {
            if (!Array.isArray(result?.histories)) {
                try { await this.fetchFavoritePlaces() } catch { /* The mutation has already committed. */ }
                return
            }
            const ids = new Set(result.histories.map(history => history.id))
            const versions = [...this.favoritePlaces.points, ...this.favoritePlaces.areas]
                .filter(version => !ids.has(version.historyId))
            for (const history of result.histories) {
                versions.push(...history.versions.map(version => ({ ...version,
                    historyId: history.id, historyRevision: history.revision })))
            }
            this.setFavoritePlaces({ points: versions.filter(version => version.type === 'POINT'),
                areas: versions.filter(version => version.type === 'AREA') })
        },

        /** Sets when one version applies; null for an unbounded side. */
        setPeriod(id, validFrom, validUntil, expectedRevision) {
            return this.changeHistory('put', `/favorites/${id}/period`,
                { validFrom: validFrom ?? null, validUntil: validUntil ?? null, expectedRevision },
                'Failed to change when the favorite applies')
        },

        /**
         * Changes a place from a date on: a new version with these details applies from effectiveFrom.
         * @param change { effectiveFrom, name, city, country, latitude, longitude, geometry, expectedRevision }
         */
        splitFavorite(id, change) {
            return this.changeHistory('post', `/favorites/${id}/split`, change, 'Failed to change the favorite')
        },

        resumeFavorite(id, at, expectedRevision) {
            return this.changeHistory('post', `/favorites/${id}/resume`, { at, expectedRevision },
                'Failed to apply the favorite again')
        },

        undoChange(id, expectedRevision) {
            return this.changeHistory('post', `/favorites/${id}/undo-change`, { expectedRevision },
                'Failed to undo the change')
        },

        async startBulkReconciliation(request) {
            this.error = null
            try {
                const response = await apiService.post('/favorites/reconcile/bulk', request)
                return response
            } catch (error) {
                console.error('Error starting bulk favorite reconciliation:', error)
                throw this.fail(error, 'Failed to start favorite reconciliation')
            }
        },

        async getReconciliationJobProgress(jobId) {
            try {
                return await apiService.get(`/favorites/reconcile/jobs/${jobId}`)
            } catch (error) {
                console.error('Error fetching favorite reconciliation job progress:', error)
                throw this.fail(error, 'Failed to fetch reconciliation progress')
            }
        },

        // Pending favorites actions
        addPointToPending(name, lat, lon, period = {}) {
            const tempId = `point-${Date.now()}-${Math.random().toString(36).substr(2, 9)}`
            this.pendingFavorites.points.push({
                name,
                lat,
                lon,
                ...periodPayload(period),
                tempId
            })
        },

        addAreaToPending(name, northEastLat, northEastLon, southWestLat, southWestLon, geometry = null, period = {}) {
            const tempId = `area-${Date.now()}-${Math.random().toString(36).substr(2, 9)}`
            this.pendingFavorites.areas.push({
                name,
                northEastLat,
                northEastLon,
                southWestLat,
                southWestLon,
                geometry,
                ...periodPayload(period),
                tempId
            })
        },

        structuralPending(historyId) {
            return historyId ? this.getAllPending.find(item => item.historyId === historyId && item.structural) : null
        },

        removalPending(id) {
            return Boolean(this.pendingDeletes[id]) || this.pendingOperations.some(item => item.favoriteId === id && item.type === 'UNDO_CHANGE')
        },

        requireStructuralSlot(historyId, exceptId = null) {
            const pending = this.structuralPending(historyId)
            if (pending && pending.tempId !== exceptId) throw new Error(t('favoriteHistory.ux.structuralPending'))
        },

        queueHistoryOperation(operation) {
            const version = this.getFavoriteById(operation.favoriteId)
            if (!version) throw new Error(t('favoriteHistory.ux.invalidTarget'))
            this.requireStructuralSlot(version.historyId)
            if (operation.type === 'UNDO_CHANGE' && this.pendingUpdates[version.id]) throw new Error(t('favoriteHistory.ux.dropUpdate'))
            this.rememberRevisions([operation.favoriteId])
            const tempId = `operation-${Date.now()}-${Math.random().toString(36).slice(2, 9)}`
            this.pendingOperations.push({ ...JSON.parse(JSON.stringify(operation)), historyId: version.historyId,
                periodBase: operation.operations?.map(row => {
                    const original = this.getFavoriteById(row.favoriteId)
                    return { favoriteId: row.favoriteId, validFrom: original?.validFrom ?? null, validUntil: original?.validUntil ?? null }
                }),
                structural: true, tempId })
            this.refreshPendingPreview(tempId)
            return tempId
        },

        queueUpdate(favorite) {
            const original = this.getFavoriteById(favorite.id)
            if (this.removalPending(favorite.id)) throw new Error(t('favoriteHistory.ux.pendingRemoval'))
            const merged = { ...this.pendingUpdates[favorite.id], ...favorite }
            const structural = Boolean(merged.position && (merged.position.latitude !== original?.latitude
                || merged.position.longitude !== original?.longitude))
                || (favorite.type === 'AREA' && areaGeometryKey(merged) !== areaGeometryKey(original))
            if (structural) this.requireStructuralSlot(original?.historyId, `update-${favorite.id}`)
            this.rememberRevisions([favorite.id])
            this.pendingUpdates[favorite.id] = { ...JSON.parse(JSON.stringify(merged)), historyId: original?.historyId, structural }
            this.refreshPendingPreview(`update-${favorite.id}`)
        },

        queueDelete(favorite) {
            const original = this.getFavoriteById(favorite.id) || favorite
            this.requireStructuralSlot(original.historyId)
            if (this.pendingUpdates[favorite.id]) throw new Error(t('favoriteHistory.ux.dropUpdate'))
            this.rememberRevisions([favorite.id])
            this.pendingDeletes[favorite.id] = { ...original, structural: true }
            this.refreshPendingPreview(`delete-${favorite.id}`)
        },

        refreshPendingPreview(tempId) {
            const item = this.getAllPending.find(item => item.tempId === tempId)
            if (!item || item.operation === 'add') return
            const before = this.getFavoriteById(item.favoriteId ?? item.id)
            const versions = [...this.favoritePlaces.points, ...this.favoritePlaces.areas].filter(row => row.historyId === item.historyId)
            let preview = []
            let invalid = !before
            let invalidReason = null
            if (before) {
                if (item.operations) {
                    invalid = item.operations.some(operation => !this.getFavoriteById(operation.favoriteId))
                    const equal = (a, b) => (!a && !b) || Boolean(a && b && compareInstants(a, b) === 0)
                    if (!invalid && item.operations.some(operation => {
                        const original = item.periodBase?.find(row => row.favoriteId === operation.favoriteId)
                        const fresh = this.getFavoriteById(operation.favoriteId)
                        return original && ['validFrom', 'validUntil'].some(bound => equal(operation[bound], original[bound])
                            && !equal(fresh[bound], original[bound]))
                    })) {
                        invalid = true
                        invalidReason = 'favoriteHistory.ux.periodNeedsRecreate'
                    }
                    preview = periodPreview(item.operations, versions)
                } else if (item.type === 'SPLIT') preview = [
                    { before, after: { ...before, validUntil: item.at } },
                    { before: null, after: { ...before, ...item, type: before.type, validFrom: item.at, validUntil: before.validUntil } }
                ]
                else if (item.type === 'RESUME') preview = [{ before: null, after: { ...before, validFrom: item.at,
                    validUntil: versions.filter(row => row.validFrom && Date.parse(row.validFrom) > Date.parse(item.at))
                        .sort((a, b) => Date.parse(a.validFrom) - Date.parse(b.validFrom))[0]?.validFrom ?? null } }]
                else if (item.type === 'UNDO_CHANGE') {
                    const previous = predecessorOf(before, versions)
                    invalid = !previous
                    preview = [{ before, after: null }, ...(previous ? [{ before: previous, after: { ...previous, validUntil: before.validUntil } }] : [])]
                } else if (item.operation === 'delete') preview = [{ before, after: null }]
                else preview = [{ before, after: { ...before, ...updatePayload(item) } }]
            }
            const target = item.operation === 'update' ? this.pendingUpdates[item.id]
                : item.operation === 'delete' ? this.pendingDeletes[item.id]
                    : this.pendingOperations.find(row => row.tempId === tempId)
            Object.assign(target, { preview: JSON.parse(JSON.stringify(preview)), invalid, invalidReason })
        },

        applyPeriodChanges(operations, historyId, revision) {
            return this.changeHistory('post', '/favorites/bulk-apply', { operations, historyRevisions: { [historyId]: revision } },
                'Failed to change dates')
        },

        queueBulkUpdate(favoriteIds, updateCity, city, updateCountry, country) {
            for (const id of favoriteIds) {
                const favorite = this.previewFavorites.find(item => item.id === id)
                if (!favorite) continue
                this.queueUpdate({ ...favorite,
                    ...(updateCity ? { city } : {}), ...(updateCountry ? { country } : {}) })
            }
            return { queued: true, successCount: favoriteIds.length, failedCount: 0 }
        },

        async applyPendingChanges() {
            this.error = null
            if (this.pendingNeedsReview || this.getAllPending.some(item => item.invalid)) throw new Error(t('favoriteHistory.ux.reviewRequired'))
            this.pendingErrors = {}
            const operationItems = this.pendingOperations.flatMap(item => (item.operations || [item]).map(operation => ({ operation, item })))
            const { points, areas } = this.pendingFavorites
            const changes = Object.values(this.pendingUpdates)
                .filter(item => !this.pendingDeletes[item.id])
                .map(item => ({ favoriteId: item.id, changes: updatePayload(item) }))
            try {
                const result = await apiService.post('/favorites/bulk-apply', {
                    points: points.map(({ tempId, ...point }) => point),
                    areas: areas.map(area => ({name: area.name, ...areaPayload(area), ...periodPayload(area)})),
                    updates: changes,
                    operations: operationItems.map(({ operation }) => {
                        const { type, favoriteId, at, validFrom, validUntil, name, city, country, latitude, longitude, geometry } = operation
                        return { type, favoriteId, at, validFrom, validUntil, name, city, country, latitude, longitude, geometry }
                    }),
                    deleteIds: Object.values(this.pendingDeletes).map(item => item.id),
                    historyRevisions: this.pendingHistoryRevisions()
                })
                if (Array.isArray(result?.histories)) await this.acceptMutation(result)
                this.clearPending()
                return result
            } catch (error) {
                const failure = this.fail(error, 'Failed to apply favorite changes')
                const { operationIndex, historyId } = failure.parameters || {}
                const targets = operationIndex != null && operationItems[operationIndex] ? [operationItems[operationIndex].item]
                    : historyId ? this.getAllPending.filter(item => item.historyId === historyId) : []
                this.pendingErrors = Object.fromEntries(targets.map(item => [item.tempId, failure]))
                this.pendingNeedsReview = true
                throw failure
            }
        },

        rememberRevisions(ids) {
            for (const id of ids) {
                const version = this.getFavoriteById(id)
                if (version?.historyId && version.historyRevision != null
                    && this.pendingBaseRevisions[version.historyId] == null) {
                    this.pendingBaseRevisions[version.historyId] = version.historyRevision
                }
            }
        },

        /** The revision when the first change was queued; a later refresh must not silently rebase the draft. */
        pendingHistoryRevisions() {
            const versions = [...this.favoritePlaces.points, ...this.favoritePlaces.areas]
            const byId = new Map(versions.map(version => [version.id, version]))
            const ids = [
                ...Object.keys(this.pendingUpdates).map(Number),
                ...Object.keys(this.pendingDeletes).map(Number),
                ...this.pendingOperations.flatMap(operation => [operation.favoriteId])
            ]
            const revisions = {}
            for (const id of ids) {
                const version = byId.get(id)
                if (version?.historyId && version.historyRevision != null) {
                    revisions[version.historyId] = this.pendingBaseRevisions[version.historyId] ?? version.historyRevision
                }
            }
            return revisions
        },

        async reviewPendingChanges() {
            await this.fetchFavoritePlaces()
            for (const item of this.getAllPending) this.refreshPendingPreview(item.tempId)
            this.pendingBaseRevisions = {}
            this.rememberRevisions([
                ...Object.keys(this.pendingUpdates).map(Number), ...Object.keys(this.pendingDeletes).map(Number),
                ...this.pendingOperations.flatMap(operation => (operation.operations || [operation]).map(row => row.favoriteId))
            ])
            this.pendingNeedsReview = false
            this.pendingErrors = {}
            this.error = null
        },

        removeFromPending(tempId) {
            if (tempId.startsWith('operation-')) {
                this.pendingOperations = this.pendingOperations.filter(operation => operation.tempId !== tempId)
            }
            if (tempId.startsWith('update-')) delete this.pendingUpdates[tempId.slice(7)]
            if (tempId.startsWith('delete-')) delete this.pendingDeletes[tempId.slice(7)]
            this.pendingFavorites.points = this.pendingFavorites.points.filter(p => p.tempId !== tempId)
            this.pendingFavorites.areas = this.pendingFavorites.areas.filter(a => a.tempId !== tempId)
            delete this.pendingErrors[tempId]
            const histories = new Set(this.getAllPending.map(item => item.historyId))
            for (const id of Object.keys(this.pendingBaseRevisions)) {
                if (!histories.has(id)) delete this.pendingBaseRevisions[id]
            }
            if (!this.hasPendingFavorites) {
                this.pendingNeedsReview = false
                this.error = null
            }
        },

        clearPending() {
            this.pendingErrors = {}
            this.pendingNeedsReview = false
            this.pendingUpdates = {}
            this.pendingDeletes = {}
            this.pendingOperations = []
            this.pendingBaseRevisions = {}
            this.pendingFavorites.points = []
            this.pendingFavorites.areas = []
        },

        async bulkUpdateFavorites(favoriteIds, updateCity, city, updateCountry, country) {
            this.error = null
            try {
                const response = await apiService.patch('/favorites/bulk-update', {
                    favoriteIds,
                    updateCity,
                    city,
                    updateCountry,
                    country
                })

                // Refresh favorites to get the updated list from backend
                await this.fetchFavoritePlaces()

                // Return the result with success/failure counts
                return response
            } catch (error) {
                console.error('Error bulk updating favorites:', error)
                throw this.fail(error, 'Failed to update favorites')
            }
        },

        async fetchDistinctValues() {
            try {
                return await apiService.get('/favorites/distinct-values')
            } catch (error) {
                console.error('Error fetching distinct values:', error)
                throw this.fail(error, 'Failed to load favorite values')
            }
        }
    }
})
