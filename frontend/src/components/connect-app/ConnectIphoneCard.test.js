import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ConnectIphoneCard from './ConnectIphoneCard.vue'
import { describeIphoneConnection } from './iphoneConnection'
import { useAuthStore } from '@/stores/auth'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/utils/apiService', () => ({ default: { get } }))

const MINUTE = 60 * 1000
const DAY = 24 * 60 * MINUTE
let nextId = 0
/** A phone's token; its name says nothing. */
const phone = (ago, token = {}) => ({
  name: 'mobile app',
  status: 'ACTIVE',
  appDeviceId: `ios-${nextId++}`,
  lastUsedAt: new Date(Date.now() - ago).toISOString(),
  ...token
})

describe('describeIphoneConnection', () => {
  it.each([
    ['no tokens', [], 'none', 0],
    ['a token no phone uses, whatever its name', [phone(MINUTE, { name: 'GeoPulse iPhone app', appDeviceId: null })], 'none', 0],
    ['a revoked phone', [phone(MINUTE, { status: 'REVOKED' })], 'none', 0],
    ['a phone in contact', [phone(5 * MINUTE)], 'active', 1],
    ['two phones in contact', [phone(5 * MINUTE), phone(MINUTE)], 'active', 2],
    ['two tokens of one phone', [phone(MINUTE, { appDeviceId: 'ios-x' }), phone(5 * MINUTE, { appDeviceId: 'ios-x' })], 'active', 1],
    ['the token of a deleted app next to the phone', [phone(40 * DAY), phone(MINUTE)], 'active', 1],
    ['a silent phone', [phone(3 * DAY)], 'silent', 0]
  ])('%s', (_, tokens, state, phones) => {
    expect(describeIphoneConnection(tokens)).toMatchObject({ state, phones })
  })

  it('reports the newest contact', () => {
    const newest = phone(MINUTE)
    expect(describeIphoneConnection([phone(3 * DAY), newest, phone(5 * MINUTE)]).lastContactAt).toBe(newest.lastUsedAt)
  })
})

describe('ConnectIphoneCard', () => {
  const mounted = []
  const open = async () => {
    const wrapper = mount(ConnectIphoneCard, {
      global: {
        stubs: {
          Card: { template: '<div><slot name="content" /></div>' },
          Button: { props: ['label', 'disabled', 'outlined', 'size'], template: '<button :disabled="disabled">{{ label }}</button>' },
          ConnectIphoneDialog: { name: 'ConnectIphoneDialog', props: ['visible'], emits: ['update:visible'], template: '<div />' },
          RouterLink: { props: ['to'], template: '<a><slot /></a>' }
        }
      }
    })
    mounted.push(wrapper)
    await flushPromises()
    return wrapper
  }
  const button = wrapper => wrapper.find('[data-testid="connect-iphone"]').text()

  beforeEach(() => {
    vi.clearAllMocks()
    setActivePinia(createPinia())
    useAuthStore().user = { email: 'anna@example.com', role: 'USER' }
  })
  afterEach(() => mounted.splice(0).forEach(wrapper => wrapper.unmount()))

  it('invites to connect the first phone', async () => {
    get.mockResolvedValue([])
    const wrapper = await open()

    expect(wrapper.text()).toContain('Connect the app to this account.')
    expect(button(wrapper)).toBe('Connect iPhone')
    expect(get).toHaveBeenCalledWith('/api-tokens', {})
  })

  it('says a phone is connected instead of inviting again', async () => {
    get.mockResolvedValue([phone(5 * MINUTE)])
    const wrapper = await open()

    expect(wrapper.text()).toContain('iPhone connected · last contact 5 min ago')
    expect(wrapper.text()).not.toContain('Connect the app to this account.')
    expect(button(wrapper)).toBe('Connect another iPhone')
  })

  it('warns about a phone that went silent', async () => {
    get.mockResolvedValue([phone(3 * DAY)])
    const wrapper = await open()

    expect(wrapper.find('[data-testid="iphone-status"]').classes()).toContain('connection--silent')
    expect(wrapper.text()).toContain('3 days ago')
  })

  it('shows neither text before it knows', async () => {
    get.mockReturnValue(new Promise(() => {}))
    const wrapper = await open()

    expect(wrapper.text()).not.toContain('Connect the app to this account.')
    expect(wrapper.find('[data-testid="iphone-status"]').exists()).toBe(false)
  })

  it('looks again when the dialog closes and when the page is shown again', async () => {
    get.mockResolvedValue([])
    const wrapper = await open()
    get.mockResolvedValue([phone(2 * MINUTE)])

    await wrapper.find('[data-testid="connect-iphone"]').trigger('click')
    wrapper.findComponent({ name: 'ConnectIphoneDialog' }).vm.$emit('update:visible', false)
    await flushPromises()
    expect(wrapper.text()).toContain('last contact 2 min ago')

    get.mockResolvedValue([phone(MINUTE)])
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(wrapper.text()).toContain('last contact 1 min ago')
  })

  it('still offers to connect when the tokens cannot be loaded', async () => {
    get.mockRejectedValue({ response: { status: 500 } })
    const wrapper = await open()

    expect(button(wrapper)).toBe('Connect iPhone')
    expect(wrapper.text()).toContain('Connect the app to this account.')
  })

  it('asks for nothing in demo mode', async () => {
    useAuthStore().user = { email: 'demo@example.com', role: 'USER', demoMode: true }
    const wrapper = await open()

    expect(get).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="connect-iphone"]').attributes('disabled')).toBeDefined()
  })
})
