import { flushPromises, shallowMount } from '@vue/test-utils'
import { AxiosError } from 'axios'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import TripClassificationDialog from './TripClassificationDialog.vue'
import TripMovementTypeQuickEditDialog from './TripMovementTypeQuickEditDialog.vue'

const toastAdd = vi.fn()
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: toastAdd }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), post: vi.fn() } }))

// What apiService rethrows: an axios error carrying the backend problem document.
const problemError = (status, detail) => Object.assign(new Error(`Request failed with status code ${status}`), {
  status,
  response: { status, data: { type: 'about:blank', status, title: 'Conflict', detail, code: 'TIMELINE_PREVIEW_STALE' } }
})

const trip = { id: 11, movementType: 'CAR', movementTypeSource: 'MANUAL', timestamp: '2026-01-01T12:00:00Z', tripDuration: 600 }
const tripTypeCorrection = { groupId: 'g1', op: 'SET_TRIP_TYPE', status: 'IN_EFFECT', target: { type: 'TRIP', id: 11 } }

const errorDetail = () => toastAdd.mock.calls.map(([toast]) => toast).filter(toast => toast.severity === 'error').at(-1)?.detail

const dialogs = {
  TripClassificationDialog: { component: TripClassificationDialog, save: 'saveManualMovementType', reset: 'resetToAutomaticMovementType' },
  TripMovementTypeQuickEditDialog: { component: TripMovementTypeQuickEditDialog, save: 'save', reset: 'reset' }
}

describe.each(Object.entries(dialogs))('%s movement type failures', (_name, { component, save, reset }) => {
  let wrapper
  let corrections

  beforeEach(async () => {
    setActivePinia(createPinia())
    toastAdd.mockClear()
    corrections = [tripTypeCorrection]
    apiService.get.mockImplementation(async (url) => url === '/timeline/corrections'
      ? corrections
      : { currentClassification: 'CAR', movementTypeSource: 'MANUAL' })
    apiService.post.mockRejectedValue(problemError(409, 'The timeline changed; review the correction again'))
    wrapper = shallowMount(component, { props: { visible: true, trip: { ...trip } } })
    await flushPromises()
  })

  it('shows the server detail when saving fails', async () => {
    wrapper.vm.selectedMovementType = 'BICYCLE'
    await wrapper.vm[save]()

    expect(apiService.post).toHaveBeenCalledWith('/timeline/corrections/preview', expect.anything())
    expect(errorDetail()).toBe('The timeline changed; review the correction again')
  })

  it('shows the server detail when resetting fails', async () => {
    await wrapper.vm[reset]()

    expect(apiService.post).toHaveBeenCalledWith('/timeline/corrections/g1/undo', {}, expect.anything())
    expect(errorDetail()).toBe('The timeline changed; review the correction again')
  })

  it('shows the translated fallback when the network fails', async () => {
    apiService.post.mockRejectedValue(new AxiosError('Network Error', 'ERR_NETWORK', undefined, {}))
    wrapper.vm.selectedMovementType = 'BICYCLE'
    await wrapper.vm[save]()

    expect(errorDetail()).toBe('Could not update movement type')
  })

  it('keeps the explanation when there is no correction to reset', async () => {
    corrections = []
    await wrapper.vm[reset]()

    expect(errorDetail()).toBe('There is no trip-type correction to undo. Use correction history to change this activity.')
  })
})
