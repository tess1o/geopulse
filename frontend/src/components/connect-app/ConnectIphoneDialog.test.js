import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ConnectIphoneDialog from './ConnectIphoneDialog.vue'
import { useAuthStore } from '@/stores/auth'

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), delete: vi.fn() }))
const copy = vi.hoisted(() => vi.fn())
vi.mock('@/utils/apiService', () => ({ default: api }))
vi.mock('@/utils/clipboardUtils', () => ({ copyToClipboard: copy }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))

const CODE = 'k3J9xQ2mP7_abc-DEF012345678901234'
const stubs = {
  Button: { props: ['label', 'disabled', 'loading'], template: '<button :disabled="disabled">{{ label }}</button>' },
  Dialog: { props: ['visible'], template: '<div v-if="visible"><slot /></div>' },
  Message: { template: '<div><slot /></div>' },
  InputText: { props: ['modelValue'], emits: ['update:modelValue'], template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />' },
  QrCode: { props: ['text'], template: '<svg :data-text="text" />' }
}

const open = async () => {
  const wrapper = mount(ConnectIphoneDialog, { props: { visible: true }, global: { stubs } })
  await flushPromises()
  return wrapper
}
const serverSays = (status, confirmationNumber = null) => api.get.mockResolvedValue({ status, confirmationNumber })
const poll = async () => {
  await vi.advanceTimersByTimeAsync(1500)
  await flushPromises()
}
const qrText = wrapper => wrapper.find('[data-testid="connect-qr"]').attributes('data-text')

describe('ConnectIphoneDialog', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.clearAllMocks()
    setActivePinia(createPinia())
    useAuthStore().user = { email: 'anna@example.com' }
    api.post.mockResolvedValue({ id: 'r1', code: CODE, publicBaseUrl: 'https://geo.example.com' })
    api.delete.mockResolvedValue('')
    serverSays('WAITING')
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('goes from the QR code over the number and Allow to signed in', async () => {
    const wrapper = await open()
    expect(qrText(wrapper)).toBe(`https://geo.example.com/connect-ios#${CODE}`)

    serverSays('CLAIMED', '482913')
    await poll()
    expect(wrapper.find('[data-testid="confirmation-number"]').text()).toBe('482 913')
    expect(wrapper.find('[data-testid="connect-qr"]').exists()).toBe(false)

    serverSays('APPROVED', '482913')
    await wrapper.find('[data-testid="allow"]').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenLastCalledWith('/auth/app-connections/r1/approval', {}, { redirectOnServerError: false })

    serverSays('COMPLETED', '482913')
    await poll()
    expect(wrapper.find('[data-testid="connected"]').text()).toContain('Signed in as anna@example.com. Finish in GeoPulse.')
    const calls = api.get.mock.calls.length
    await poll()
    expect(api.get.mock.calls.length, 'polling ends').toBe(calls)

    await wrapper.setProps({ visible: false })
    expect(api.delete).not.toHaveBeenCalled()
  })

  it('denies the phone and offers a new code', async () => {
    const wrapper = await open()
    serverSays('CLAIMED', '482913')
    await poll()

    await wrapper.find('[data-testid="deny"]').trigger('click')
    await flushPromises()

    expect(api.delete).toHaveBeenCalledWith('/auth/app-connections/r1')
    expect(wrapper.text()).toContain('The connection was denied.')
    api.post.mockResolvedValue({ id: 'r2', code: `${CODE}2` })
    await wrapper.find('[data-testid="new-code"]').trigger('click')
    await flushPromises()
    expect(qrText(wrapper)).toContain(`#${CODE}2`)
  })

  it('never replaces an expired code by itself', async () => {
    const wrapper = await open()
    serverSays('EXPIRED')
    await poll()
    await poll()

    expect(wrapper.text()).toContain('has expired')
    expect(api.post).toHaveBeenCalledTimes(1)
  })

  it('closing ends an unused code', async () => {
    const wrapper = await open()

    await wrapper.setProps({ visible: false })
    await poll()

    expect(api.delete).toHaveBeenCalledWith('/auth/app-connections/r1')
    expect(api.get).not.toHaveBeenCalled()
  })

  it('uses the edited address, and warns about one the phone cannot reach or that is not encrypted', async () => {
    const wrapper = await open()
    const address = wrapper.find('#connect-address')

    await address.setValue('http://localhost:5555')
    expect(wrapper.find('[data-testid="loopback-warning"]').exists()).toBe(true)
    await address.setValue('http://192.168.1.5:5555/')
    expect(wrapper.find('[data-testid="loopback-warning"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="http-warning"]').exists()).toBe(true)
    expect(qrText(wrapper)).toBe(`http://192.168.1.5:5555/connect-ios#${CODE}`)
    await address.setValue('not an address')
    expect(wrapper.find('[data-testid="connect-qr"]').exists()).toBe(false)
  })

  it('shows why no code could be made and tries again', async () => {
    api.post.mockRejectedValueOnce({ response: { status: 500, data: { detail: 'The database is away' } } })
    const wrapper = await open()
    expect(wrapper.text()).toContain('The database is away')

    await wrapper.findAll('button').find(button => button.text() === 'Try again').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-testid="connect-qr"]').exists()).toBe(true)
  })

  it('opens the app directly in the iPhone browser, without a code', async () => {
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X)' })
    const wrapper = await open()

    expect(wrapper.find('[data-testid="open-app"]').attributes('href'))
      .toBe(`geopulse://connect?server=${encodeURIComponent(window.location.origin)}`)
    expect(api.post).not.toHaveBeenCalled()
  })
})
