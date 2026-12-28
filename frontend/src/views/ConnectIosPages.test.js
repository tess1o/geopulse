import { flushPromises, mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ConnectIosPage from './ConnectIosPage.vue'
import ConnectIosAuthorizePage from './ConnectIosAuthorizePage.vue'
import { useAuthStore } from '@/stores/auth'

const post = vi.hoisted(() => vi.fn())
const route = vi.hoisted(() => ({ query: {} }))
vi.mock('@/utils/apiService', () => ({ default: { post } }))
vi.mock('vue-router', async (original) => ({ ...(await original()), useRoute: () => route }))

const CODE = 'k3J9xQ2mP7_abc-DEF012345678901234'
const CHALLENGE = 'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM'
const STATE = 'abcdefghijklmnop'
const originalLocation = window.location
const global = { stubs: { Button: { props: ['label', 'disabled', 'loading'], template: '<button :disabled="disabled">{{ label }}</button>' } } }

const locate = (location) => {
  const assign = vi.fn()
  Object.defineProperty(window, 'location', { configurable: true, value: { ...location, assign } })
  return assign
}

afterEach(() => {
  Object.defineProperty(window, 'location', { configurable: true, value: originalLocation })
  vi.restoreAllMocks()
})

describe('ConnectIosPage', () => {
  it('hands the scanned code to the app and removes it from the address', () => {
    locate({ origin: 'https://geo.example.com', pathname: '/connect-ios', hash: `#${CODE}` })
    const replaceState = vi.spyOn(window.history, 'replaceState').mockImplementation(() => {})

    const wrapper = mount(ConnectIosPage, { global })

    const link = new URL(wrapper.find('[data-testid="open-app"]').attributes('href'))
    expect(link.searchParams.get('server')).toBe('https://geo.example.com')
    expect(link.searchParams.get('code')).toBe(CODE)
    expect(replaceState.mock.calls[0][2]).toBe('/connect-ios')
    expect(wrapper.text()).not.toContain(CODE)
  })

  it('draws the link with the real button, whose colors PrimeVue only loads with the component', () => {
    locate({ origin: 'https://geo.example.com', pathname: '/connect-ios', hash: '' })

    const link = mount(ConnectIosPage, { global: { plugins: [PrimeVue] } }).find('[data-testid="open-app"]')

    expect(link.element.tagName).toBe('A')
    expect(link.attributes('data-pc-name')).toBe('button')
    expect(link.attributes('href')).toMatch(/^geopulse:/)
  })

  it('takes the code of a second scan into the page that is still open', async () => {
    locate({ origin: 'https://geo.example.com', pathname: '/connect-ios', hash: `#${CODE}` })
    vi.spyOn(window.history, 'replaceState').mockImplementation(() => {})
    const wrapper = mount(ConnectIosPage, { global })
    const code = () => new URL(wrapper.find('[data-testid="open-app"]').attributes('href')).searchParams.get('code')

    window.location.hash = `#${CODE}2`
    window.dispatchEvent(new Event('hashchange'))
    await flushPromises()

    expect(code()).toBe(`${CODE}2`)
    wrapper.unmount()
  })

  it('still opens the app when the code got lost on the way', () => {
    locate({ origin: 'https://geo.example.com', pathname: '/connect-ios', hash: '' })

    const wrapper = mount(ConnectIosPage, { global })

    expect(wrapper.find('[data-testid="open-app"]').attributes('href'))
      .toBe('geopulse://connect?server=https%3A%2F%2Fgeo.example.com')
  })
})

describe('ConnectIosAuthorizePage', () => {
  let assign

  beforeEach(() => {
    vi.clearAllMocks()
    setActivePinia(createPinia())
    useAuthStore().user = { email: 'anna@example.com' }
    route.query = { code_challenge: CHALLENGE, state: STATE }
    assign = locate({ host: 'geo.example.com' })
  })

  it('makes a code for the app only after Connect', async () => {
    post.mockResolvedValue({ code: CODE })
    const wrapper = mount(ConnectIosAuthorizePage, { global })
    expect(wrapper.text()).toContain('Connect the GeoPulse app to geo.example.com as anna@example.com?')
    expect(post).not.toHaveBeenCalled()

    await wrapper.find('[data-testid="authorize"]').trigger('click')
    await flushPromises()

    expect(post.mock.calls[0].slice(0, 2)).toEqual(['/auth/app-connections/authorizations', { codeChallenge: CHALLENGE }])
    expect(assign).toHaveBeenCalledWith(`geopulse://connect/callback?code=${CODE}&state=${STATE}`)
  })

  it('tells the app when the user cancels', async () => {
    const wrapper = mount(ConnectIosAuthorizePage, { global })

    await wrapper.find('[data-testid="cancel"]').trigger('click')

    expect(assign).toHaveBeenCalledWith(`geopulse://connect/callback?error=access_denied&state=${STATE}`)
    expect(post).not.toHaveBeenCalled()
  })

  it('stays on the page with the reason when the server refuses', async () => {
    post.mockRejectedValue({ response: { status: 403, data: { detail: 'Not allowed' } } })
    const wrapper = mount(ConnectIosAuthorizePage, { global })

    await wrapper.find('[data-testid="authorize"]').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Not allowed')
    expect(assign).not.toHaveBeenCalled()
  })

  it('offers nothing when it was not opened by the app', () => {
    route.query = {}
    const wrapper = mount(ConnectIosAuthorizePage, { global })

    expect(wrapper.text()).toContain('Open this page from the GeoPulse app.')
    expect(wrapper.findAll('button')).toHaveLength(0)
  })
})
