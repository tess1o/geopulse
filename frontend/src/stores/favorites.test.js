import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useFavoritesStore } from './favorites'
import apiService from '@/utils/apiService'

vi.mock('@/utils/apiService', () => ({ default: { post: vi.fn(), get: vi.fn() } }))

const point = { id: 1, name: 'Home', lat: 50, lon: 30, type: 'POINT' }
const area = { id: 2, name: 'Office', type: 'AREA', northEastLat: 51, northEastLon: 31, southWestLat: 50, southWestLon: 30 }
let store
beforeEach(() => {
    vi.resetAllMocks()
    setActivePinia(createPinia())
    store = useFavoritesStore()
    store.setFavoritePlaces({ points: [point], areas: [area] })
})

describe('queued favorite changes', () => {
    it('previews repeated edits without changing saved favorites or calling the server', () => {
        store.queueUpdate({ ...point, name: 'First' })
        store.queueUpdate({ ...point, name: 'Second' })
        expect(store.previewFavorites[0].name).toBe('Second')
        expect(store.getFavoritePoints[0].name).toBe('Home')
        expect(store.pendingCount).toBe(1)
        expect(apiService.post).not.toHaveBeenCalled()
    })

    it('requires explicitly dropping an update before removal and blocks the reverse', () => {
        store.queueUpdate({ ...area, northEastLat: 52 })
        expect(() => store.queueDelete(area)).toThrow()
        store.removeFromPending('update-2')
        store.queueDelete(area)
        expect(store.getAllPending).toMatchObject([{ operation: 'delete' }])
        expect(() => store.queueUpdate(area)).toThrow('pending removal')
        store.removeFromPending('delete-2')
        expect(store.previewFavorites[1].northEastLat).toBe(51)
    })

    it('merges selected-row metadata edits with pending name and boundary edits', () => {
        store.queueUpdate({ ...area, name: 'New Office', northEastLat: 52 })
        store.queueBulkUpdate([1, 2], true, 'Kyiv', false, null)
        expect(store.previewFavorites[1]).toMatchObject({ name: 'New Office', northEastLat: 52, city: 'Kyiv' })
        expect(store.pendingCount).toBe(2)
        expect(apiService.post).not.toHaveBeenCalled()
    })

    it('discards additions, edits and deletions together', () => {
        store.addPointToPending('New', 50, 30)
        store.queueUpdate({ ...point, name: 'Changed' })
        store.queueDelete(area)
        store.clearPending()
        expect(store.pendingCount).toBe(0)
        expect(store.hasPendingFavorites).toBe(false)
        expect(store.previewFavorites).toEqual([point, area])
    })

    it('submits a mixed batch once and clears it without a fallible refresh', async () => {
        store.addPointToPending('New', 50, 30)
        store.queueUpdate({ ...point, name: 'Changed' })
        store.queueDelete(area)
        apiService.post.mockResolvedValue({ jobId: 'job' })
        expect(await store.applyPendingChanges()).toEqual({ jobId: 'job' })
        expect(apiService.post).toHaveBeenCalledExactlyOnceWith('/favorites/bulk-apply', {
            points: [{ name: 'New', lat: 50, lon: 30 }], areas: [],
            updates: [{ favoriteId: 1, changes: { name: 'Changed', city: undefined, country: undefined } }],
            deleteIds: [2], operations: [], historyRevisions: {}
        })
        expect(store.pendingCount).toBe(0)
        expect(apiService.get).not.toHaveBeenCalled()
    })

    it('supports deletion-only batches and excludes superseded edits', async () => {
        store.queueUpdate({ ...point, name: 'Changed' })
        store.removeFromPending('update-1')
        store.queueDelete(point)
        apiService.post.mockResolvedValue({ jobId: null })
        await store.applyPendingChanges()
        expect(apiService.post).toHaveBeenCalledWith('/favorites/bulk-apply', {
            points: [], areas: [], updates: [], deleteIds: [1], operations: [], historyRevisions: {}
        })
    })

    it('preserves the whole queue when the request fails', async () => {
        store.addAreaToPending('New', 51, 31, 50, 30)
        store.queueUpdate({ ...point, name: 'Changed' })
        store.queueDelete(area)
        apiService.post.mockRejectedValue(new Error('Invalid change'))
        await expect(store.applyPendingChanges()).rejects.toBeDefined()
        expect(store.pendingCount).toBe(3)
        expect(store.hasPendingFavorites).toBe(true)
    })
})

