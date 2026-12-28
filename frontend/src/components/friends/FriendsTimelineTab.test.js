import { flushPromises, shallowMount } from '@vue/test-utils'
import { AxiosError } from 'axios'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import { useDateRangeStore } from '@/stores/dateRange'
import FriendsTimelineTab from './FriendsTimelineTab.vue'

const toastAdd = vi.fn()
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: toastAdd }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn() } }))
vi.mock('@/components/maps/dialogs/PanoramaxViewerDialog.vue', () => ({ default: { template: '<div />' } }))

// What apiService rethrows: an axios error carrying the backend problem document.
const problemError = (status, detail) => Object.assign(new Error(`Request failed with status code ${status}`), {
  status,
  response: { status, data: { type: 'about:blank', status, title: 'Forbidden', detail, code: 'FORBIDDEN' } }
})

describe('FriendsTimelineTab load failure', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    toastAdd.mockClear()
  })

  it('shows the server detail', async () => {
    apiService.get.mockRejectedValue(problemError(403, 'Your friend stopped sharing their timeline'))
    const wrapper = shallowMount(FriendsTimelineTab)
    useDateRangeStore().setDateRange(['2026-01-01T00:00:00.000Z', '2026-01-07T23:59:59.999Z'])
    await flushPromises()

    expect(toastAdd).toHaveBeenCalledWith(expect.objectContaining({
      severity: 'error',
      detail: 'Your friend stopped sharing their timeline'
    }))
    wrapper.unmount()
  })

  // Nothing from the server explains these, so the translated fallback must win over technical text.
  it.each([
    ['a network failure', () => apiService.get.mockRejectedValue(new AxiosError('Network Error', 'ERR_NETWORK', undefined, {}))],
    ['a proxy error page', () => apiService.get.mockRejectedValue(new AxiosError('Request failed with status code 500',
      'ERR_BAD_RESPONSE', undefined, {}, { status: 500, data: '<html><body>502 Bad Gateway</body></html>' }))],
    ['an empty response body', () => apiService.get.mockResolvedValue(null)]
  ])('shows the translated fallback for %s', async (_name, arrange) => {
    arrange()
    const wrapper = shallowMount(FriendsTimelineTab)
    useDateRangeStore().setDateRange(['2026-01-01T00:00:00.000Z', '2026-01-07T23:59:59.999Z'])
    await flushPromises()

    expect(toastAdd).toHaveBeenCalledWith(expect.objectContaining({
      severity: 'error',
      detail: 'Could not load friend timelines'
    }))
    wrapper.unmount()
  })
})
