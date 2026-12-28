import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import TimelinePreferencesPage from './TimelinePreferencesPage.vue'

const toastAdd = vi.fn()
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: toastAdd }) }))
vi.mock('vue-router', async (importOriginal) => ({
  ...await importOriginal(),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
  useRoute: () => ({ query: {} }),
  onBeforeRouteLeave: vi.fn()
}))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), put: vi.fn(), post: vi.fn() } }))
vi.mock('@/components/maps/dialogs/PanoramaxViewerDialog.vue', () => ({ default: { template: '<div />' } }))

// What apiService rethrows: an axios error carrying the backend problem document.
const problemError = (status, detail) => Object.assign(new Error(`Request failed with status code ${status}`), {
  status,
  response: { status, data: { type: 'about:blank', status, title: 'Bad Request', detail, code: 'VALIDATION_FAILED' } }
})

const errorDetail = () => toastAdd.mock.calls.map(([toast]) => toast).filter(toast => toast.severity === 'error').at(-1)?.detail

describe('TimelinePreferencesPage save failures', () => {
  let wrapper

  beforeEach(async () => {
    setActivePinia(createPinia())
    toastAdd.mockClear()
    apiService.get.mockImplementation(async (url) => url === '/trip-planning/boat-setup' ? { status: 'NOT_STARTED' } : {})
    wrapper = shallowMount(TimelinePreferencesPage, { global: { directives: { tooltip: () => {} } } })
    await flushPromises()
  })

  afterEach(() => wrapper?.unmount())

  it('shows the server detail when saving classification settings fails', async () => {
    apiService.put.mockRejectedValue(problemError(400, 'Walking max speed must be below 20 km/h'))

    await wrapper.vm.savePreferences('classification', { walkingMaxAvgSpeed: 30 })

    expect(errorDetail()).toBe('Walking max speed must be below 20 km/h')
  })

  it('shows the server detail when Boat setup cannot start', async () => {
    apiService.put.mockResolvedValue({})
    apiService.post.mockRejectedValue(problemError(409, 'Water data is not installed on this server'))

    await wrapper.vm.savePreferences('boat-setup', { boatEnabled: true })

    expect(apiService.post).toHaveBeenCalledWith('/trip-planning/boat-setup')
    expect(errorDetail()).toBe('Water data is not installed on this server')
  })
})