describe('polygon favorites', () => {
    const geometry = {type:'Polygon',coordinates:[[[30,50],[31,50],[30.5,50.5],[30,51],[30,50]]]}
    it('sends full polygon geometry instead of derived bounds in immediate and bulk additions', async () => {
        apiService.post.mockResolvedValue({jobId:'polygon-job'})
        apiService.get.mockResolvedValue({points:[],areas:[]})
        await store.addAreaToFavorites('Polygon',51,31,50,30,geometry)
        expect(apiService.post).toHaveBeenLastCalledWith('/favorites/areas',{name:'Polygon',geometry})
        store.addAreaToPending('Pending polygon',51,31,50,30,geometry)
        await store.applyPendingChanges()
        expect(apiService.post).toHaveBeenLastCalledWith('/favorites/bulk-apply', {
            points:[],areas:[{name:'Pending polygon',geometry}],updates:[],deleteIds:[],operations:[],historyRevisions:{}
        })
    })
    it('copies queued polygon edits and keeps them on a failed atomic save', async () => {
        const edit={...area,geometry:structuredClone(geometry)}
        store.queueUpdate(edit)
        edit.geometry.coordinates[0][1][0]=99
        expect(store.previewFavorites[1].geometry).toEqual(geometry)
        apiService.post.mockRejectedValue(new Error('Failed'))
        await expect(store.applyPendingChanges()).rejects.toBeTruthy()
        expect(store.pendingCount).toBe(1)
        expect(apiService.post.mock.calls[0][1].updates[0].changes).toEqual({name:'Office',city:undefined,country:undefined,geometry})
    })
})

describe('splitting a favorite from a date', () => {
    it('posts the date and new name, then reloads both versions', async () => {
        apiService.post.mockResolvedValue({ favoriteId: 3, jobId: 'job-1' })
        apiService.get.mockResolvedValue({
            points: [
                { ...point, validUntil: '2026-11-06T00:00:00Z' },
                { ...point, id: 3, name: 'Vanilla', validFrom: '2026-11-06T00:00:00Z' }
            ],
            areas: []
        })

        const result = await store.splitFavorite(1, { effectiveFrom: '2026-11-06T00:00:00Z', name: 'Vanilla', expectedRevision: 0 })

        expect(apiService.post).toHaveBeenCalledWith('/favorites/1/split',
            { effectiveFrom: '2026-11-06T00:00:00Z', name: 'Vanilla', expectedRevision: 0 })
        expect(result.jobId).toBe('job-1')
        expect(store.getFavoritePoints.map(item => [item.name, item.validFrom ?? null, item.validUntil ?? null]))
            .toEqual([['Home', null, '2026-11-06T00:00:00Z'], ['Vanilla', '2026-11-06T00:00:00Z', null]])
    })

    it('returns no job when the rebuild is queued behind a running one', async () => {
        apiService.post.mockResolvedValue({ favoriteId: 3, jobId: null })
        apiService.get.mockResolvedValue({ points: [], areas: [] })
        expect((await store.splitFavorite(1, { effectiveFrom: '2026-11-06T00:00:00Z', name: 'Vanilla', expectedRevision: 0 })).jobId).toBeNull()
    })
})

it('retains the queued base revision across refreshes and preserves ordered operations', async () => {
    store.setFavoritePlaces({ points: [{ ...point, historyId: 'history', historyRevision: 2 }], areas: [] })
    store.queueHistoryOperation({ type: 'SPLIT', favoriteId: 1, at: '2026-01-01T00:00:00Z', name: 'New', versionName: 'Home' })
    expect(() => store.queueHistoryOperation({ type: 'RESUME', favoriteId: 1, at: '2027-01-01T00:00:00Z' })).toThrow()
    store.queueUpdate({ ...point, name: 'Corrected' })
    store.setFavoritePlaces({ points: [{ ...point, historyId: 'history', historyRevision: 3 }], areas: [] })
    apiService.post.mockRejectedValue({ code: 'FAVORITE_HISTORY_CHANGED' })
    await expect(store.applyPendingChanges()).rejects.toBeDefined()
    expect(apiService.post.mock.calls[0][1]).toMatchObject({ historyRevisions: { history: 2 }, operations: [
        { type: 'SPLIT', favoriteId: 1, name: 'New' }
    ] })
    expect(store.pendingCount).toBe(2)
})

it('accepts a committed final-state batch without a follow-up read', async () => {
    store.setFavoritePlaces({ points: [{ ...point, historyId: 'history' }], areas: [] })
    apiService.post.mockResolvedValue({ jobId: null, queued: true, histories: [
        { id: 'history', revision: 1, versions: [{ ...point, validUntil: '2027-01-01T00:00:00Z' }] }
    ] })
    apiService.get.mockRejectedValue(new Error('Offline after commit'))
    const result = await store.applyPeriodChanges([{ type: 'PERIOD', favoriteId: 1, validFrom: null, validUntil: '2027-01-01T00:00:00Z' }], 'history', 0)
    expect(result.queued).toBe(true)
    expect(store.favoritePlaces.points[0].validUntil).toBe('2027-01-01T00:00:00Z')
    expect(apiService.get).not.toHaveBeenCalled()
})

