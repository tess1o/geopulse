import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import PrimeVue from 'primevue/config'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import { imageService } from '@/utils/imageService'
import { useTimezone } from '@/composables/useTimezone'
import { useHighlightStore } from '@/stores/highlight'
import SearchPage from './SearchPage.vue'

const setView = vi.hoisted(() => vi.fn())
const zoomToData = vi.hoisted(() => vi.fn())
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), post: vi.fn() } }))
vi.mock('@/utils/imageService', () => ({ imageService: { loadAuthenticatedImage: vi.fn(), revokeBlobUrl: vi.fn() } }))
vi.mock('@/stores/timeline', () => ({ useTimelineStore: () => { throw new Error('Search must not use the timeline store') } }))
vi.mock('@/components/maps/TimelineMap.vue', () => ({ default: { name: 'TimelineMap', template: '<div />' } }))

const first = {
  date: '2026-03-08', startUtc: '2026-03-08T05:00:00Z', endUtc: '2026-03-09T04:00:00Z',
  counts: { stays: 1, trips: 1, notes: 1 }, hasMore: { STAY: true },
  evidence: [
    { kind: 'STAY', id: 1, matched: ['places'], title: 'Museum', startUtc: '2026-03-08T12:00:00Z', endUtc: '2026-03-08T13:00:00Z' },
    { kind: 'TRIP', id: 2, matched: ['trip'], title: 'WALK', startUtc: '2026-03-08T13:00:00Z', endUtc: '2026-03-08T14:00:00Z' },
    { kind: 'NOTE', id: 3, matched: ['hasNote'], title: 'Lunch', snippet: 'Best noodles', startUtc: '2026-03-08T14:30:00Z', latitude: 40, longitude: -73 },
    { kind: 'LABEL', id: 4, matched: ['labelIds'], title: 'Holiday' },
    { kind: 'WEATHER', id: 5, matched: ['weather'], metrics: { weatherCode: 61, temperatureC: 10 } }
  ]
}

const response = (days, extra) => ({ days, timezone: 'America/New_York', complete: true, sourceStatus: { weather: 'OK' }, ...extra })
let capabilities

async function render(q, stubs = {}, extraQuery = {}) {
  const pinia = createPinia()
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/app/search', component: SearchPage }, { path: '/app/timeline', component: {} }]
  })
  await router.push({ path: '/app/search', query: { ...(q === undefined ? {} : { q }), ...extraQuery } })
  const wrapper = mount(SearchPage, {
    global: {
      plugins: [router, pinia, PrimeVue],
      stubs: {
        TimelineSplitLayout: {
          template: '<div><slot name="side" /><slot name="map" /></div>'
        },
        TimelineMap: {
          name: 'TimelineMap',
          props: ['timelineData', 'pathData', 'dayRange', 'photos', 'showPhotos', 'showImmichByDefault', 'cameraItems', 'emphasizedDay'],
          emits: ['timeline-marker-click', 'immich-visibility-change'],
          setup: (_, { expose }) => { expose({ map: {}, setView, zoomToData }) },
          template: '<div />'
        },
        SearchFilterDialog: true,
        PhotoViewerDialog: true,
        NotesViewerDialog: true,
        ...stubs
      }
    }
  })
  await flushPromises()
  return { wrapper, router, highlight: useHighlightStore(pinia) }
}

