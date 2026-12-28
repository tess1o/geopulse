import { flushPromises, shallowMount } from '@vue/test-utils'
import { AxiosError } from 'axios'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import NotificationBell from './NotificationBell.vue'
import NotificationsPage from '@/views/app/NotificationsPage.vue'

const toastAdd = vi.fn()
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: toastAdd }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), patch: vi.fn() } }))
vi.mock('@/router', () => ({ default: { push: vi.fn() } }))
vi.mock('@/components/maps/dialogs/PanoramaxViewerDialog.vue', () => ({ default: { template: '<div />' } }))

// What apiService rethrows: an axios error carrying the backend problem document.
const problemError = (status, detail) => Object.assign(new Error(`Request failed with status code ${status}`), {
  status,
  response: { status, data: { type: 'about:blank', status, title: 'Not Found', detail, code: 'NOT_FOUND' } }
})

const errorDetail = () => toastAdd.mock.calls.map(([toast]) => toast).filter(toast => toast.severity === 'error').at(-1)?.detail

describe.each([
  ['NotificationBell', NotificationBell, id => id],
  ['NotificationsPage', NotificationsPage, id => ({ id })]
])('%s request failures', (_name, component, markSeenArgument) => {
  let wrapper

  beforeEach(async () => {
    setActivePinia(createPinia())
    toastAdd.mockClear()
    apiService.get.mockResolvedValue({ items: [], totalElements: 0 })
    apiService.patch.mockRejectedValue(problemError(404, 'That notification no longer exists'))
    wrapper = shallowMount(component, { global: { directives: { tooltip: () => {} } } })
    await flushPromises()
  })

  afterEach(() => wrapper?.unmount())

  it('shows the server detail when marking one notification fails', async () => {
    await wrapper.vm.markSeen(markSeenArgument(5))

    expect(errorDetail()).toBe('That notification no longer exists')
  })

  it('shows the server detail when marking all notifications fails', async () => {
    await wrapper.vm.markAllSeen()

    expect(errorDetail()).toBe('That notification no longer exists')
  })
})

describe('NotificationsPage load failure', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    toastAdd.mockClear()
  })

  it('shows the server detail', async () => {
    apiService.get.mockRejectedValue(problemError(400, 'Unknown notification source'))
    const wrapper = shallowMount(NotificationsPage, { global: { directives: { tooltip: () => {} } } })
    await flushPromises()

    expect(errorDetail()).toBe('Unknown notification source')
    wrapper.unmount()
  })

  it('shows the translated fallback when the network fails', async () => {
    apiService.get.mockRejectedValue(new AxiosError('Network Error', 'ERR_NETWORK', undefined, {}))
    const wrapper = shallowMount(NotificationsPage, { global: { directives: { tooltip: () => {} } } })
    await flushPromises()

    expect(errorDetail()).toBe('Failed to load notifications')
    wrapper.unmount()
  })
})
