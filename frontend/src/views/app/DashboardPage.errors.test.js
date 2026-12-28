import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import { useDateRangeStore } from '@/stores/dateRange'
import DashboardPage from './DashboardPage.vue'

const toastAdd = vi.fn()
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: toastAdd }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn() } }))
vi.mock('@/components/maps/dialogs/PanoramaxViewerDialog.vue', () => ({ default: { template: '<div />' } }))

// What apiService rethrows: an axios error carrying the backend problem document.
const problemError = (status, detail) => Object.assign(new Error(`Request failed with status code ${status}`), {
  status,
  response: { status, data: { type: 'about:blank', status, title: 'Bad Request', detail, code: 'VALIDATION_FAILED' } }
})

describe('DashboardPage statistics load failures', () => {
  let wrapper

  beforeEach(() => {
    setActivePinia(createPinia())
    toastAdd.mockClear()
  })

  afterEach(() => wrapper?.unmount())

  it('shows the server detail for the selected-range, weekly and monthly toasts', async () => {
    apiService.get.mockImplementation(async (url) => {
      throw problemError(400, `Cannot load ${url}`)
    })
    useDateRangeStore().setDateRange(['2026-01-01T00:00:00.000Z', '2026-01-07T23:59:59.999Z'])

    wrapper = shallowMount(DashboardPage)
    await flushPromises()

    const details = Object.fromEntries(toastAdd.mock.calls.map(([toast]) => [toast.summary, toast.detail]))
    expect(details).toEqual({
      'Failed to fetch selected range stats': 'Cannot load /statistics',
      'Failed to fetch weekly stats': 'Cannot load /statistics/weekly',
      'Failed to fetch monthly stats': 'Cannot load /statistics/monthly'
    })
  })
})
