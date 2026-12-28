import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import apiService from '@/utils/apiService'
import { useCoverageStore } from './coverage'

vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn() } }))

describe('coverage tiles', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.resetAllMocks()
  })

  it('returns the cells of a tile and keeps nothing', async () => {
    const store = useCoverageStore()
    const cells = [[1, 2, 3]]
    apiService.get.mockResolvedValue({ gridMeters: 250, cells })

    expect(await store.fetchCoverageTile(12, 1206, 1540, 250)).toBe(cells)
    expect(apiService.get).toHaveBeenCalledWith('/coverage/tiles/12/1206/1540', { grid: 250 })
    expect(store.$state).not.toHaveProperty('cells')
  })

  it('rejects a malformed tile response', async () => {
    const store = useCoverageStore()
    apiService.get.mockResolvedValue([])

    await expect(store.fetchCoverageTile(12, 1206, 1540, 250)).rejects.toThrow('Invalid coverage tile response')
  })
})

describe('coverage status refresh', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.resetAllMocks()
    vi.spyOn(console, 'error').mockImplementation(() => {})
  })

  it('keeps the last status and marks it stale when a background refresh fails, until one succeeds', async () => {
    const store = useCoverageStore()
    const running = { userEnabled: false, processing: true }
    apiService.get.mockResolvedValueOnce(running)
    await store.fetchCoverageStatus()

    apiService.get.mockRejectedValueOnce(new Error('network down'))
    expect(await store.fetchCoverageStatus({ silent: true })).toEqual(running)
    expect(store.status).toEqual(running)
    expect(store.statusStale).toBe(true)
    expect(store.statusError).toBeNull()

    const stopped = { userEnabled: false, processing: false }
    apiService.get.mockResolvedValueOnce(stopped)
    await store.fetchCoverageStatus({ silent: true })
    expect(store.status).toEqual(stopped)
    expect(store.statusStale).toBe(false)
  })

  it('reports an error when a background refresh fails before any status arrived', async () => {
    const store = useCoverageStore()
    apiService.get.mockRejectedValueOnce(new Error('backend restarting'))

    expect(await store.fetchCoverageStatus({ silent: true })).toBeNull()
    expect(store.statusError).not.toBeNull()
    expect(store.statusStale).toBe(false)
  })
})
