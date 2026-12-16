import { flushPromises } from '@vue/test-utils'
import { watch } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { REWIND_PHOTO_BUDGET_MS, REWIND_PREVIEW_TIMEOUT_MS, useRewindPhotos } from './useRewindPhotos'

const { store, imageService } = vi.hoisted(() => ({
  store: { fetchConfig: vi.fn(), searchPhotos: vi.fn(), isConfigured: true },
  imageService: { loadAuthenticatedImage: vi.fn(), revokeBlobUrl: vi.fn() }
}))
vi.mock('@/stores/immich', () => ({ useImmichStore: () => store }))
vi.mock('@/utils/imageService', () => ({ imageService }))

const deferred = () => {
  let resolve
  let reject
  const promise = new Promise((done, fail) => { resolve = done; reject = fail })
  return { promise, resolve, reject }
}
const trip = (id = 1, kind = 'TRIP') => ({
  id, kind, startTime: `2026-03-${String(id).padStart(2, '0')}T10:00:00Z`,
  endTime: `2026-03-${String(id).padStart(2, '0')}T12:00:00Z`
})
const photo = (id) => ({ id, takenAt: '2026-03-01T11:00:00Z', previewUrl: `/photos/${id}/preview`, thumbnailUrl: `/photos/${id}/thumbnail` })
let loaders
const createLoader = () => {
  const loader = useRewindPhotos()
  loaders.push(loader)
  return loader
}

