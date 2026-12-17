vi.hoisted(() => {
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: { getItem: vi.fn(), setItem: vi.fn(), removeItem: vi.fn(), clear: vi.fn() }
  })
})

import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { useAuthStore } from '@/stores/auth'
import GeocodingSettingsTab from './GeocodingSettingsTab.vue'

const mocks = vi.hoisted(() => ({ get: vi.fn(), delete: vi.fn(), toast: vi.fn() }))
vi.mock('@/utils/apiService', () => ({ default: {
  get: mocks.get, delete: mocks.delete, isTokenExpired: () => false, clearAuthData: vi.fn()
} }))
vi.mock('@/composables/useAdminSettings', () => ({ useAdminSettings: () => ({ loadSettings: async () => [] }) }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: mocks.toast }) }))

const mountTab = async (readOnly = false) => {
  const pinia = createPinia()
  setActivePinia(pinia)
  useAuthStore().user = { role: 'ADMIN', canViewAdmin: true, adminReadOnly: readOnly }
  const wrapper = mount(GeocodingSettingsTab, { global: {
    plugins: [pinia],
    directives: { tooltip: {} },
    stubs: {
      Button: { props: ['label', 'disabled', 'loading'], emits: ['click'], template: '<button :disabled="disabled || loading" @click="$emit(\'click\')">{{ label }}</button>' },
      Dialog: { props: ['visible', 'header'], template: '<div v-if="visible" class="purge-dialog"><h2>{{ header }}</h2><slot /><slot name="footer" /></div>' },
      Message: { template: '<div><slot /></div>' },
      SettingSection: { props: ['title'], template: '<section><h2>{{ title }}</h2><slot /></section>' },
      SettingItem: true,
      InputSwitch: true, InputNumber: true, InputText: true, Password: true, Select: true, Textarea: true, Tag: true
    }
  } })
  await flushPromises()
  return wrapper
}

const purgeButton = wrapper => wrapper.findAll('button').find(button => button.text().startsWith('Purge unused cache'))

describe('Unused shared geocoding cache', () => {
  beforeEach(() => {
    mocks.get.mockReset().mockImplementation(async path => path.endsWith('/cache/unused') ? { count: 3 } : [])
    mocks.delete.mockReset().mockResolvedValue({ count: 3 })
    mocks.toast.mockReset()
  })

  it('requires confirmation and shows the actual deleted count', async () => {
    const wrapper = await mountTab()
    expect(purgeButton(wrapper).text()).toBe('Purge unused cache (3 rows)')
    await purgeButton(wrapper).trigger('click')
    expect(mocks.delete).not.toHaveBeenCalled()
    expect(wrapper.find('.purge-dialog').text()).toContain('looked up again')
    expect(wrapper.find('.purge-dialog').text()).toContain('Private place customizations')
    mocks.get.mockImplementation(async path => path.endsWith('/cache/unused') ? { count: 0 } : [])
    await wrapper.find('.purge-dialog').findAll('button').find(button => button.text() === 'Purge cache').trigger('click')
    await flushPromises()
    expect(mocks.delete).toHaveBeenCalledWith('/admin/geocoding/cache/unused')
    expect(mocks.toast).toHaveBeenCalledWith(expect.objectContaining({ detail: 'Deleted 3 unused cache entries.' }))
    expect(wrapper.find('.purge-dialog').exists()).toBe(false)
    expect(purgeButton(wrapper).element.disabled).toBe(true)
    wrapper.unmount()
  })

  it.each([true, false])('disables purge for read-only=%s or zero rows', async readOnly => {
    if (!readOnly) mocks.get.mockImplementation(async path => path.endsWith('/cache/unused') ? { count: 0 } : [])
    const wrapper = await mountTab(readOnly)
    expect(purgeButton(wrapper).element.disabled).toBe(true)
    expect(mocks.delete).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('keeps the action disabled if counting fails and shows an error', async () => {
    mocks.get.mockImplementation(async path => {
      if (path.endsWith('/cache/unused')) throw new Error('Unavailable')
      return []
    })
    const wrapper = await mountTab()
    expect(purgeButton(wrapper).element.disabled).toBe(true)
    expect(mocks.toast).toHaveBeenCalledWith(expect.objectContaining({ severity: 'error' }))
    wrapper.unmount()
  })

  it('keeps confirmation open when deletion fails so the admin can retry', async () => {
    mocks.delete.mockRejectedValue(new Error('Unavailable'))
    const wrapper = await mountTab()
    await purgeButton(wrapper).trigger('click')
    await wrapper.find('.purge-dialog').findAll('button').find(button => button.text() === 'Purge cache').trigger('click')
    await flushPromises()
    expect(wrapper.find('.purge-dialog').exists()).toBe(true)
    expect(mocks.toast).toHaveBeenCalledWith(expect.objectContaining({ severity: 'error' }))
    wrapper.unmount()
  })
})
