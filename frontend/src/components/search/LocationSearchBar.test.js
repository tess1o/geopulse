import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import PrimeVue from 'primevue/config'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useLocationAnalyticsStore } from '@/stores/locationAnalytics'
import { useTimelineLabelsStore } from '@/stores/timelineLabels'
import { useImmichStore } from '@/stores/immich'
import LocationSearchBar from './LocationSearchBar.vue'

const push = vi.hoisted(() => vi.fn())
const apiGet = vi.hoisted(() => vi.fn())
vi.mock('@/utils/apiService', () => ({ default: { get: apiGet } }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push, getRoutes: () => [] }) }))

const places = [
  { type: 'place', category: 'favorite', id: 12, name: 'Paris Café', visitCount: 10 },
  { type: 'place', category: 'geocoding', id: 18, name: 'Paris Station', visitCount: 8 },
  { type: 'city', name: 'Paris', displayName: 'Paris, France', country: 'France', visitCount: 20 },
  { type: 'country', name: 'France' }
]

const press = (input, code) => input.trigger('keydown', { key: code, code })

describe('global search launcher', () => {
  let wrapper
  let input
  let immich
  let mountBar
  let weatherEnabled

  beforeEach(() => {
    vi.useFakeTimers()
    push.mockClear()
    apiGet.mockReset()
    weatherEnabled = true
    apiGet.mockImplementation(async (path, params) => {
      if (path === '/timeline/search/text-match') return { matches: params.text !== 'QWE' && params.text !== 'walk' }
      if (path === '/weather/status') return { enabled: weatherEnabled }
      throw new Error(`Unexpected request: ${path}`)
    })
    const pinia = createPinia()
    vi.spyOn(useLocationAnalyticsStore(pinia), 'searchLocations').mockImplementation(async text =>
      places.filter(place => place.name.toLowerCase().includes(text.toLowerCase())))
    immich = useImmichStore(pinia)
    vi.spyOn(immich, 'fetchConfig').mockImplementation(async () => immich.config)
    const labels = useTimelineLabelsStore(pinia)
    vi.spyOn(labels, 'fetchTimelineLabels').mockImplementation(async () => {
      labels.timelineLabels = [{ id: 7, name: 'Paris holiday', startTime: '2025-01-01T00:00:00Z' }]
    })
    mountBar = props => mount(LocationSearchBar, { props, attachTo: document.body, global: { plugins: [pinia, PrimeVue] } })
    wrapper = mountBar()
    input = wrapper.get('input')
    input.element.focus()
  })

  afterEach(() => {
    wrapper.unmount()
    vi.useRealTimers()
  })

  async function type(text) {
    await input.setValue(text)
    await vi.advanceTimersByTimeAsync(260)
    await flushPromises()
  }

  function expectSearch(query) {
    expect(push).toHaveBeenCalledTimes(1)
    const [target] = push.mock.calls[0]
    expect(target.path).toBe('/app/search')
    expect(JSON.parse(target.query.q)).toEqual({ version: 1, ...query })
  }

  it('submits free text on Enter without waiting for suggestions', async () => {
    await input.setValue('Paris')
    await press(input, 'Enter')
    expectSearch({ text: 'Paris' })
  })

  const options = () => wrapper.findAll('[role="option"]')
  const option = text => options().find(item => item.text().startsWith(text))
  const highlighted = () => wrapper.find(`[id="${input.attributes('aria-activedescendant')}"]`)

  async function highlight(text) {
    for (let step = 0; step < options().length && !highlighted().text()?.startsWith(text); step++) {
      await press(input, 'ArrowDown')
    }
    expect(highlighted().text()).toContain(text)
  }

  it('groups rows into Find days and Go to, with the text search highlighted', async () => {
    await type('Paris')
    const labels = wrapper.findAll('.search-section-label').map(label => label.text())
    expect(labels).toEqual(['Find days', 'Go to'])
    expect(highlighted().text()).toBe('Mentions: “Paris”')
    await press(input, 'Enter')
    expectSearch({ text: 'Paris' })
  })

  it('tells same-named rows apart by type and names the country once', async () => {
    await type('Paris')
    const types = text => options().filter(item => item.text().startsWith(text)).map(item => item.find('.result-type').text())
    expect(types('Visited: Paris, France')).toEqual(['City'])
    expect(types('Paris, France')).toEqual(['City'])
    expect(types('Paris Café')).toEqual(['Place'])
    expect(option('Paris, France').get('.result-meta').text()).toBe('20 visits')
  })

  it('says it is searching while the rows of the old text are gone', async () => {
    let finish
    vi.spyOn(useLocationAnalyticsStore(), 'searchLocations').mockImplementation(() => new Promise(resolve => { finish = resolve }))
    await type('Paris')
    expect(wrapper.get('.location-search-status').text()).toBe('Searching…')
    finish(places)
    await flushPromises()
    expect(wrapper.find('.location-search-status').exists()).toBe(false)
  })

  it('reopens the closed list on Enter when no day mentions the text', async () => {
    await type('walk')
    await press(input, 'Escape')
    await vi.advanceTimersByTimeAsync(10)
    expect(input.attributes('aria-expanded')).toBe('false')
    await press(input, 'Enter')
    await vi.advanceTimersByTimeAsync(10)
    expect(push).not.toHaveBeenCalled()
    expect(input.attributes('aria-expanded')).toBe('true')
  })

  it('keeps Enter on a highlighted place and only navigates once', async () => {
    await type('Paris')
    await highlight('Paris Café')
    await press(input, 'Enter')
    expect(push.mock.calls).toEqual([['/app/place-details/favorite/12']])
  })

  it('opens city details when a Go to row is clicked', async () => {
    await type('Paris')
    // A press on a row moves focus out of the input before the click, with nothing focusable receiving it.
    await input.trigger('focusout', { relatedTarget: null })
    await vi.advanceTimersByTimeAsync(100)
    expect(input.attributes('aria-expanded')).toBe('true')
    await option('Paris, France').trigger('click')
    expect(push.mock.calls).toEqual([['/app/location-analytics/city/Paris']])
  })

  it('never acts on rows from the previous text while the new lookup runs', async () => {
    await type('Paris')
    const stale = option('Paris, France')
    await input.setValue('Lyon')
    await flushPromises()
    expect(options().some(item => item.text().startsWith('Paris'))).toBe(false)
    await stale.trigger('click')
    expect(push).not.toHaveBeenCalled()
  })

  it('does not reopen the list when a lookup finishes after Tab', async () => {
    let finish
    vi.spyOn(useLocationAnalyticsStore(), 'searchLocations').mockImplementation(() => new Promise(resolve => { finish = resolve }))
    await input.setValue('Paris')
    await vi.advanceTimersByTimeAsync(260)
    await press(input, 'Tab')
    input.element.blur()
    finish(places)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(10)
    expect(input.attributes('aria-expanded')).toBe('false')
  })

  it('starts no lookup when Tab leaves during the typing pause', async () => {
    await input.setValue('Paris')
    await press(input, 'Tab')
    const next = document.createElement('button')
    document.body.appendChild(next)
    next.focus()
    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
    expect(apiGet).not.toHaveBeenCalled()
    expect(input.attributes('aria-expanded')).toBe('false')
    next.remove()
  })

  it('marks its input for autofocus so a dialog focuses it after opening', async () => {
    wrapper.unmount()
    wrapper = mountBar({ inline: true, autofocus: true })
    input = wrapper.get('input')
    await flushPromises()
    expect(input.attributes('autofocus')).toBeDefined()
    expect(document.activeElement).toBe(input.element)
  })

  it('closes on Tab without selecting the highlighted row', async () => {
    await type('Paris')
    await press(input, 'Tab')
    await vi.advanceTimersByTimeAsync(10)
    expect(push).not.toHaveBeenCalled()
    expect(input.attributes('aria-expanded')).toBe('false')
  })

  it.each([
    ['Café', 'Visited: Paris Café', { places: [{ type: 'FAVORITE', id: 12, name: 'Paris Café' }] }],
    ['Station', 'Visited: Paris Station', { places: [{ type: 'GEOCODING', id: 18, name: 'Paris Station' }] }],
    ['Paris', 'Visited: Paris, France', { places: [{ type: 'CITY', name: 'Paris', country: 'France' }] }],
    ['France', 'Visited: France', { places: [{ type: 'COUNTRY', name: 'France' }] }],
    ['holiday', 'Label: Paris holiday', { labelIds: [7] }]
  ])('adds the typed filter from %s → %s', async (text, row, query) => {
    await type(text)
    await option(row).trigger('click')
    expectSearch(query)
  })

  it.each([
    ['walk', 'Trip: Walk', { trip: { types: ['WALK'] } }],
    ['CAR', 'Trip: Car', { trip: { types: ['CAR'] } }],
    ['bus', 'Trip: Public Transportation', { trip: { types: ['PUBLIC_TRANSPORT'] } }],
    ['rain', 'Weather: Rain', { weather: { conditions: ['RAIN'] } }],
    ['snow', 'Weather: Snow', { weather: { conditions: ['SNOW'] } }],
    ['notes', 'Has a note', { hasNote: true }]
  ])('turns the word %s into the filter row %s', async (text, row, query) => {
    await type(text)
    await option(row).trigger('click')
    expectSearch(query)
  })

  it('offers browsing by filters instead of a text search that finds no days', async () => {
    await type('QWE')
    expect(apiGet).toHaveBeenCalledWith('/timeline/search/text-match', { text: 'QWE' }, { redirectOnServerError: false })
    expect(option('Mentions:')).toBeUndefined()
    expect(option('Browse by filters').text()).toContain('No day mentions “QWE”')
    expect(highlighted().text()).toContain('Browse by filters')
    await press(input, 'Enter')
    expect(push).toHaveBeenCalledTimes(1)
    expect(push.mock.calls[0][0]).toEqual({ path: '/app/search', query: { q: '{"version":1}' } })
  })

  it('still offers filters for a word no day mentions', async () => {
    await type('walk')
    expect(option('Mentions:')).toBeUndefined()
    expect(highlighted().text()).toBe('Trip: Walk')
  })

  it('keeps the text search when the check fails', async () => {
    apiGet.mockRejectedValue(new Error('offline'))
    await type('QWE')
    expect(highlighted().text()).toBe('Mentions: “QWE”')
  })

  it('shows results inline below the input in the mobile dialog', async () => {
    wrapper.unmount()
    wrapper = mountBar({ inline: true })
    input = wrapper.get('input')
    input.element.focus()
    await type('Paris')
    expect(wrapper.classes()).toContain('location-search--inline')
    expect(wrapper.findComponent({ name: 'AutoComplete' }).props('scrollHeight')).toBe('min(60dvh, 32rem)')
    expect(option('Mentions:')).toBeDefined()
  })

  it('fits inline results above the on-screen keyboard', async () => {
    const listeners = {}
    window.visualViewport = { height: 500, offsetTop: 0, addEventListener: (type, fn) => { listeners[type] = fn }, removeEventListener: vi.fn() }
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ bottom: 120 })
    wrapper.unmount()
    wrapper = mountBar({ inline: true })
    const autocomplete = () => wrapper.findComponent({ name: 'AutoComplete' })
    await flushPromises()
    expect(autocomplete().props('scrollHeight')).toBe('356px')
    window.visualViewport.height = 260
    listeners.resize()
    await flushPromises()
    expect(autocomplete().props('scrollHeight')).toBe('116px')
    // A very short visible area still keeps two rows.
    window.visualViewport.height = 150
    listeners.resize()
    await flushPromises()
    expect(autocomplete().props('scrollHeight')).toBe('96px')
    delete window.visualViewport
    vi.restoreAllMocks()
  })

  it('offers browsing by filters as soon as the empty field gets focus', async () => {
    input.element.blur()
    await input.trigger('focus')
    await vi.advanceTimersByTimeAsync(10)
    await flushPromises()
    expect(option('Browse by filters')).toBeDefined()
    expect(apiGet).not.toHaveBeenCalled()
  })

  it('skips weather suggestions when weather is disabled on the server', async () => {
    weatherEnabled = false
    await type('rain')
    expect(option('Weather: Rain')).toBeUndefined()
  })

  it('closes only the list on the first Escape and keeps the text', async () => {
    await type('Paris')
    const reachedDialog = vi.fn()
    document.addEventListener('keydown', reachedDialog)
    await press(input, 'Escape')
    await vi.advanceTimersByTimeAsync(10)
    document.removeEventListener('keydown', reachedDialog)
    expect(reachedDialog).not.toHaveBeenCalled()
    expect(input.attributes('aria-expanded')).toBe('false')
    expect(input.element.value).toBe('Paris')
  })

  it('offers the photo filter only when Immich is configured', async () => {
    await type('photo')
    expect(option('With photos')).toBeUndefined()
    immich.config = { enabled: true, serverUrl: 'https://immich.local' }
    await type('photo ')
    expect(option('With photos')).toBeUndefined()
    immich.config = { enabled: true, serverUrl: 'https://immich.local', apiKey: '********' }
    await type('photos')
    await option('With photos').trigger('click')
    expectSearch({ photos: { hasPhotos: true } })
  })
})