describe('Rewind photo loading', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.resetAllMocks()
    loaders = []
    store.isConfigured = true
    store.fetchConfig.mockResolvedValue({ enabled: true })
    store.searchPhotos.mockResolvedValue({ photos: [] })
    imageService.loadAuthenticatedImage.mockImplementation(async endpoint => `blob:${endpoint}`)
    vi.stubGlobal('Image', class {
      decode() { return this.src.includes('undecodable') ? Promise.reject(new Error('corrupt')) : Promise.resolve() }
    })
  })

  afterEach(() => {
    loaders.forEach(loader => loader.reset())
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('settles immediately without searches when Immich is not configured', async () => {
    store.isConfigured = false
    const loader = createLoader()
    await loader.search([trip(1), trip(2)])
    expect(loader.phase.value).toBe('unconfigured')
    expect(loader.chapterPhotos.value).toEqual([[], []])
    expect(store.searchPhotos).not.toHaveBeenCalled()
    await loader.preload([{ index: 0, photos: [] }])
    expect(loader.sceneStatus.value.get(0)).toBe('done')
    await vi.advanceTimersByTimeAsync(REWIND_PHOTO_BUDGET_MS)
    expect(loader.phase.value).toBe('unconfigured')
  })

  it('uses each kind’s window and normalizes authenticated image URLs without losing metadata', async () => {
    const memory = { ...photo('one'), previewUrl: '/api/v1/preview', thumbnailUrl: '/api/v1/thumbnail', width: 1600, height: 1200, latitude: 49, longitude: 24, isFavorite: true, rating: 5, faces: [] }
    store.searchPhotos.mockResolvedValue({ photos: [memory] })
    const loader = createLoader()
    await loader.search([trip(1), trip(2, 'JOURNEY')])
    expect(store.searchPhotos.mock.calls).toEqual([
      [{ startDate: '2026-03-01T10:00:00Z', endDate: '2026-03-03T12:00:00.000Z' }],
      [{ startDate: '2026-03-02T10:00:00Z', endDate: '2026-03-02T12:00:00.000Z' }]
    ])
    expect(loader.chapterPhotos.value[0][0]).toEqual({ ...memory, previewUrl: '/preview', thumbnailUrl: '/thumbnail' })
    expect(loader.progress.value).toEqual({ done: 2, total: 2 })
    await loader.preload(loader.chapterPhotos.value.map((photos, index) => ({ index, photos })))
    expect(loader.progress.value).toEqual({ done: 3, total: 3 })
  })

  it('limits searches to three and publishes all chapters together in input order', async () => {
    const requests = []
    store.searchPhotos.mockImplementation(() => {
      const request = deferred()
      requests.push(request)
      return request.promise
    })
    const loader = createLoader()
    const work = loader.search([1, 2, 3, 4, 5].map(id => trip(id)))
    await flushPromises()
    expect(requests).toHaveLength(3)
    requests[1].resolve({ photos: [photo('second')] })
    await flushPromises()
    expect(requests).toHaveLength(4)
    expect(loader.chapterPhotos.value).toBeNull()
    requests[0].resolve({ photos: [photo('first')] })
    await flushPromises()
    expect(requests).toHaveLength(5)
    requests[2].resolve({ photos: [photo('third')] })
    requests[3].resolve({ photos: [photo('fourth')] })
    requests[4].resolve({ photos: [photo('fifth')] })
    await work
    expect(loader.chapterPhotos.value.map(photos => photos[0].id)).toEqual(['first', 'second', 'third', 'fourth', 'fifth'])
  })

  it('retries a failed search once, then requires retry and preserves successful chapter searches', async () => {
    store.searchPhotos.mockImplementation(({ startDate }) => startDate.includes('03-01')
      ? Promise.resolve({ photos: [photo('saved')] })
      : Promise.reject(new Error('offline')))
    const loader = createLoader()
    await loader.search([trip(1), trip(2)])
    expect(store.searchPhotos).toHaveBeenCalledTimes(3)
    expect(loader.phase.value).toBe('failed')
    expect(loader.chapterPhotos.value).toBeNull()
    store.searchPhotos.mockResolvedValue({ photos: [photo('retried')] })
    await loader.keepWaiting()
    expect(store.searchPhotos).toHaveBeenCalledTimes(4)
    expect(loader.chapterPhotos.value.map(photos => photos[0].id)).toEqual(['saved', 'retried'])
    expect(loader.phase.value).toBe('loading')
  })

  it('reports configuration errors instead of treating them as an unconfigured account', async () => {
    store.fetchConfig.mockRejectedValueOnce(new Error('offline'))
    const loader = createLoader()
    await loader.search([trip()])
    expect(loader.phase.value).toBe('failed')
    expect(loader.chapterPhotos.value).toBeNull()
    await loader.keepWaiting()
    expect(loader.chapterPhotos.value).toEqual([[]])
  })

  it('becomes ready after two photo scenes while later previews keep loading', async () => {
    const requests = new Map()
    imageService.loadAuthenticatedImage.mockImplementation(endpoint => {
      const request = deferred()
      requests.set(endpoint, request)
      return request.promise
    })
    const loader = createLoader()
    await loader.search([])
    const work = loader.preload([{ index: 0, photos: [] }, ...['a', 'b', 'c'].map((id, index) => ({ index: index + 2, photos: [photo(id)] }))])
    await flushPromises()
    requests.get('/photos/a/preview').resolve('blob:a')
    await flushPromises()
    expect(loader.phase.value).toBe('loading')
    requests.get('/photos/b/preview').resolve('blob:b')
    await flushPromises()
    expect(loader.phase.value).toBe('ready')
    expect(loader.sceneStatus.value).toEqual(new Map([[0, 'done'], [2, 'done'], [3, 'done'], [4, 'loading']]))
    expect(loader.progress.value).toEqual({ done: 2, total: 3 })
    requests.get('/photos/c/preview').resolve('blob:c')
    await work
    expect(loader.urls.value.size).toBe(3)
  })

  it('queues previews in scene order with four workers and downloads shared photos once', async () => {
    const requests = []
    imageService.loadAuthenticatedImage.mockImplementation(endpoint => {
      const request = deferred()
      requests.push({ ...request, endpoint })
      return request.promise
    })
    const loader = createLoader()
    await loader.search([])
    const first = ['a', 'b', 'c', 'd', 'e'].map(photo)
    const work = loader.preload([{ index: 0, photos: first }, { index: 1, photos: [photo('a'), photo('f')] }])
    await flushPromises()
    expect(requests.map(request => request.endpoint)).toEqual(first.slice(0, 4).map(photo => photo.previewUrl))
    requests[0].resolve('blob:a')
    await flushPromises()
    expect(requests[4].endpoint).toBe('/photos/e/preview')
    requests[1].resolve('blob:b')
    await flushPromises()
    expect(requests[5].endpoint).toBe('/photos/f/preview')
    requests.slice(2).forEach((request, index) => request.resolve(`blob:${index + 2}`))
    await work
    expect(imageService.loadAuthenticatedImage).toHaveBeenCalledTimes(6)
    expect(loader.phase.value).toBe('ready')
  })

  it('times out a hanging preview, retries once and skips only that photo', async () => {
    imageService.loadAuthenticatedImage.mockImplementation(endpoint => endpoint.includes('hang')
      ? new Promise(() => {}) : Promise.resolve('blob:good'))
    const loader = createLoader()
    await loader.search([])
    const work = loader.preload([{ index: 7, photos: [photo('hang'), photo('good')] }])
    await vi.advanceTimersByTimeAsync(REWIND_PREVIEW_TIMEOUT_MS)
    expect(imageService.loadAuthenticatedImage.mock.calls.filter(([endpoint]) => endpoint.includes('hang'))).toHaveLength(2)
    expect(loader.sceneStatus.value.get(7)).toBe('loading')
    await vi.advanceTimersByTimeAsync(REWIND_PREVIEW_TIMEOUT_MS)
    await work
    expect(loader.urls.value).toEqual(new Map([['good', 'blob:good']]))
    expect(loader.sceneStatus.value.get(7)).toBe('done')
    expect(loader.phase.value).toBe('ready')
  })

  it('retries skipped previews on keepWaiting without reloading successful ones', async () => {
    imageService.loadAuthenticatedImage.mockImplementation(endpoint => endpoint.includes('bad') ? Promise.reject(new Error('offline')) : Promise.resolve('blob:good'))
    const loader = createLoader()
    await loader.search([])
    await loader.preload([{ index: 1, photos: [photo('bad'), photo('good')] }])
    expect(imageService.loadAuthenticatedImage).toHaveBeenCalledTimes(3)
    imageService.loadAuthenticatedImage.mockResolvedValue('blob:recovered')
    await loader.keepWaiting()
    expect(imageService.loadAuthenticatedImage).toHaveBeenCalledTimes(4)
    expect(loader.urls.value).toEqual(new Map([['good', 'blob:good'], ['bad', 'blob:recovered']]))
  })

  it('revokes a timed-out attempt’s late blob without replacing its successful retry', async () => {
    const late = deferred()
    imageService.loadAuthenticatedImage.mockReturnValueOnce(late.promise).mockResolvedValue('blob:retry')
    const loader = createLoader()
    await loader.search([])
    const work = loader.preload([{ index: 0, photos: [{ ...photo('one'), previewUrl: null }] }])
    await vi.advanceTimersByTimeAsync(REWIND_PREVIEW_TIMEOUT_MS)
    await work
    expect(imageService.loadAuthenticatedImage).toHaveBeenCalledWith('/photos/one/thumbnail')
    late.resolve('blob:late')
    await flushPromises()
    expect(imageService.revokeBlobUrl).toHaveBeenCalledWith('blob:late')
    expect(loader.urls.value.get('one')).toBe('blob:retry')
  })

  it('stalls at the overall budget and needs keepWaiting to resume after late search success', async () => {
    const request = deferred()
    store.searchPhotos.mockReturnValue(request.promise)
    const loader = createLoader()
    const work = loader.search([trip()])
    await flushPromises()
    await vi.advanceTimersByTimeAsync(REWIND_PHOTO_BUDGET_MS)
    expect(loader.phase.value).toBe('stalled')
    request.resolve({ photos: [] })
    await work
    await loader.preload([{ index: 0, photos: [] }])
    expect(loader.phase.value).toBe('stalled')
    await loader.keepWaiting()
    expect(loader.phase.value).toBe('ready')
  })

  it('renews the budget while an existing search is still pending without duplicating it', async () => {
    const request = deferred()
    store.searchPhotos.mockReturnValue(request.promise)
    const loader = createLoader()
    const work = loader.search([trip()])
    await flushPromises()
    await vi.advanceTimersByTimeAsync(REWIND_PHOTO_BUDGET_MS)
    const retry = loader.keepWaiting()
    await vi.advanceTimersByTimeAsync(REWIND_PHOTO_BUDGET_MS - 1)
    expect(loader.phase.value).toBe('searching')
    expect(store.searchPhotos).toHaveBeenCalledTimes(1)
    request.resolve({ photos: [] })
    await Promise.all([work, retry])
    expect(loader.chapterPhotos.value).toEqual([[]])
  })

  it('revokes loaded and late blob URLs on reset and ignores obsolete work', async () => {
    const late = deferred()
    imageService.loadAuthenticatedImage.mockImplementation(endpoint => endpoint.includes('late') ? late.promise : Promise.resolve('blob:loaded'))
    const loader = createLoader()
    await loader.search([])
    const work = loader.preload([{ index: 0, photos: [photo('loaded'), photo('late')] }])
    await flushPromises()
    loader.reset()
    await work
    late.resolve('blob:late')
    await flushPromises()
    expect(imageService.revokeBlobUrl.mock.calls.map(([url]) => url)).toEqual(['blob:loaded', 'blob:late'])
    expect(loader.phase.value).toBe('idle')
    expect(loader.chapterPhotos.value).toBeNull()
    expect(loader.urls.value.size).toBe(0)
    expect(loader.progress.value).toEqual({ done: 0, total: 0 })
    expect(vi.getTimerCount()).toBe(0)
  })

  it('ignores late metadata from a replaced film', async () => {
    const old = deferred()
    store.searchPhotos.mockReturnValueOnce(old.promise).mockResolvedValue({ photos: [photo('new')] })
    const loader = createLoader()
    const previous = loader.search([trip(1)])
    await flushPromises()
    await loader.search([trip(2)])
    old.resolve({ photos: [photo('old')] })
    await previous
    expect(loader.chapterPhotos.value[0][0].id).toBe('new')
    expect(loader.phase.value).toBe('loading')
  })

  it('joins repeated preload calls without losing pending scene statuses', async () => {
    const request = deferred()
    imageService.loadAuthenticatedImage.mockReturnValue(request.promise)
    const loader = createLoader()
    await loader.search([])
    const scenes = [{ index: 3, photos: [photo('one')] }]
    const first = loader.preload(scenes)
    const second = loader.preload(scenes)
    request.resolve('blob:one')
    await Promise.all([first, second])
    expect(imageService.loadAuthenticatedImage).toHaveBeenCalledTimes(1)
    expect(loader.sceneStatus.value.get(3)).toBe('done')
  })

  it('revokes undecodable previews and handles the no-photo film immediately', async () => {
    const loader = createLoader()
    await loader.search([])
    await loader.preload([{ index: 0, photos: [photo('undecodable')] }])
    expect(imageService.revokeBlobUrl).toHaveBeenCalledTimes(2)
    expect(loader.urls.value.size).toBe(0)
    expect(loader.phase.value).toBe('ready')
    loader.reset()
    await loader.search([])
    await loader.preload([{ index: 0, photos: [] }])
    expect(loader.sceneStatus.value.get(0)).toBe('done')
    expect(loader.phase.value).toBe('ready')
  })

  it('preserves readiness when the caller starts preloading as soon as metadata is published', async () => {
    const loader = createLoader()
    const stop = watch(loader.chapterPhotos, photos => {
      if (photos) loader.preload(photos.map((photos, index) => ({ index, photos })))
    }, { flush: 'sync' })
    await loader.search([trip()])
    expect(loader.phase.value).toBe('ready')
    stop()
  })
})
