import { flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { effectScope, ref, shallowRef } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import { useSearchMapPhotos } from './useSearchMapPhotos'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: key => key }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn() } }))

const day = date => ({
  date, startUtc: `${date}T00:00:00Z`, endUtc: new Date(Date.parse(`${date}T00:00:00Z`) + 86400000).toISOString().replace('.000', '')
})
const photo = (id, takenAt) => ({ id, takenAt, thumbnailUrl: `/api/v1/integrations/immich/photos/${id}/thumbnail` })
const ranges = () => apiService.get.mock.calls.map(([, params]) => [params.from, params.to])

describe('search map photos', () => {
  let scope
  const start = (days, enabled) => {
    scope = effectScope()
    return scope.run(() => useSearchMapPhotos({ days, enabled }))
  }
  beforeEach(() => {
    vi.resetAllMocks()
    setActivePinia(createPinia())
  })
  afterEach(() => scope.stop())

  it('asks Immich only once the layer is on, once per run of days, and drops the next midnight', async () => {
    apiService.get.mockImplementation(async (_, { from }) => ({ photos: from.startsWith('2026-08')
      ? [photo('old', '2026-08-09T12:00:00Z')]
      : [photo('a', '2026-12-02T10:00:00Z'), photo('b', '2026-12-03T10:00:00Z'), photo('next', '2026-12-04T00:00:00Z')] }))
    const days = shallowRef([day('2026-12-03'), day('2026-12-02'), day('2026-08-09')])
    const enabled = ref(false)
    const { photos, photosLoading } = start(days, enabled)
    await flushPromises()
    expect(apiService.get).not.toHaveBeenCalled()

    enabled.value = true
    await flushPromises()
    expect(ranges()).toEqual([['2026-12-02T00:00:00Z', '2026-12-04T00:00:00Z'], ['2026-08-09T00:00:00Z', '2026-08-10T00:00:00Z']])
    expect(photos.value.map(item => item.id)).toEqual(['b', 'a', 'old'])
    expect(photos.value[0].thumbnailUrl).toBe('/integrations/immich/photos/b/thumbnail')
    expect(photosLoading.value).toBe(false)

    // One of those days on its own needs no new request.
    days.value = [days.value[1]]
    await flushPromises()
    expect(photos.value.map(item => item.id)).toEqual(['a'])
    expect(apiService.get).toHaveBeenCalledTimes(2)
  })

  it('reports a failure and tries the day again when the layer is switched on again', async () => {
    apiService.get.mockRejectedValueOnce({ response: { status: 502, data: { detail: 'Immich is down' } } })
      .mockResolvedValueOnce({ photos: [photo('a', '2026-12-03T10:00:00Z')] })
    const enabled = ref(true)
    const { photos, photosError, photosLoading } = start(shallowRef([day('2026-12-03')]), enabled)
    await flushPromises()
    expect(photosError.value).toContain('Immich is down')
    expect(photosLoading.value).toBe(false)
    enabled.value = false
    await flushPromises()
    enabled.value = true
    await flushPromises()
    expect(photosError.value).toBe('')
    expect(photos.value).toHaveLength(1)
  })
})
