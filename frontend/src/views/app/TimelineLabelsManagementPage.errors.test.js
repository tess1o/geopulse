import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { PrimeVueConfirmSymbol } from 'primevue/useconfirm'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import { useTripsStore } from '@/stores/trips'
import TimelineLabelsManagementPage from './TimelineLabelsManagementPage.vue'

const toastAdd = vi.fn()
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: toastAdd }) }))
vi.mock('vue-router', async (importOriginal) => ({ ...await importOriginal(), useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), post: vi.fn(), delete: vi.fn() } }))
vi.mock('@/components/maps/dialogs/PanoramaxViewerDialog.vue', () => ({ default: { template: '<div />' } }))

// What apiService rethrows: an axios error carrying the backend problem document.
const problemError = (status, detail) => Object.assign(new Error(`Request failed with status code ${status}`), {
  status,
  response: { status, data: { type: 'about:blank', status, title: 'Conflict', detail, code: 'CONFLICT' } }
})

const label = { id: 7, name: 'Lisbon', source: 'manual', startTime: '2026-01-01T00:00:00Z', endTime: '2026-01-05T00:00:00Z' }
const linkedTrip = { id: 3, name: 'Lisbon plan', timelineLabelId: 7 }

const errorDetail = () => toastAdd.mock.calls.map(([toast]) => toast).filter(toast => toast.severity === 'error').at(-1)?.detail

describe('TimelineLabelsManagementPage request failures', () => {
  let wrapper

  beforeEach(async () => {
    setActivePinia(createPinia())
    toastAdd.mockClear()
    apiService.get.mockResolvedValue([])
    apiService.post.mockRejectedValue(problemError(409, 'Server says no'))
    apiService.delete.mockRejectedValue(problemError(409, 'Server says no'))
    wrapper = shallowMount(TimelineLabelsManagementPage, {
      global: {
        // Accept every confirmation straight away so the guarded request runs.
        provide: { [PrimeVueConfirmSymbol]: { require: ({ accept }) => accept(), close: () => {} } },
        directives: { tooltip: () => {} }
      }
    })
    await flushPromises()
  })

  it('shows the server detail when unlinking a trip plan fails', async () => {
    useTripsStore().trips = [linkedTrip]
    wrapper.vm.unlinkTagFromTrip(label)
    await flushPromises()

    expect(apiService.delete).toHaveBeenCalledWith('/trips/3/timeline-label')
    expect(errorDetail()).toBe('Server says no')
  })

  it('shows the server detail when deleting a linked label fails', async () => {
    wrapper.vm.openLinkedDeleteDialog(label)
    await wrapper.vm.deleteLinkedTag('delete_both')

    expect(errorDetail()).toBe('Server says no')
  })

  it('shows the server detail when creating a trip plan from a label fails', async () => {
    await wrapper.vm.createTripWorkspace(label)

    expect(apiService.post).toHaveBeenCalledWith('/trips/from-timeline-label/7')
    expect(errorDetail()).toBe('Server says no')
  })

  it('shows the server detail when deleting a label fails', async () => {
    wrapper.vm.deleteTag(label)
    await flushPromises()

    expect(errorDetail()).toBe('Server says no')
  })

  it('shows the server detail when bulk deleting labels fails', async () => {
    wrapper.vm.selectedTags = [label]
    wrapper.vm.bulkDelete()
    await flushPromises()

    expect(errorDetail()).toBe('Server says no')
  })
})
