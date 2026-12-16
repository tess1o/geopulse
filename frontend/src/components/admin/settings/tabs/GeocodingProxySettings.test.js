vi.hoisted(() => {
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: vi.fn(),
      setItem: vi.fn(),
      removeItem: vi.fn(),
      clear: vi.fn()
    }
  })
})

import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import GeocodingSettingsTab from './GeocodingSettingsTab.vue'
import { useAuthStore } from '@/stores/auth'

const mocks = vi.hoisted(() => ({
  loadSettings: vi.fn(),
  post: vi.fn(),
  toastAdd: vi.fn()
}))

vi.mock('@/composables/useAdminSettings', () => ({
  useAdminSettings: () => ({
    loadSettings: mocks.loadSettings,
    updateSetting: vi.fn(),
    resetSetting: vi.fn()
  })
}))

vi.mock('@/utils/apiService', () => ({
  default: {
    post: mocks.post,
    get: vi.fn().mockResolvedValue([]),
    isTokenExpired: vi.fn(() => false),
    clearAuthData: vi.fn(),
    handleError: vi.fn()
  }
}))

vi.mock('primevue/usetoast', () => ({
  useToast: () => ({ add: mocks.toastAdd })
}))

const setting = (key, valueType, currentValue) => ({
  key,
  label: key,
  description: `${key} description`,
  valueType,
  currentValue,
  defaultValue: String(currentValue),
  isDefault: true,
  readOnly: false
})

const geocodingSettings = (proxy = {}) => [
  setting('geocoding.primary-provider', 'STRING', 'nominatim'),
  setting('geocoding.fallback-provider', 'STRING', ''),
  setting('geocoding.nominatim.enabled', 'BOOLEAN', true),
  setting('geocoding.proxy.enabled', 'BOOLEAN', proxy.enabled ?? false),
  setting('geocoding.proxy.type', 'STRING', proxy.type ?? 'SOCKS5'),
  setting('geocoding.proxy.host', 'STRING', proxy.host ?? ''),
  setting('geocoding.proxy.port', 'INTEGER', 1080),
  setting('geocoding.proxy.username', 'STRING', proxy.username ?? ''),
  setting('geocoding.proxy.password', 'ENCRYPTED', proxy.password ?? ''),
  setting('geocoding.proxy.non-proxy-hosts', 'STRING', proxy.nonProxyHosts ?? '')
]

const PrimeStub = {
  props: ['modelValue'],
  emits: ['update:modelValue', 'change', 'input'],
  template: '<input :value="modelValue" @input="$emit(\'input\', $event)" @change="$emit(\'change\', $event)" />'
}

const mountTab = async (settings) => {
  mocks.loadSettings.mockResolvedValue(settings)
  const pinia = createPinia()
  setActivePinia(pinia)
  useAuthStore().user = { role: 'ADMIN', canViewAdmin: true, adminReadOnly: false }

  const wrapper = mount(GeocodingSettingsTab, {
    global: {
      plugins: [pinia],
      directives: { tooltip: {} },
      stubs: {
        Button: {
          props: ['label', 'disabled'],
          emits: ['click'],
          template: '<button :disabled="disabled" @click="$emit(\'click\')">{{ label }}</button>'
        },
        InputNumber: PrimeStub,
        InputSwitch: PrimeStub,
        InputText: PrimeStub,
        Password: PrimeStub,
        Select: PrimeStub,
        Textarea: PrimeStub,
        Message: { template: '<div><slot /></div>' },
        SettingItem: {
          props: ['setting'],
          template: '<div class="setting-item" :data-setting-id="setting.key"><slot name="control" :setting="setting" /></div>'
        },
        SettingSection: { props: ['title'], template: '<section><h2>{{ title }}</h2><slot /></section>' },
        Tag: { props: ['value'], template: '<span>{{ value }}</span>' }
      }
    }
  })
  await flushPromises()
  return wrapper
}

const proxyRows = (wrapper) => wrapper.findAll('[data-setting-id^="geocoding.proxy."]')
  .map(row => row.attributes('data-setting-id'))

const settingRef = (wrapper, key) => wrapper.vm.$.setupState.geocodingSettings.find(item => item.key === key)

const save = async (wrapper) => {
  wrapper.vm.$.setupState.hasUnsavedChanges = true
  await flushPromises()
  const saveButton = wrapper.findAll('button').find(button => button.text() === 'Save Changes')
  await saveButton.trigger('click')
  await flushPromises()
}

describe('Geocoding proxy settings', () => {
  beforeEach(() => {
    mocks.post.mockReset().mockResolvedValue({})
    mocks.toastAdd.mockReset()
  })

  it('shows only the switch until the proxy is enabled', async () => {
    const wrapper = await mountTab(geocodingSettings())
    expect(wrapper.text()).toContain('Proxy')
    expect(proxyRows(wrapper)).toEqual(['geocoding.proxy.enabled'])

    settingRef(wrapper, 'geocoding.proxy.enabled').currentValue = true
    await flushPromises()

    expect(proxyRows(wrapper)).toEqual([
      'geocoding.proxy.enabled',
      'geocoding.proxy.type',
      'geocoding.proxy.host',
      'geocoding.proxy.port',
      'geocoding.proxy.username',
      'geocoding.proxy.password',
      'geocoding.proxy.non-proxy-hosts'
    ])
  })

  it('saves proxy changes through the bulk settings endpoint', async () => {
    const wrapper = await mountTab(geocodingSettings())
    settingRef(wrapper, 'geocoding.proxy.enabled').currentValue = true
    settingRef(wrapper, 'geocoding.proxy.host').currentValue = 'proxy.lan'
    settingRef(wrapper, 'geocoding.proxy.non-proxy-hosts').currentValue = 'localhost, *.lan'

    await save(wrapper)

    expect(mocks.post).toHaveBeenCalledWith('/admin/settings/bulk', {
      settings: expect.arrayContaining([
        { key: 'geocoding.proxy.enabled', value: 'true' },
        { key: 'geocoding.proxy.host', value: 'proxy.lan' },
        { key: 'geocoding.proxy.non-proxy-hosts', value: 'localhost, *.lan' }
      ])
    })
  })

  it.each([
    ['a missing host', { enabled: true }, 'Proxy host is required'],
    ['SOCKS4 with a saved password', { enabled: true, host: 'proxy.lan', type: 'SOCKS4', password: '********' }, 'SOCKS4 does not support passwords'],
    ['a SOCKS5 username without password', { enabled: true, host: 'proxy.lan', username: 'geo' }, 'needs both a username and a password'],
    ['a CIDR bypass entry', { enabled: true, host: 'proxy.lan', nonProxyHosts: 'localhost, 10.0.0.0/8' }, '10.0.0.0/8']
  ])('blocks saving %s', async (_, proxy, message) => {
    const wrapper = await mountTab(geocodingSettings(proxy))

    await save(wrapper)

    expect(mocks.post).not.toHaveBeenCalled()
    expect(mocks.toastAdd).toHaveBeenCalledWith(expect.objectContaining({
      severity: 'error',
      detail: expect.stringContaining(message)
    }))
  })
})
