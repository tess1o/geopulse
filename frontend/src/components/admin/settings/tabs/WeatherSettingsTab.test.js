import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import WeatherSettingsTab from './WeatherSettingsTab.vue'

const toastAdd = vi.fn()
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: toastAdd }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), post: vi.fn() } }))

// What apiService rethrows: an axios error carrying the backend problem document.
const problemError = (status, detail) => Object.assign(new Error(`Request failed with status code ${status}`), {
  status,
  response: { status, data: { type: 'about:blank', status, title: 'Conflict', detail, code: 'WEATHER_NOT_CONFIGURED' } }
})

const weatherSettings = [
  { key: 'weather.enabled', value: 'false', valueType: 'BOOLEAN' },
  { key: 'weather.open-meteo.enabled', value: 'true', valueType: 'BOOLEAN' },
  { key: 'weather.primary-provider', value: 'OPEN_METEO', valueType: 'STRING' }
]

const errorDetail = () => toastAdd.mock.calls.map(([toast]) => toast).filter(toast => toast.severity === 'error').at(-1)?.detail

describe('WeatherSettingsTab request failures', () => {
  let wrapper

  beforeEach(async () => {
    setActivePinia(createPinia())
    toastAdd.mockClear()
    apiService.get.mockImplementation(async (url) => url === '/admin/weather/status' ? {} : weatherSettings)
    apiService.post.mockRejectedValue(problemError(409, 'No weather provider is configured'))
    wrapper = shallowMount(WeatherSettingsTab)
    await flushPromises()
  })

  it('shows the server detail when processing cannot start', async () => {
    await wrapper.vm.processWeatherNow()

    expect(errorDetail()).toBe('No weather provider is configured')
  })

  it('shows the server detail when saving fails', async () => {
    wrapper.vm.settings.find(setting => setting.key === 'weather.enabled').currentValue = true
    await wrapper.vm.saveAllChanges()

    expect(apiService.post).toHaveBeenCalledWith('/admin/settings/bulk', expect.anything())
    expect(errorDetail()).toBe('No weather provider is configured')
  })

  it('shows the server detail when the connection test fails', async () => {
    await wrapper.vm.testConnection()

    expect(errorDetail()).toBe('No weather provider is configured')
  })
})
