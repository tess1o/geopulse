import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import CreateTimelineLabelDialog from './CreateTimelineLabelDialog.vue'
import EditTimelineLabelDialog from './EditTimelineLabelDialog.vue'

const toastAdd = vi.fn()
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: toastAdd }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), post: vi.fn(), put: vi.fn() } }))

// What apiService rethrows: an axios error carrying the backend problem document.
const problemError = (status, detail) => Object.assign(new Error(`Request failed with status code ${status}`), {
  status,
  response: { status, data: { type: 'about:blank', status, title: 'Bad Request', detail, code: 'VALIDATION_FAILED' } }
})

const errorDetail = () => toastAdd.mock.calls.map(([toast]) => toast).filter(toast => toast.severity === 'error').at(-1)?.detail

describe('timeline label dialog save failures', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    toastAdd.mockClear()
    apiService.get.mockResolvedValue([])
  })

  it('edit shows the server detail', async () => {
    apiService.put.mockRejectedValue(problemError(400, 'A label with this name already exists'))
    const wrapper = shallowMount(EditTimelineLabelDialog, { props: { visible: true, timelineLabel: null } })
    await wrapper.setProps({
      timelineLabel: { id: 7, name: 'Lisbon', color: '#FF6B6B', startTime: '2026-01-01T00:00:00Z', endTime: '2026-01-05T00:00:00Z' }
    })

    await wrapper.vm.updateTimelineLabel()

    expect(errorDetail()).toBe('A label with this name already exists')
  })

  it('create shows the server detail', async () => {
    apiService.post.mockRejectedValue(problemError(400, 'A label with this name already exists'))
    const wrapper = shallowMount(CreateTimelineLabelDialog, { props: { visible: true } })
    wrapper.vm.form.name = 'Lisbon'
    wrapper.vm.dateRange = [new Date('2026-01-01T00:00:00Z'), new Date('2026-01-05T00:00:00Z')]

    await wrapper.vm.createTimelineLabel()
    await flushPromises()

    expect(apiService.post).toHaveBeenCalledWith('/timeline-labels', expect.anything())
    expect(errorDetail()).toBe('A label with this name already exists')
  })
})