it('rebases a preserved draft only through the explicit review action', async () => {
    store.setFavoritePlaces({ points: [{ ...point, historyId: 'history', historyRevision: 2 }], areas: [] })
    store.queueUpdate({ ...point, name: 'My draft' })
    apiService.get.mockResolvedValue({ points: [{ ...point, name: 'Changed elsewhere', historyId: 'history', historyRevision: 3 }], areas: [] })
    await store.reviewPendingChanges()
    expect(store.pendingHistoryRevisions()).toEqual({ history: 3 })
    expect(store.pendingUpdates[1].name).toBe('My draft')
    expect(store.getFavoriteById(1).name).toBe('Changed elsewhere')
})

describe('logical pending items', () => {
    const start = '2026-01-01T00:00:00Z'
    const change = '2026-06-01T00:00:00Z'
    const end = '2027-01-01T00:00:00Z'
    const setupHistory = () => store.setFavoritePlaces({ points: [
        { ...point, historyId: 'h', historyRevision: 2, validUntil: start },
        { ...point, id: 3, historyId: 'h', historyRevision: 2, validFrom: start, validUntil: change },
        { ...point, id: 4, historyId: 'h', historyRevision: 2, validFrom: change, validUntil: null },
        { ...point, id: 5, historyId: 'other', historyRevision: 1 }
    ], areas: [] })
    const queueDates = () => store.queueHistoryOperation({ type: 'PERIOD', favoriteId: 3, versionName: 'Home', operations: [
        { type: 'PERIOD', favoriteId: 3, validFrom: change, validUntil: end },
        { type: 'PERIOD', favoriteId: 1, validFrom: null, validUntil: change },
        { type: 'PERIOD', favoriteId: 4, validFrom: end, validUntil: null }
    ] })
    it('maps the third wire operation to one logical dates item and keeps unrelated drafts', async () => {
        setupHistory()
        const itemId = queueDates()
        store.queueUpdate({ ...store.getFavoriteById(5), name: 'Other draft' })
        store.addPointToPending('New draft', 50, 30)
        apiService.post.mockRejectedValue({ isApiError: true, code: 'FAVORITE_PERIOD_CONFLICT', parameters: { operationIndex: 2, reason: 'OVERLAP' } })
        await expect(store.applyPendingChanges()).rejects.toMatchObject({ code: 'FAVORITE_PERIOD_CONFLICT' })
        expect(Object.keys(store.pendingErrors)).toEqual([itemId])
        expect(store.pendingCount).toBe(3)
        expect(store.pendingNeedsReview).toBe(true)
        expect(apiService.post.mock.calls[0][1].operations).toHaveLength(3)
        await expect(store.applyPendingChanges()).rejects.toThrow('Reload for review')
        expect(apiService.post).toHaveBeenCalledTimes(1)
    })
    it('correlates a lock-time revision conflict by history and never guesses for unidentified errors', async () => {
        setupHistory()
        const dates = queueDates()
        store.queueUpdate({ ...store.getFavoriteById(1), name: 'Typo' })
        store.queueUpdate({ ...store.getFavoriteById(5), name: 'Other' })
        apiService.post.mockRejectedValue({ isApiError: true, code: 'FAVORITE_HISTORY_CHANGED', parameters: { historyId: 'h' } })
        await expect(store.applyPendingChanges()).rejects.toBeDefined()
        expect(Object.keys(store.pendingErrors).sort()).toEqual([dates, 'update-1'].sort())
        await store.reviewPendingChanges().catch(() => {})
        store.pendingNeedsReview = false
        apiService.post.mockRejectedValue(new Error('Offline'))
        await expect(store.applyPendingChanges()).rejects.toBeDefined()
        expect(store.pendingErrors).toEqual({})
    })
    it('counts point and polygon geometry corrections as structural while allowing details on other rows', () => {
        setupHistory()
        store.queueUpdate({ ...store.getFavoriteById(1), position: { latitude: 51, longitude: 31 } })
        expect(() => queueDates()).toThrow('pending date or location change')
        store.queueUpdate({ ...store.getFavoriteById(3), name: 'Typo' })
        expect(store.pendingCount).toBe(2)
        store.removeFromPending('update-1')
        queueDates()
        expect(() => store.queueDelete(store.getFavoriteById(4))).toThrow()
        store.clearPending()
        store.setFavoritePlaces({ points: [], areas: [{ ...area, historyId: 'h', historyRevision: 1 }] })
        store.queueUpdate({ ...store.getFavoriteById(2), northEastLat: 52 })
        expect(store.structuralPending('h').tempId).toBe('update-2')
        expect(() => store.queueHistoryOperation({ type: 'SPLIT', favoriteId: 2 })).toThrow()
    })
    it('rebuilds captured previews on review and invalidates removed targets without retargeting', async () => {
        setupHistory()
        const id = queueDates()
        expect(store.pendingOperations[0].preview[0].before.name).toBe('Home')
        apiService.get.mockResolvedValue({ points: store.favoritePlaces.points.map(row => ({ ...row, name: 'Fresh', historyRevision: 3 })), areas: [] })
        await store.reviewPendingChanges()
        expect(store.pendingOperations[0].preview[0].before.name).toBe('Fresh')
        expect(store.pendingOperations[0].tempId).toBe(id)
        expect(store.pendingHistoryRevisions()).toEqual({ h: 3 })
        apiService.get.mockResolvedValue({ points: store.favoritePlaces.points.filter(row => row.id !== 3), areas: [] })
        await store.reviewPendingChanges()
        expect(store.pendingOperations[0].invalid).toBe(true)
        expect(store.pendingOperations[0].favoriteId).toBe(3)
        await expect(store.applyPendingChanges()).rejects.toThrow('Reload for review')
    })
})

