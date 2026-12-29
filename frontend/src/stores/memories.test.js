import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('@/utils/apiService', () => ({
  default: { get: vi.fn(), post: vi.fn(), delete: vi.fn() }
}))

import apiService from '@/utils/apiService'
import { createLimiter, useMemoriesStore } from './memories'

describe('memories store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('loads the current edition or the one asked for', async () => {
    apiService.get.mockResolvedValue({ editionDate: '2026-12-13', cards: [] })
    const store = useMemoriesStore()

    await store.fetchEdition()
    await store.fetchEdition('2026-12-06')

    expect(apiService.get).toHaveBeenNthCalledWith(1, '/memories', {}, { redirectOnServerError: false })
    expect(apiService.get).toHaveBeenNthCalledWith(2, '/memories', { edition: '2026-12-06' }, { redirectOnServerError: false })
    expect(store.edition.editionDate).toBe('2026-12-13')
  })

  it('keeps a failed load as an error, not as an empty edition', async () => {
    apiService.get.mockRejectedValue({ response: { status: 500, data: { code: 'INTERNAL_ERROR' } } })
    const store = useMemoriesStore()

    await store.fetchEdition()

    expect(store.edition).toBeNull()
    expect(store.error).toMatchObject({ status: 500 })
  })

  it('hides and unhides', async () => {
    apiService.post.mockResolvedValue({ id: 4, kind: 'CITY', subjectKey: 'city:Portugal:Lisbon', label: 'Lisbon' })
    apiService.delete.mockResolvedValue(undefined)
    const store = useMemoriesStore()

    await store.hide({ kind: 'CITY', subjectKey: 'city:Portugal:Lisbon', label: 'Lisbon' })
    expect(apiService.post).toHaveBeenCalledWith('/memories/hidden', {
      kind: 'CITY', subjectKey: 'city:Portugal:Lisbon', label: 'Lisbon', dateFrom: null, dateTo: null
    })
    expect(store.hidden.map(rule => rule.id)).toEqual([4])

    await store.unhide(4)
    expect(apiService.delete).toHaveBeenCalledWith('/memories/hidden/4')
    expect(store.hidden).toEqual([])
  })

  it('asks for photos of a window and tolerates a missing window', async () => {
    apiService.get.mockResolvedValue({ photos: [{
      id: 'a',
      thumbnailUrl: '/api/v1/integrations/immich/photos/a/thumbnail',
      previewUrl: '/api/v1/integrations/immich/photos/a/preview',
      downloadUrl: '/api/v1/integrations/immich/photos/a/download'
    }] })
    const store = useMemoriesStore()

    expect(await store.fetchPhotos(null)).toEqual({ photos: [], found: 0, complete: true })
    // The API service adds /api/v1 itself, so photo URLs are kept relative to it, as in the Immich store.
    expect(await store.fetchPhotos({ start: '2023-12-14T00:00:00Z', end: '2023-12-18T00:00:00Z' }, 6)).toEqual({
      photos: [{
        id: 'a',
        thumbnailUrl: '/integrations/immich/photos/a/thumbnail',
        previewUrl: '/integrations/immich/photos/a/preview',
        downloadUrl: '/integrations/immich/photos/a/download'
      }],
      found: 1,
      complete: true
    })
    expect(apiService.get).toHaveBeenCalledWith('/memories/photos',
      { start: '2023-12-14T00:00:00Z', end: '2023-12-18T00:00:00Z', limit: 6 }, { redirectOnServerError: false })
  })

  it('loads every photo of a memory, oldest first, only when asked', async () => {
    apiService.get.mockResolvedValue({ photos: [
      { id: 'late', takenAt: '2023-12-17T10:00:00Z', thumbnailUrl: '/api/v1/integrations/immich/photos/late/thumbnail' },
      { id: 'early', takenAt: '2023-12-14T10:00:00Z', thumbnailUrl: '/api/v1/integrations/immich/photos/early/thumbnail' }
    ], totalCount: 2 })
    const store = useMemoriesStore()

    const photos = await store.fetchAllPhotos({ start: '2023-12-14T00:00:00Z', end: '2023-12-18T00:00:00Z' })

    expect(photos.map(photo => photo.id)).toEqual(['early', 'late'])
    expect(photos[0].thumbnailUrl).toBe('/integrations/immich/photos/early/thumbnail')
    expect(apiService.get).toHaveBeenCalledWith('/integrations/immich/photos/search',
      { from: '2023-12-14T00:00:00Z', to: '2023-12-18T00:00:00Z', limit: 500 }, { redirectOnServerError: false })
  })

  it('runs at most two photo requests at once', async () => {
    const limit = createLimiter(2)
    let running = 0
    let most = 0
    const release = []
    const task = () => new Promise(resolve => {
      running++
      most = Math.max(most, running)
      release.push(() => { running--; resolve() })
    })

    const all = Promise.all([1, 2, 3, 4].map(() => limit(task)))
    for (let i = 0; i < 4; i++) {
      await new Promise(resolve => setTimeout(resolve, 0))
      release.shift()?.()
    }
    await all

    expect(most).toBe(2)
  })
})
