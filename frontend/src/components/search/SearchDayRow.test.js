import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useTimezone } from '@/composables/useTimezone'
import SearchDayRow from './SearchDayRow.vue'

vi.mock('@/utils/imageService', () => ({
  imageService: { loadAuthenticatedImage: vi.fn(async () => 'blob:thumbnail'), revokeBlobUrl: vi.fn() }
}))

const stay = (id, title, hour, extra) => ({ kind: 'STAY', id, matched: [], title, latitude: 49.8, longitude: 24,
  startUtc: `2026-12-14T${hour}:00:00Z`, endUtc: `2026-12-14T${hour}:30:00Z`, ...extra })
const photo = (id) => ({ kind: 'PHOTO', assetId: `p${id}`, matched: [], title: `${id}.jpg` })
const render = (evidence, { counts = {}, hasMore = {}, selected = false } = {}) => mount(SearchDayRow, {
  props: { day: { date: '2026-12-14', counts: { stays: 0, trips: 0, notes: 0, ...counts }, hasMore, evidence }, selected }
})
const rows = wrapper => wrapper.findAll('.search-day-evidence li')

describe('search day card', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    useTimezone().setTimezone('UTC')
    useTimezone().setTimeFormat('24h')
  })

  it('names the day with its weekday and says nothing about what the day lacks', () => {
    const wrapper = render([stay(1, 'Home', '12')])
    expect(wrapper.get('time').text()).toMatch(/^Mon, .*2026$/)
    expect(wrapper.text()).not.toMatch(/\b0\b/)
  })

  it('joins repeated visits to one place, each time leading to its own visit', async () => {
    const wrapper = render([stay(1, 'Home', '12'), stay(2, 'Office', '14'), stay(3, 'Home', '20', { latitude: 49.8003 })])
    expect(rows(wrapper)).toHaveLength(2)
    expect(rows(wrapper)[0].text()).toContain('12:00 – 12:30')
    const second = wrapper.get('[aria-label="Home 20:00 – 20:30"]')
    await second.trigger('click')
    expect(wrapper.emitted('focus')[0][0]).toMatchObject({ id: 3 })
    expect(wrapper.emitted('select')).toBeUndefined()
  })

  it('keeps places with the same name apart when they are not the same place', () => {
    expect(rows(render([stay(1, 'Lidl', '12'), stay(2, 'Lidl', '14', { latitude: 49.9 })]))).toHaveLength(2)
    expect(rows(render([stay(1, 'Lidl', '12', { latitude: null }), stay(2, 'Lidl', '14')]))).toHaveLength(2)
  })

  it('shortens a busy day and shows the rest on request', async () => {
    const wrapper = render([1, 2, 3, 4, 5].map(id => stay(id, `Place ${id}`, `1${id}`)), { hasMore: { STAY: true } })
    expect(rows(wrapper)).toHaveLength(4)
    expect(wrapper.text()).not.toContain('More in Timeline')
    const more = wrapper.get('.search-day-link')
    expect(more.text()).toBe('Show 1 more')
    await more.trigger('click')
    expect(rows(wrapper)).toHaveLength(5)
    expect(more.text()).toBe('Show less')
    // The response itself was capped, so the remaining stays are only in the Timeline.
    await wrapper.get('.search-day-timeline').trigger('click')
    expect(wrapper.get('.search-day-timeline').text()).toBe('More in Timeline')
    expect(wrapper.emitted('timeline')).toHaveLength(1)
  })

  it('puts stays before trips and notes and gives trips their distance', () => {
    const wrapper = render([
      { kind: 'NOTE', id: 5, matched: [], title: 'Lunch', startUtc: '2026-12-14T12:00:00Z' },
      { kind: 'TRIP', id: 6, matched: [], title: 'WALK', startUtc: '2026-12-14T11:00:00Z', endUtc: '2026-12-14T11:40:00Z', metrics: { distanceMeters: 2000 } },
      stay(1, 'Home', '12')
    ])
    expect(rows(wrapper).map(row => row.get('strong').text())).toEqual(['Home', 'Walk · 2 km', 'Lunch'])
  })

  it('shows four photos and counts the ones it does not show', async () => {
    const wrapper = render([1, 2, 3, 4, 5, 6].map(photo), { counts: { photos: 9 } })
    const tiles = wrapper.findAll('.search-photo')
    expect(tiles).toHaveLength(4)
    expect(tiles[3].text()).toBe('+5')
    expect(tiles[3].attributes('aria-label')).toBe('4.jpg, 5 more photos')
    await tiles[3].trigger('click')
    const [photos, index] = wrapper.emitted('photo')[0]
    expect(photos).toHaveLength(6)
    expect(index).toBe(3)
  })

  it('shows no photo number when everything is visible or the count is unknown', () => {
    expect(render([photo(1), photo(2)], { counts: { photos: 2 } }).find('.search-photo-more').exists()).toBe(false)
    expect(render([photo(1)], { counts: { photos: null } }).find('.search-photo-more').exists()).toBe(false)
  })

  it('offers the Timeline once the day is selected', () => {
    expect(render([stay(1, 'Home', '12')]).find('.search-day-timeline').exists()).toBe(false)
    expect(render([stay(1, 'Home', '12')], { selected: true }).get('.search-day-timeline').text()).toBe('Open in Timeline')
  })
})