it('releases the base revision when the last draft for that history is removed', () => {
    store.setFavoritePlaces({ points: [{ ...point, historyId: 'h', historyRevision: 2 }], areas: [] })
    store.queueUpdate({ ...point, name: 'Draft' })
    store.removeFromPending('update-1')
    store.setFavoritePlaces({ points: [{ ...point, historyId: 'h', historyRevision: 3 }], areas: [] })
    store.queueUpdate({ ...point, name: 'New draft' })
    expect(store.pendingHistoryRevisions()).toEqual({ h: 3 })
})

it('rebuilds a details-only preview from fresh dates and shape without writing stale geometry', async () => {
    store.setFavoritePlaces({ points: [], areas: [{ ...area, historyId: 'h', historyRevision: 1 }] })
    store.queueUpdate({ ...area, name: 'Typo fix' })
    const fresh = { ...area, northEastLat: 55, validFrom: '2026-01-01T00:00:00Z', historyId: 'h', historyRevision: 2 }
    apiService.get.mockResolvedValue({ points: [], areas: [fresh] })
    await store.reviewPendingChanges()
    expect(store.previewFavorites[0]).toMatchObject({ northEastLat: 55, validFrom: fresh.validFrom, name: 'Typo fix' })
    expect(store.pendingUpdates[2].preview[0].after).toMatchObject({ northEastLat: 55, validFrom: fresh.validFrom })
    expect(store.structuralPending('h')).toBeUndefined()
    apiService.post.mockResolvedValue({ histories: [] })
    await store.applyPendingChanges()
    expect(apiService.post.mock.calls[0][1].updates[0].changes).toEqual({ name: 'Typo fix', city: undefined, country: undefined })
})

it('invalidates a queued PERIOD when review finds an externally changed untouched neighbor bound', async () => {
    const at = day => `2026-11-${day}T00:00:00Z`
    store.setFavoritePlaces({ points: [
        { ...point, historyId: 'h', historyRevision: 2, validFrom: null, validUntil: at('10') },
        { ...point, id: 3, historyId: 'h', historyRevision: 2, validFrom: at('10'), validUntil: null }
    ], areas: [] })
    store.queueHistoryOperation({ type: 'PERIOD', favoriteId: 3, operations: [
        { type: 'PERIOD', favoriteId: 3, validFrom: at('11'), validUntil: null },
        { type: 'PERIOD', favoriteId: 1, validFrom: null, validUntil: at('11') }
    ] })
    apiService.get.mockResolvedValue({ points: store.favoritePlaces.points.map(row => ({ ...row,
        ...(row.id === 1 ? { validFrom: at('01') } : {}), historyRevision: 3 })), areas: [] })
    await store.reviewPendingChanges()
    expect(store.pendingOperations[0]).toMatchObject({ invalid: true, invalidReason: 'favoriteHistory.ux.periodNeedsRecreate' })
    expect(store.pendingOperations[0].operations[1].validFrom).toBeNull()
    await expect(store.applyPendingChanges()).rejects.toThrow('Reload for review')
    expect(apiService.post).not.toHaveBeenCalled()
})