describe('timeline search page', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    window.localStorage.clear()
    capabilities = { weather: true, photos: false, photoTextSearch: false }
    useTimezone().setTimezone('America/New_York')
    useTimezone().setTimeFormat('12h')
    apiService.get.mockImplementation(async (path, range) => {
      if (path === '/timeline/search/capabilities') return capabilities
      if (path === '/timeline') return { stays: [{ id: 1, timestamp: range.from }, { id: 8, timestamp: range.to }], trips: [{ id: 2, timestamp: range.from }] }
      if (path === '/gps/points/path') return { points: [{ id: 1, timestamp: range.from }, { id: 2, timestamp: range.to }] }
      if (path === '/notes/search') return { notes: [] }
      throw new Error(`Unexpected request: ${path}`)
    })
  })

  const button = (wrapper, label) => wrapper.findAll('button').find(candidate => candidate.text() === label)
  const queryOf = router => JSON.parse(router.currentRoute.value.query.q)
  const editor = wrapper => wrapper.getComponent({ name: 'SearchFilterDialog' })

  it.each([
    [false, false, 'Connect Immich to search for photos.'],
    [true, false, 'Smart search is unavailable on your Immich server.'],
    [true, true, '']
  ])('offers one photo filter that knows what Immich can do (%s, %s)', async (photos, photoTextSearch, reason) => {
    capabilities = { weather: true, photos, photoTextSearch }
    apiService.post.mockResolvedValue(response([]))
    const { wrapper, router } = await render()
    // Someone without Immich is told when they ask for photos, not on every visit.
    expect(wrapper.text()).not.toContain('Immich')
    await button(wrapper, 'Photos').trigger('click')
    expect(editor(wrapper).props()).toMatchObject({ kind: 'photos', photosAvailable: photos, photoTextAvailable: photoTextSearch, photoProblem: reason })
    editor(wrapper).vm.$emit('apply', { photos: { hasPhotos: true } })
    await flushPromises()
    expect(queryOf(router)).toEqual({ version: 1, photos: { hasPhotos: true } })
    expect(wrapper.text().includes('Connect Immich')).toBe(!photos)
    expect(wrapper.text()).not.toContain('Smart search is unavailable')
    wrapper.unmount()
  })

  it('loads thumbnails through the authenticated proxy and opens the photo viewer', async () => {
    imageService.loadAuthenticatedImage.mockResolvedValue('blob:thumbnail')
    apiService.post.mockResolvedValue(response([{ ...first, counts: { ...first.counts, photos: 1 },
      evidence: [...first.evidence, { kind: 'PHOTO', assetId: 'photo-1', matched: ['photos'], title: 'Picnic.jpg' }]
    }], { approximate: true }))
    const { wrapper } = await render()
    expect(wrapper.text()).toContain('Best photo matches')
    expect(wrapper.get('[aria-label="Picnic.jpg, Matched"] img').attributes('src')).toBe('blob:thumbnail')
    expect(imageService.loadAuthenticatedImage).toHaveBeenCalledWith('/integrations/immich/photos/photo-1/thumbnail')
    await wrapper.get('[aria-label="Picnic.jpg, Matched"]').trigger('click')
    expect(wrapper.getComponent({ name: 'PhotoViewerDialog' }).props('photos')[0].previewUrl)
      .toBe('/integrations/immich/photos/photo-1/preview')
    wrapper.unmount()
    expect(imageService.revokeBlobUrl).toHaveBeenCalledWith('blob:thumbnail')
  })

  it('loads the photo when the viewer opens on a day with one photo', async () => {
    window.matchMedia = vi.fn(() => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
    imageService.loadAuthenticatedImage.mockResolvedValue('blob:image')
    apiService.post.mockResolvedValue(response([{ ...first, counts: { ...first.counts, photos: 1 },
      evidence: [...first.evidence, { kind: 'PHOTO', assetId: 'photo-1', matched: [], title: 'Picnic.jpg' }]
    }]))
    const { wrapper } = await render(undefined, {
      PhotoViewerDialog: false,
      Dialog: { props: ['visible'], template: '<div v-if="visible"><slot /></div>' }
    })
    await wrapper.get('[aria-label="Picnic.jpg"]').trigger('click')
    await flushPromises()
    expect(imageService.loadAuthenticatedImage).toHaveBeenCalledWith('/integrations/immich/photos/photo-1/preview', expect.anything())
    wrapper.unmount()
  })

  it.each([
    [{ weatherCode: 1, temperatureC: 20 }, 'Sunny'],
    [{ weatherCode: 2, temperatureC: 20 }, 'Partly cloudy'],
    [{ weatherCode: 3, rain: 1.2, temperatureC: 20 }, 'Rain'],
    [{ weatherCode: 3, snowfall: 0.4, temperatureC: -2 }, 'Snow'],
    [{ weatherCode: 45, temperatureC: 5 }, 'Fog']
  ])('names the weather %j the way search counts it (%s)', async (metrics, condition) => {
    apiService.post.mockResolvedValue(response([{ ...first, evidence: [{ kind: 'WEATHER', matched: [], metrics }] }]))
    const { wrapper } = await render()
    expect(wrapper.get('.search-day-weather').text()).toContain(condition)
    wrapper.unmount()
  })

  it.each([
    ['RAIN', 'Rain'],
    ['SNOW', 'Snow'],
    ['SUNNY', 'Sunny']
  ])('names a matched weather sample by the condition it was counted for (%s)', async (condition, label) => {
    const metrics = { weatherCode: 1, rain: 1, snowfall: 0.5, temperatureC: 1 }
    apiService.post.mockResolvedValue(response([{ ...first,
      evidence: [{ kind: 'WEATHER', title: condition, matched: ['weather'], metrics }] }]))
    const { wrapper } = await render()
    expect(wrapper.get('.search-day-weather').text()).toContain(label)
    wrapper.unmount()
  })

  it('separates matched evidence from the rest of the day and shows weather as a summary', async () => {
    apiService.post.mockResolvedValue(response([{ ...first, hasMore: { STAY: true, WEATHER: true, PHOTO: true },
      evidence: [
        first.evidence[0],
        { kind: 'STAY', id: 9, matched: [], title: 'Home', startUtc: '2026-03-08T15:00:00Z', endUtc: '2026-03-08T16:00:00Z' },
        { kind: 'WEATHER', matched: [], metrics: { weatherCode: 71, temperatureC: -3 } }
      ]
    }]))
    const { wrapper } = await render('{"version":1,"text":"Museum"}')
    const matched = wrapper.get('.search-day-evidence--matched')
    const other = wrapper.get('.search-day-evidence--other')
    expect(matched.text()).toContain('Museum')
    expect(matched.text()).not.toContain('Home')
    expect(other.text()).toContain('Home')
    expect(wrapper.text()).toContain('Also that day')
    expect(wrapper.findAll('.search-evidence').map(item => item.text()).join()).not.toContain('Snow')
    expect(wrapper.get('.search-day-weather').text()).toContain('Snow')
    expect(wrapper.text()).not.toContain('More on this day')
    wrapper.unmount()
  })

  it('shows active filters with the same wording as the launcher rows', async () => {
    apiService.post.mockResolvedValue(response([]))
    const { wrapper } = await render(JSON.stringify({ version: 1, text: 'Ternopil',
      places: [{ type: 'CITY', name: 'Ternopil', country: 'Ukraine' }], trip: { types: ['WALK'] }, hasNote: true }))
    const labels = wrapper.findAll('.search-filter-chip button').map(button => button.text())
    expect(labels).toEqual(expect.arrayContaining(['Visited: Ternopil, Ukraine', 'Trip: Walk', 'Has a note']))
    // The field already shows the text; a chip would only repeat it.
    expect(labels.join()).not.toContain('Mentions')
    expect(wrapper.get('input').element.value).toBe('Ternopil')
    wrapper.unmount()
  })

  it('adds a typed weather word to the weather conditions already chosen', async () => {
    capabilities = { weather: true, photos: false, photoTextSearch: false }
    apiService.post.mockResolvedValue(response([]))
    const { wrapper, router } = await render('{"version":1,"text":"overcast","weather":{"conditions":["RAIN"],"minTempC":5}}')
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'Weather: Cloudy').trigger('click')
    await flushPromises()
    expect(JSON.parse(router.currentRoute.value.query.q)).toEqual({ version: 1, weather: { conditions: ['RAIN', 'CLOUDY'], minTempC: 5 } })
    wrapper.unmount()
  })

  it('marks matched weather and photos with an icon, not colour alone', async () => {
    imageService.loadAuthenticatedImage.mockResolvedValue('blob:thumbnail')
    apiService.post.mockResolvedValue(response([{ ...first, evidence: [
      { kind: 'WEATHER', title: 'RAIN', matched: ['weather'], metrics: { weatherCode: 61, temperatureC: 10 } },
      { kind: 'PHOTO', assetId: 'photo-1', matched: ['photos'], title: 'Picnic.jpg' },
      { kind: 'PHOTO', assetId: 'photo-2', matched: [], title: 'Other.jpg' }
    ] }]))
    const { wrapper } = await render()
    expect(wrapper.get('.search-day-weather').find('.search-match-mark').exists()).toBe(true)
    expect(wrapper.get('.search-day-weather').text()).toContain('Matched')
    expect(wrapper.get('[aria-label="Picnic.jpg, Matched"]').find('.search-match-mark').exists()).toBe(true)
    expect(wrapper.get('[aria-label="Other.jpg"]').find('.search-match-mark').exists()).toBe(false)
    wrapper.unmount()
  })

  it('keeps the typed text when a filter is applied before pressing Search', async () => {
    apiService.post.mockResolvedValue(response([]))
    const { wrapper, router } = await render()
    await wrapper.get('input').setValue('museum')
    wrapper.findAll('button').find(button => button.text() === 'Weather').trigger('click')
    await flushPromises()
    wrapper.getComponent({ name: 'SearchFilterDialog' }).vm.$emit('apply', { weather: { conditions: ['RAIN'] } })
    await flushPromises()
    expect(JSON.parse(router.currentRoute.value.query.q)).toEqual({ version: 1, text: 'museum', weather: { conditions: ['RAIN'] } })
    expect(wrapper.get('input').element.value).toBe('museum')
    wrapper.unmount()
  })

  it('offers a retry instead of "no matches" when Immich was unavailable', async () => {
    capabilities = { weather: true, photos: true, photoTextSearch: true }
    apiService.post.mockResolvedValueOnce(response([], { sourceStatus: { weather: 'OK', photos: 'UNAVAILABLE' } }))
      .mockResolvedValueOnce(response([first], { sourceStatus: { weather: 'OK', photos: 'OK' } }))
    const { wrapper } = await render('{"version":1,"photos":{"hasPhotos":true}}')
    expect(wrapper.text()).toContain('Immich is currently unavailable.')
    expect(wrapper.text()).not.toContain('No days match these filters.')
    await wrapper.findAll('button').find(button => button.text() === 'Try again').trigger('click')
    await flushPromises()
    expect(apiService.post).toHaveBeenCalledTimes(2)
    expect(apiService.post.mock.calls[1][1]).toEqual(apiService.post.mock.calls[0][1])
    expect(wrapper.text()).toContain('Museum')
    wrapper.unmount()
  })

  it('tells an empty history apart from a search without matches and announces results', async () => {
    apiService.post.mockResolvedValue(response([]))
    const empty = await render()
    expect(empty.wrapper.text()).toContain('There are no days in your timeline yet.')
    empty.wrapper.unmount()
    const filtered = await render('{"version":1,"hasNote":true}')
    expect(filtered.wrapper.text()).toContain('No days match these filters.')
    expect(filtered.wrapper.get('.search-announcement').text()).toBe('No matching days')
    filtered.wrapper.unmount()
    apiService.post.mockResolvedValue(response([first]))
    const found = await render()
    expect(found.wrapper.get('.search-announcement').attributes('aria-live')).toBe('polite')
    expect(found.wrapper.get('.search-announcement').text()).toBe('Recent days, 1 day shown')
    found.wrapper.unmount()
  })

  it('remembers the chosen day in the link and restores it', async () => {
    const older = { ...first, date: '2026-03-07', startUtc: '2026-03-07T05:00:00Z', endUtc: first.startUtc }
    apiService.post.mockResolvedValue(response([first, older]))
    const { wrapper, router } = await render(undefined, {}, { day: '2026-03-07' })
    expect(wrapper.get('button[data-day="2026-03-07"]').attributes('aria-pressed')).toBe('true')
    await wrapper.get('button[data-day="2026-03-08"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.day).toBe('2026-03-08')
    wrapper.unmount()
  })

  it('offers a filter for typed words and replaces the text with it', async () => {
    apiService.post.mockResolvedValue(response([]))
    const { wrapper, router } = await render('{"version":1,"text":"walk","trip":{"types":["CAR"]}}')
    expect(wrapper.text()).toContain('Use a filter instead of “walk”:')
    await wrapper.findAll('button').find(button => button.text() === 'Trip: Walk').trigger('click')
    await flushPromises()
    expect(JSON.parse(router.currentRoute.value.query.q)).toEqual({ version: 1, trip: { types: ['CAR', 'WALK'] } })
    expect(wrapper.text()).not.toContain('Use a filter instead')
    wrapper.unmount()
  })

  it('stops at the photo source limit and only sends the retry cursor on a button click', async () => {
    capabilities = { weather: true, photos: true, photoTextSearch: true }
    apiService.post.mockResolvedValueOnce(response([], {
      sourceStatus: { weather: 'OK', photos: 'SOURCE_LIMIT' }, sourceLimitDay: '2026-03-08',
      retryCursor: 'manual', nextCursor: 'automatic', complete: false
    })).mockResolvedValueOnce(response([first]))
    const { wrapper } = await render('{"version":1,"photos":{"hasPhotos":true}}')
    expect(wrapper.text()).toContain('2026-03-08')
    expect(wrapper.text()).toContain('Narrow the date range')
    expect(apiService.post).toHaveBeenCalledTimes(1)
    expect(wrapper.text()).not.toContain('Load more days')
    await wrapper.findAll('button').find(button => button.text() === 'Retry').trigger('click')
    await flushPromises()
    expect(apiService.post.mock.calls.map(([, body]) => body.cursor)).toEqual([undefined, 'manual'])
    expect(wrapper.text()).toContain('Museum')
    wrapper.unmount()
  })

  it('renders the five kinds of evidence', async () => {
    apiService.post.mockResolvedValue(response([first]))
    const { wrapper } = await render()
    expect(wrapper.text()).toContain('Museum')
    expect(wrapper.text()).toContain('8:00 AM')
    expect(wrapper.text()).toContain('Walk')
    expect(wrapper.text()).toContain('Lunch')
    expect(wrapper.text()).toContain('Best noodles')
    expect(wrapper.text()).toContain('Holiday')
    expect(wrapper.text()).toContain('10°C')
    expect(wrapper.find('.fa-cloud-showers-heavy').exists()).toBe(true)
    wrapper.unmount()
  })

  it('shows a weather DISABLED banner for a saved weather query', async () => {
    apiService.post.mockResolvedValue(response([], { sourceStatus: { weather: 'DISABLED' } }))
    const { wrapper } = await render('{"version":1,"weather":{"conditions":["RAIN"]}}')
    expect(wrapper.text()).toContain('Weather search is disabled')
    expect(apiService.post.mock.calls[0][1].query.weather).toEqual({ conditions: ['RAIN'] })
    wrapper.unmount()
  })

  it('follows incomplete pages with no results until a complete page', async () => {
    apiService.post
      .mockResolvedValueOnce(response([], { complete: false, nextCursor: 'a' }))
      .mockResolvedValueOnce(response([first], { complete: false, nextCursor: 'b' }))
      .mockResolvedValueOnce(response([], { nextCursor: 'c' }))
    const { wrapper } = await render()
    expect(apiService.post.mock.calls.map(([, body]) => body.cursor)).toEqual([undefined, 'a', 'b'])
    expect(wrapper.text()).toContain('Museum')
    wrapper.unmount()
  })

  it('loads only the selected day using its UTC bounds and links to that date', async () => {
    const older = { ...first, date: '2026-03-07', startUtc: '2026-03-07T05:00:00Z', endUtc: first.startUtc }
    apiService.post.mockResolvedValue(response([first, older]))
    const { wrapper, router } = await render(undefined, {}, { day: first.date })
    const periods = path => apiService.get.mock.calls.filter(([url]) => url === path).map(([, params]) => params)
    const range = day => ({ from: day.startUtc, to: day.endUtc })
    expect(periods('/timeline')).toEqual([range(first)])
    expect(periods('/gps/points/path')).toEqual([range(first)])
    const map = wrapper.findComponent({ name: 'TimelineMap' })
    expect(map.props('timelineData').map(item => item.id)).toEqual([1, 2])
    expect(map.props('pathData').points.map(point => point.id)).toEqual([1])
    await wrapper.get('button[data-day="2026-03-07"]').trigger('click')
    await flushPromises()
    expect(periods('/timeline')).toEqual([range(first), range(older)])
    expect(periods('/gps/points/path')).toEqual([range(first), range(older)])
    await wrapper.findAll('button').find(button => button.text() === 'Open in Timeline').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/app/timeline?start=2026-03-07&end=2026-03-07')
    wrapper.unmount()
  })

  it('shows the matches of every day until one is chosen, and again on request', async () => {
    const place = (id, date) => ({ ...first, date, startUtc: `${date}T05:00:00Z`, endUtc: `${date}T23:00:00Z`,
      evidence: [{ kind: 'STAY', id, matched: ['places'], title: 'Львів', startUtc: `${date}T12:00:00Z`, latitude: 49.8, longitude: 24 }] })
    apiService.post.mockResolvedValue(response([place(1, '2026-03-08'), place(20, '2025-08-17')]))
    const { wrapper, router, highlight } = await render('{"version":1,"places":[{"type":"CITY","name":"Львів"}]}')
    const map = () => wrapper.findComponent({ name: 'TimelineMap' })
    expect(map().props('timelineData').map(item => item.id)).toEqual([1, 20])
    expect(apiService.get.mock.calls.some(([path]) => path === '/timeline')).toBe(false)
    expect(wrapper.findAll('[aria-pressed="true"].search-day-date')).toHaveLength(0)

    map().vm.$emit('timeline-marker-click', map().props('timelineData')[0])
    await flushPromises()
    expect(wrapper.get('button[data-day="2026-03-08"]').attributes('aria-pressed')).toBe('true')
    expect(highlight.getCurrentHighlight).toMatchObject({ id: 1, type: 'stay' })
    expect(router.currentRoute.value.query.day).toBe('2026-03-08')

    await wrapper.findAll('button').find(button => button.text() === 'All shown days').trigger('click')
    await flushPromises()
    expect(map().props('timelineData').map(item => item.id)).toEqual([1, 20])
    expect(router.currentRoute.value.query).not.toHaveProperty('day')
    expect(highlight.getCurrentHighlight).toBeNull()
    wrapper.unmount()
  })

  it('gives the map a range of one day, so its path is not coloured as two', async () => {
    apiService.post.mockResolvedValue(response([first]))
    const { wrapper } = await render()
    const range = wrapper.findComponent({ name: 'TimelineMap' }).props('dayRange')
    expect(useTimezone().getDateRangeArray(...range)).toEqual(['2026-03-08'])
    wrapper.unmount()
  })

  it('shows Immich photos of the shown day on the map and keeps them off once switched off', async () => {
    capabilities = { weather: true, photos: true, photoTextSearch: false }
    const older = { ...first, date: '2026-03-07', startUtc: '2026-03-07T05:00:00Z', endUtc: first.startUtc }
    apiService.post.mockResolvedValue(response([first, older]))
    const get = apiService.get.getMockImplementation()
    apiService.get.mockImplementation(async (path, params) => path === '/integrations/immich/photos/search'
      ? { photos: [{ id: 'p1', takenAt: '2026-03-08T12:00:00Z' }, { id: 'p2', takenAt: '2026-03-07T12:00:00Z' }] }
      : get(path, params))
    const { wrapper } = await render(undefined, {}, { day: first.date })
    const map = () => wrapper.findComponent({ name: 'TimelineMap' })
    expect(map().props('showPhotos')).toBe(true)
    expect(map().props('showImmichByDefault')).toBe(true)
    expect(map().props('photos').map(photo => photo.id)).toEqual(['p1'])
    await wrapper.get('button[data-day="2026-03-07"]').trigger('click')
    await flushPromises()
    expect(map().props('photos').map(photo => photo.id)).toEqual(['p2'])
    map().vm.$emit('immich-visibility-change', false)
    await wrapper.get('button[data-day="2026-03-08"]').trigger('click')
    await flushPromises()
    expect(map().props('showImmichByDefault')).toBe(false)
    wrapper.unmount()
  })

  it.each([
    ['Immich is not connected', false, 'false'],
    ['the map is hidden', true, 'true']
  ])('asks Immich for no map photos while %s', async (_, photos, hidden) => {
    window.localStorage.setItem('gp.search.mapHidden', hidden)
    capabilities = { weather: true, photos, photoTextSearch: false }
    apiService.post.mockResolvedValue(response([first]))
    const { wrapper } = await render()
    expect(apiService.get.mock.calls.map(([path]) => path)).not.toContain('/integrations/immich/photos/search')
    wrapper.unmount()
  })

  it('focuses stays, trips and geolocated notes from evidence badges', async () => {
    apiService.post.mockResolvedValue(response([first]))
    const { wrapper, highlight } = await render()
    const badges = wrapper.findAll('button.search-evidence')
    await badges[0].trigger('click')
    expect(highlight.getCurrentHighlight).toMatchObject({ id: 1, type: 'stay' })
    await badges[1].trigger('click')
    expect(highlight.getCurrentHighlight).toMatchObject({ id: 2, type: 'trip' })
    await badges[2].trigger('click')
    await flushPromises()
    expect(setView).toHaveBeenCalledWith([40, -73], 16, { animate: true })
    expect(apiService.get.mock.calls.filter(([path]) => path === '/timeline')).toHaveLength(1)
    wrapper.unmount()
  })

  it('recovers from invalid q with a notice and displays a backend field error', async () => {
    apiService.post.mockResolvedValue(response([])).mockResolvedValueOnce(response([]))
      .mockRejectedValueOnce({ response: { status: 400, data: { detail: 'places.id has an invalid value' } } })
    const { wrapper, router } = await render('bad query')
    expect(wrapper.text()).toContain('The search link is invalid')
    expect(apiService.post.mock.calls[0][1].query).toEqual({ version: 1 })
    await router.push({ query: { q: '{"version":1,"places":[{"type":"FAVORITE","id":1}]}' } })
    await flushPromises()
    expect(wrapper.text()).toContain('places.id has an invalid value')
    await router.back()
    await flushPromises()
    expect(wrapper.text()).toContain('The search link is invalid')
    wrapper.unmount()
  })

  describe('results', () => {
    const at = (date, id, latitude, longitude, matched = []) => ({ date, startUtc: `${date}T05:00:00Z`, endUtc: `${date}T23:00:00Z`,
      counts: { stays: 1, trips: 0, notes: 0 },
      evidence: [{ kind: 'STAY', id, matched, title: `Stay ${id}`, startUtc: `${date}T12:00:00Z`, latitude, longitude }] })
    const recent = [at('2026-12-14', 1, 49.8, 24), at('2026-12-11', 2, 49.9, 24.1), at('2026-11-30', 3, 37.8, -122.4)]
    const map = wrapper => wrapper.findComponent({ name: 'TimelineMap' })
    const heading = wrapper => wrapper.get('.search-results-head').text()

    it('calls an empty query recent days and groups them by month', async () => {
      apiService.post.mockResolvedValue(response(recent))
      const { wrapper } = await render()
      expect(heading(wrapper)).toBe('Recent days3 days shown')
      expect(wrapper.findAll('.search-month').map(month => month.text())).toEqual(['December 2026', 'November 2026'])
      wrapper.unmount()
    })

    it('counts found days only when it has them all', async () => {
      apiService.post.mockResolvedValue(response(recent))
      const all = await render('{"version":1,"text":"Stay"}')
      expect(heading(all.wrapper)).toBe('3 days found')
      all.wrapper.unmount()
      apiService.post.mockResolvedValue(response(recent, { nextCursor: 'more' }))
      const some = await render('{"version":1,"text":"Stay"}')
      expect(heading(some.wrapper)).toBe('Days found3 days shown')
      some.wrapper.unmount()
    })

    it('opens the map on the newest day and fits the others on request', async () => {
      apiService.post.mockResolvedValue(response(recent))
      const { wrapper } = await render()
      expect(map(wrapper).props('cameraItems').map(item => item.id)).toEqual([1])
      expect(map(wrapper).props('timelineData')).toHaveLength(3)
      expect(wrapper.get('.search-map-toolbar').text()).toContain('Centered on Mon, Dec 14')
      await button(wrapper, 'Fit all shown days').trigger('click')
      expect(zoomToData).toHaveBeenCalledTimes(1)
      expect(wrapper.find('.search-map-toolbar').exists()).toBe(false)
      wrapper.unmount()
    })

    it('frames everything a search found and keeps the camera while more days load', async () => {
      const found = [at('2026-12-14', 1, 49.8, 24, ['text']), at('2026-11-30', 3, 37.8, -122.4, ['text'])]
      apiService.post.mockResolvedValueOnce(response(found, { nextCursor: 'more' }))
        .mockResolvedValueOnce(response([at('2026-10-01', 4, 10, 10, ['text'])]))
      const { wrapper } = await render('{"version":1,"text":"Stay"}')
      expect(map(wrapper).props('cameraItems').map(item => item.id)).toEqual([1, 3])
      expect(wrapper.find('.search-map-toolbar').exists()).toBe(false)
      await button(wrapper, 'Load more days').trigger('click')
      await flushPromises()
      expect(map(wrapper).props('timelineData')).toHaveLength(3)
      expect(map(wrapper).props('cameraItems').map(item => item.id)).toEqual([1, 3])
      wrapper.unmount()
    })

    it('marks the places of the day under the pointer once it rests there', async () => {
      apiService.post.mockResolvedValue(response(recent))
      const { wrapper } = await render()
      vi.useFakeTimers()
      const cards = wrapper.findAll('.search-day')
      await cards[0].trigger('mouseenter')
      await cards[0].trigger('mouseleave')
      await cards[1].trigger('mouseenter')
      await vi.advanceTimersByTimeAsync(130)
      expect(map(wrapper).props('emphasizedDay')).toBe('2026-12-11')
      await cards[1].trigger('mouseleave')
      await vi.advanceTimersByTimeAsync(130)
      expect(map(wrapper).props('emphasizedDay')).toBeNull()
      vi.useRealTimers()
      wrapper.unmount()
    })

    it('hides the map until asked for it again, also on the next visit', async () => {
      apiService.post.mockResolvedValue(response(recent))
      const { wrapper } = await render()
      await button(wrapper, 'Hide map').trigger('click')
      expect(map(wrapper).exists()).toBe(false)
      wrapper.unmount()
      const next = await render()
      expect(map(next.wrapper).exists()).toBe(false)
      await next.wrapper.get('button[data-day="2026-12-14"]').trigger('click')
      expect(map(next.wrapper).exists()).toBe(false)
      expect(apiService.get.mock.calls.some(([path]) => path === '/gps/points/path')).toBe(false)
      await next.wrapper.findAll('.search-day-link').find(link => link.text() === 'Show on map').trigger('click')
      await flushPromises()
      expect(map(next.wrapper).props('dayRange')[0]).toBe('2026-12-14T05:00:00Z')
      next.wrapper.unmount()
    })

    it('opens a day in the Timeline from its card', async () => {
      apiService.post.mockResolvedValue(response(recent))
      const { wrapper, router } = await render()
      await wrapper.get('button[data-day="2026-12-11"]').trigger('click')
      await wrapper.get('.search-day--selected .search-day-timeline').trigger('click')
      await flushPromises()
      expect(router.currentRoute.value.fullPath).toBe('/app/timeline?start=2026-12-11&end=2026-12-11')
      wrapper.unmount()
    })
  })

  describe('query controls', () => {
    beforeEach(() => { apiService.post.mockResolvedValue(response([])) })

    it('lights up Search only while the typed text is not the applied one', async () => {
      const { wrapper, router } = await render('{"version":1,"text":"museum"}')
      const submit = wrapper.get('button[aria-label="Search"]')
      expect(submit.element.disabled).toBe(true)
      await wrapper.get('input').setValue('museums')
      expect(submit.element.disabled).toBe(false)
      expect(submit.classes()).toContain('search-submit--ready')
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(queryOf(router).text).toBe('museums')
      expect(submit.element.disabled).toBe(true)
      wrapper.unmount()
    })

    it('clears the text without the filters and the filters without the text', async () => {
      const q = '{"version":1,"text":"museum","hasNote":true,"weather":{"conditions":["RAIN"]}}'
      const text = await render(q)
      await text.wrapper.get('button[aria-label="Clear text"]').trigger('click')
      await flushPromises()
      expect(queryOf(text.router)).toEqual({ version: 1, hasNote: true, weather: { conditions: ['RAIN'] } })
      text.wrapper.unmount()
      const filters = await render(q)
      await button(filters.wrapper, 'Clear filters').trigger('click')
      await flushPromises()
      expect(queryOf(filters.router)).toEqual({ version: 1, text: 'museum' })
      expect(button(filters.wrapper, 'Clear filters')).toBeUndefined()
      filters.wrapper.unmount()
    })

    describe('suggestions', () => {
      const lviv = { type: 'city', name: 'Львів', displayName: 'Львів, Україна', country: 'Україна', visitCount: 29 }
      const station = { type: 'place', category: 'favorite', id: 12, name: 'Вокзал Львів', country: 'Україна', visitCount: 1 }
      const cityFilter = { type: 'CITY', name: 'Львів', country: 'Україна' }
      let mentioned
      let wrapper
      let router
      let input

      const open = async (q) => {
        ({ wrapper, router } = await render(q))
        document.body.appendChild(wrapper.element)
        input = wrapper.get('input')
        input.element.focus()
        vi.useFakeTimers()
      }
      const type = async (value) => {
        await input.setValue(value)
        await vi.advanceTimersByTimeAsync(260)
        await flushPromises()
      }
      const rows = () => wrapper.findAll('.p-autocomplete-option')
      const row = label => rows().find(item => item.text().startsWith(label))
      const settle = async () => {
        await flushPromises()
        await vi.advanceTimersByTimeAsync(300)
        await flushPromises()
      }

      beforeEach(() => {
        mentioned = true
        const get = apiService.get.getMockImplementation()
        apiService.get.mockImplementation(async (path, params) => {
          if (path === '/timeline/search/text-match') return { matches: mentioned }
          if (path === '/location-analytics/search') return [lviv, station]
          if (path === '/timeline-labels') return []
          if (path === '/weather/status') return { enabled: true }
          return get(path, params)
        })
      })
      afterEach(() => {
        vi.useRealTimers()
        wrapper.unmount()
      })

      it('suggests filters for the typed text, and no pages to leave for', async () => {
        await open()
        await type('Львів')
        expect(rows().map(item => item.text())).toEqual([
          expect.stringContaining('Mentions: “Львів”'), expect.stringContaining('Visited: Львів, Україна'),
          expect.stringContaining('Visited: Вокзал Львів')
        ])
        expect(wrapper.text()).not.toContain('Go to')
      })

      it('replaces the text with the chosen filter and keeps the other filters', async () => {
        await open('{"version":1,"hasNote":true}')
        await type('Львів')
        await row('Visited: Львів, Україна').trigger('click')
        await settle()
        expect(queryOf(router)).toEqual({ version: 1, places: [cityFilter], hasNote: true })
        expect(input.element.value).toBe('')
        expect(document.activeElement).toBe(input.element)
        expect(input.attributes('aria-expanded')).toBe('false')
      })

      it('adds a place to the places already chosen, once', async () => {
        await open(JSON.stringify({ version: 1, places: [cityFilter], stay: { minDurationSeconds: 600 } }))
        await type('Львів')
        await row('Visited: Вокзал Львів').trigger('click')
        await settle()
        const both = { version: 1, places: [cityFilter, { type: 'FAVORITE', id: 12, name: 'Вокзал Львів' }], stay: { minDurationSeconds: 600 } }
        expect(queryOf(router)).toEqual(both)
        await type('Львів')
        await row('Visited: Львів, Україна').trigger('click')
        await settle()
        expect(queryOf(router)).toEqual(both)
        expect(input.element.value).toBe('')
      })

      it('searches the text itself from the first row and leaves it in the field', async () => {
        await open()
        await type('Львів')
        await input.trigger('keydown', { key: 'Enter', code: 'Enter' })
        await settle()
        expect(queryOf(router)).toEqual({ version: 1, text: 'Львів' })
        expect(input.element.value).toBe('Львів')
        expect(input.attributes('aria-expanded')).toBe('false')
      })

      it('does not open suggestions over the results of a search already sent', async () => {
        await open()
        await input.setValue('Львів')
        await input.trigger('keydown', { key: 'Enter', code: 'Enter' })
        await wrapper.get('form').trigger('submit')
        await settle()
        expect(queryOf(router)).toEqual({ version: 1, text: 'Львів' })
        expect(input.attributes('aria-expanded')).toBe('false')
      })

      it('says so when no day mentions the text and nothing else fits', async () => {
        mentioned = false
        await open()
        await type('Qwerty')
        expect(rows()).toHaveLength(0)
        expect(wrapper.text()).toContain('No day mentions “Qwerty”')
      })
    })

    it('opens an editor at its button and gives focus back after applying', async () => {
      const { wrapper } = await render()
      document.body.appendChild(wrapper.element)
      const weather = wrapper.get('[data-filter="weather"]')
      await weather.trigger('click')
      expect(weather.attributes('aria-expanded')).toBe('true')
      expect(editor(wrapper).props('anchor')).toBe(weather.element)
      editor(wrapper).vm.$emit('apply', { weather: { conditions: ['RAIN'] } })
      await flushPromises()
      expect(wrapper.findComponent({ name: 'SearchFilterDialog' }).exists()).toBe(false)
      expect(document.activeElement).toBe(wrapper.get('[data-filter="weather"]').element)
      expect(document.activeElement.textContent).toContain('Weather: Rain')
      wrapper.unmount()
    })

    describe('with the real popover', () => {
      let wrapper
      const settle = async () => {
        await flushPromises()
        await new Promise(resolve => setTimeout(resolve, 50))
      }
      const popover = () => document.querySelector('.p-popover:not(.p-anchored-overlay-leave-active)')
      const expanded = kind => wrapper.get(`[data-filter="${kind}"]`).attributes('aria-expanded')
      const open = async (kind) => {
        wrapper.get(`[data-filter="${kind}"]`).element.click()
        await settle()
      }

      beforeEach(async () => {
        vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
        ;({ wrapper } = await render(undefined, { SearchFilterDialog: false, transition: false }))
        document.body.appendChild(wrapper.element)
      })
      afterEach(() => {
        wrapper.unmount()
        vi.unstubAllGlobals()
      })

      // PrimeVue places, raises and focuses the popover when it opens; one that is created open gets none of that
      // and ends up invisible at the end of the page.
      it.each(['dates', 'place', 'trip', 'weather', 'photos', 'label', 'note'])('places the %s editor at its button', async (kind) => {
        await open(kind)
        expect(popover().style.position).toBe('absolute')
        expect(popover().style.insetInlineStart).not.toBe('')
        expect(Number(popover().style.zIndex)).toBeGreaterThan(1000)
        expect(popover().contains(document.activeElement)).toBe(true)
      })

      it('stays open while choosing from a list inside it', async () => {
        await open('trip')
        document.querySelector('.p-multiselect-dropdown').click()
        await settle()
        document.querySelector('.p-multiselect-option').click()
        await settle()
        expect(expanded('trip')).toBe('true')
        expect(popover().querySelector('.p-multiselect-label').textContent).not.toBe('')
      })

      it.each(['photos', 'weather'])('closes the %s editor on Escape and returns to its button', async (kind) => {
        await open(kind)
        document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', code: 'Escape', bubbles: true }))
        await settle()
        expect(expanded(kind)).toBe('false')
        expect(document.activeElement).toBe(wrapper.get(`[data-filter="${kind}"]`).element)
      })

      it('goes straight from one editor to another and closes on a click elsewhere', async () => {
        await open('weather')
        expect(popover().textContent).toContain('Sunny')
        await open('trip')
        expect(popover().textContent).toContain('Trip types')
        expect(expanded('trip')).toBe('true')
        wrapper.get('.search-results').element.click()
        await settle()
        expect(expanded('trip')).toBe('false')
      })
    })
  })

  describe('on a phone', () => {
    const located = date => ({ date, startUtc: `${date}T05:00:00Z`, endUtc: `${date}T23:00:00Z`, counts: { stays: 1, trips: 0, notes: 1 },
      evidence: [
        { kind: 'STAY', id: 1, matched: [], title: 'Home', startUtc: `${date}T12:00:00Z`, latitude: 49.8, longitude: 24 },
        { kind: 'NOTE', id: 7, matched: [], title: 'Diary', snippet: 'Short', startUtc: `${date}T13:00:00Z` }
      ] })
    const requested = path => apiService.get.mock.calls.filter(([url]) => url === path)
    const map = () => wrapper.findComponent({ name: 'TimelineMap' })
    const view = name => wrapper.get(`[data-view="${name}"]`)
    const sheet = () => wrapper.findComponent({ name: 'SearchFilterSheet' })
    let wrapper
    let router

    const open = async (q) => {
      ({ wrapper, router } = await render(q))
      document.body.appendChild(wrapper.element)
    }
    beforeEach(() => {
      window.matchMedia = vi.fn(() => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
      // Hiding the map is a choice for wide screens.
      window.localStorage.setItem('gp.search.mapHidden', 'true')
      apiService.post.mockResolvedValue(response([located('2026-12-14'), located('2026-12-11')]))
    })
    afterEach(() => {
      wrapper.unmount()
      delete window.matchMedia
    })

    it('opens on the list and loads the map only when asked for it', async () => {
      await open()
      expect(view('list').attributes('aria-pressed')).toBe('true')
      expect(map().exists()).toBe(false)
      await view('map').trigger('click')
      expect(map().props('cameraItems').map(item => item.id)).toEqual([1])
      expect(button(wrapper, 'Hide map')).toBeUndefined()
      await view('list').trigger('click')
      expect(map().exists()).toBe(false)
    })

    it('selects a day in place and offers the way to its map', async () => {
      await open()
      await wrapper.get('button[data-day="2026-12-11"]').trigger('click')
      await flushPromises()
      expect(map().exists()).toBe(false)
      expect(requested('/timeline')).toHaveLength(0)
      await wrapper.findAll('.search-day--selected .search-day-link').find(link => link.text() === 'Show on map').trigger('click')
      await flushPromises()
      expect(requested('/timeline').map(([, params]) => params.from)).toEqual(['2026-12-11T05:00:00Z'])
      expect(map().exists()).toBe(true)
      expect(document.activeElement.classList.contains('search-map')).toBe(true)
    })

    it('goes to the map for a stay, but reads a note without a place where it is', async () => {
      await open()
      const evidence = () => wrapper.findAll('button.search-evidence')
      await evidence()[1].trigger('click')
      await flushPromises()
      expect(map().exists()).toBe(false)
      expect(wrapper.findComponent({ name: 'NotesViewerDialog' }).props('visible')).toBe(true)
      // The result holds only the start of the note.
      expect(requested('/notes/search')).toHaveLength(1)
      await evidence()[0].trigger('click')
      await flushPromises()
      expect(map().exists()).toBe(true)
    })

    it('shows a new search as a list', async () => {
      await open()
      await view('map').trigger('click')
      await router.push({ query: { q: '{"version":1,"hasNote":true}' } })
      await flushPromises()
      expect(view('list').attributes('aria-pressed')).toBe('true')
    })

    it('keeps every filter in one sheet and shows only the active ones on the page', async () => {
      await open('{"version":1,"hasNote":true,"weather":{"conditions":["RAIN"]}}')
      expect(wrapper.get('.search-phone-filters').text()).toBe('Filters · 2')
      expect(wrapper.findAll('.search-filters [data-filter]').map(item => item.text())).toEqual(['Weather: Rain', 'Has a note'])
      await wrapper.get('.search-phone-filters').trigger('click')
      expect(sheet().props('visible')).toBe(true)
      expect(sheet().props('filters').map(({ name, value }) => [name, value])).toEqual([
        ['Dates', undefined], ['Place', undefined], ['Trip', undefined], ['Weather', 'Rain'], ['Photos', undefined],
        ['Label', undefined], ['Note', 'Has a note']
      ])
      sheet().vm.$emit('edit', 'trip')
      await flushPromises()
      expect(editor(wrapper).props()).toMatchObject({ kind: 'trip', anchor: null })
      editor(wrapper).vm.$emit('apply', { trip: { types: ['WALK'] } })
      await flushPromises()
      // Still open, so that several filters can be set in one go.
      expect(sheet().props('visible')).toBe(true)
      expect(queryOf(router).trip).toEqual({ types: ['WALK'] })
      sheet().vm.$emit('clear')
      await flushPromises()
      expect(queryOf(router)).toEqual({ version: 1 })
      expect(wrapper.find('.search-filters').exists()).toBe(false)
    })
  })
})
