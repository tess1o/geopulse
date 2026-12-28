import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import { useDateRangeStore } from '@/stores/dateRange'
import TimelineReportsPage from './TimelineReportsPage.vue'

const toastAdd = vi.fn()
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: toastAdd }) }))
vi.mock('@/composables/useTimelineRegeneration', () => ({
  useTimelineRegeneration: () => ({ trackCorrectionRegeneration: vi.fn() })
}))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn() } }))

// What apiService rethrows: an axios error carrying the backend problem document.
const problemError = (status, detail) => Object.assign(new Error(`Request failed with status code ${status}`), {
  status,
  response: { status, data: { type: 'about:blank', status, title: 'Bad Request', detail, code: 'VALIDATION_FAILED' } }
})

describe('TimelineReportsPage timeline load failure', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    toastAdd.mockClear()
  })

  it('shows the server detail instead of "[object Object]"', async () => {
    apiService.get.mockRejectedValue(problemError(400, 'The date range is too long'))
    useDateRangeStore().setDateRange(['2026-01-01T00:00:00.000Z', '2026-01-07T23:59:59.999Z'])

    shallowMount(TimelineReportsPage)
    await flushPromises()

    const errorToast = toastAdd.mock.calls.map(([toast]) => toast).find(toast => toast.severity === 'error')
    expect(errorToast.detail).toBe('The date range is too long')
  })
})
