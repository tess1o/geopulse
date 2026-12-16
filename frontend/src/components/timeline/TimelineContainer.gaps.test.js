import { shallowMount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'
import TimelineContainer from './TimelineContainer.vue'
import { useTimelineStore } from '@/stores/timeline'
import { useTimelineFiltersStore } from '@/stores/timelineFilters'
const { addToast } = vi.hoisted(() => ({ addToast: vi.fn() }))
vi.mock('../dialogs/TripClassificationDialog.vue', () => ({ default: { template: '<div />' } }))
vi.mock('../dialogs/TimelineEventExplanationDialog.vue', () => ({ default: { template: '<div />' } }))
vi.mock('../dialogs/TripStaySplitDialog.vue', () => ({ default: { template: '<div />' } }))
vi.mock('../dialogs/TripMapMatchingDetailsDialog.vue', () => ({ default: { template: '<div />' } }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: addToast }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: { start: '2026-01-01', end: '2026-12-31' } }) }))
const range = ['2026-10-25T00:00:00Z', '2026-10-26T00:00:00Z']
function setup(props = {}, timelineStub = { name: 'Timeline', props: ['value'], template: '<div />' }) {
  const pinia = createPinia()
  vi.spyOn(useTimelineStore(pinia), 'fetchCorrections').mockResolvedValue([])
  const wrapper = shallowMount(TimelineContainer, {
    props: { dateRange: range, showTimelineLabels: false, loadNotes: false, loadImmichPhotos: false, ...props },
    global: { plugins: [pinia], stubs: { Timeline: timelineStub, RouterLink: { name: 'RouterLink', props: ['to'], template: '<a><slot /></a>' }, Button: { template: '<button><slot /></button>' } } }
  })
  return { wrapper, pinia }
}

const gap = (id, extra = {}) => ({ id, type: 'dataGap', timestamp: '2026-01-02T12:00:00Z', startTime: '2026-01-02T12:00:00Z', endTime: '2026-12-30T12:00:00Z', durationSeconds: 31276800, ...extra })
const trip = (id, timestamp = '2026-01-01T12:00:00Z') => ({ id, type: 'trip', timestamp, tripDuration: 3600, movementType: 'UNKNOWN' })
const year = ['2026-01-01T00:00:00Z', '2027-01-01T00:00:00Z']
const shownItems = wrapper => wrapper.findAllComponents({ name: 'Timeline' }).flatMap(component => component.props('value'))

describe('Unknown Activity display', () => {
  it.each([1, 9])('renders every card in a %i-day range', days => {
    const items = Array.from({ length: days }, (_, i) => trip(i, `2026-01-${String(i + 1).padStart(2, '0')}T12:00:00Z`))
    const { wrapper } = setup({ timelineData: items, dateRange: ['2026-01-01T00:00:00Z', `2026-01-${String(days).padStart(2, '0')}T23:59:59Z`] })
    expect(shownItems(wrapper)).toEqual(items)
  })
  it('keeps cards visible when moving between a range and a single day', async () => {
    const items = Array.from({ length: 9 }, (_, i) => trip(i, `2026-01-${String(i + 1).padStart(2, '0')}T12:00:00Z`))
    const { wrapper } = setup({ timelineData: items, dateRange: ['2026-01-01T00:00:00Z', '2026-01-09T23:59:59Z'] })
    await wrapper.setProps({ timelineData: [items[0]], dateRange: ['2026-01-01T00:00:00Z', '2026-01-01T23:59:59Z'] })
    expect(shownItems(wrapper)).toEqual([items[0]])
    await wrapper.setProps({ timelineData: items, dateRange: ['2026-01-01T00:00:00Z', '2026-01-09T23:59:59Z'] })
    expect(shownItems(wrapper)).toEqual(items)
  })
  it.each([
    { timelineData: [] },
    { timelineData: [trip(1)], timelineDataLoading: true },
    { timelineData: [trip(1)], loadError: 'Failed' },
    { timelineData: [trip(1)], timelineNoData: true },
    { timelineData: [gap(1)], showUnknownActivity: false }
  ])('omits the summary row without displayed data: %o', props => {
    const { wrapper } = setup(props)
    expect(wrapper.find('.timeline-toolbar').exists()).toBe(false)
  })
  it('keeps date queries on the Reports link', () => {
    const { wrapper } = setup({ timelineData: Array.from({ length: 51 }, (_, i) => trip(i)), dateRange: ['2026-01-01T00:00:00Z', '2026-01-01T23:59:59Z'] })
    expect(wrapper.findComponent({ name: 'RouterLink' }).props('to')).toEqual({ path: '/app/timeline-reports', query: { start: '2026-01-01', end: '2026-12-31' } })
  })
  it('distinguishes filter emptiness and clears the filter state', async () => {
    const { wrapper, pinia } = setup({ timelineData: [], timelineNoData: true })
    useTimelineFiltersStore(pinia).showTrips = false
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.timeline-filter-empty').text()).toContain('No items match the filters.')
    expect(wrapper.find('.timeline-no-data').exists()).toBe(false)
    await wrapper.find('.timeline-filter-empty button').trigger('click')
    expect(useTimelineFiltersStore(pinia).isActive).toBe(false)
    expect(wrapper.find('.timeline-no-data').exists()).toBe(true)
  })
  it('mounts items beyond the display limit before scrolling, and supports timestamp-only callers', async () => {
    const items = Array.from({ length: 55 }, (_, i) => trip(i, `2026-01-01T12:${String(i).padStart(2, '0')}:00Z`))
    const { wrapper } = setup({ timelineData: items, dateRange: ['2026-01-01T00:00:00Z', '2026-01-01T23:59:59Z'] }, {
      name: 'Timeline', props: ['value'], template: '<div><template v-for="item in value"><slot name="content" :item="item" /></template></div>'
    })
    const scroll = vi.fn()
    HTMLElement.prototype.scrollIntoView = scroll
    expect(wrapper.findAll('.timeline-item-content')).toHaveLength(50)
    expect(await wrapper.vm.scrollToTimelineItem(items[54])).toBe(true)
    expect(wrapper.findAll('.timeline-item-content')).toHaveLength(55)
    expect(scroll).toHaveBeenCalledTimes(1)
    expect(await wrapper.vm.scrollToTimelineItem({ timestamp: items[2].timestamp })).toBe(true)
    expect(await wrapper.vm.scrollToTimelineItem({ type: 'stay', id: 54, timestamp: items[54].timestamp })).toBe(false)
    delete HTMLElement.prototype.scrollIntoView
  })
  it('shows an error instead of no-data and emits retry', async () => {
    const { wrapper } = setup({ timelineNoData: true, loadError: 'Connection failed' })
    expect(wrapper.find('[role="alert"]').text()).toContain('Connection failed')
    expect(wrapper.find('.timeline-no-data').exists()).toBe(false)
    await wrapper.find('[data-testid="timeline-retry"]').trigger('click')
    expect(wrapper.emitted('retry')).toHaveLength(1)
    await wrapper.setProps({ timelineDataLoading: true })
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })
  it('disables next-day navigation when the guard is false', () => {
    const { wrapper } = setup({ dateRange: ['2026-10-25T00:00:00Z', '2026-10-25T23:59:59Z'], canNavigateNext: false })
    expect(wrapper.find('button[aria-label="Next day"]').attributes('disabled')).toBeDefined()
  })
  it('shows gaps by default in shared views', async () => {
    const item = gap(1)
    const { wrapper } = setup({ timelineData: [item], dateRange: year, isPublicView: true, readOnly: true })
    expect(wrapper.findAll('.date-group').length).toBeGreaterThan(300)
    expect(shownItems(wrapper)).toContainEqual(item)
  })
  it('hides gap-only dates in a sparse year while preserving UNKNOWN trips and source data', async () => {
    const data = [trip(1), gap(2), trip(3, '2026-12-31T12:00:00Z')]
    const { wrapper } = setup({ timelineData: data, dateRange: year, showUnknownActivity: false })
    expect(wrapper.findAll('.date-group')).toHaveLength(2)
    expect(shownItems(wrapper)).toEqual([data[0], data[2]])
    expect(wrapper.props('timelineData')).toEqual(data)
    await wrapper.setProps({ showUnknownActivity: true })
    expect(shownItems(wrapper)).toContainEqual(data[1])
  })
  it.each([
    { endTime: '2026-01-02T13:00:00Z', durationSeconds: 3600 },
    { endTime: '2026-01-03T13:00:00Z', durationSeconds: 90000 },
    { ongoing: true }, {}
  ])('explains gap-only selections without date headings: %o', extra => {
    const { wrapper } = setup({ timelineData: [gap(1, extra)], dateRange: year, showUnknownActivity: false })
    expect(wrapper.findAll('.date-group')).toHaveLength(0)
    expect(wrapper.text()).toContain('No recorded stays or trips in this period. Unknown Activity is hidden.')
    const settingsButton = wrapper.find('button[to="/app/profile?tab=timeline&setting=showUnknownActivity"]')
    expect(settingsButton.attributes('as')).toBe('router-link')
    expect(settingsButton.attributes('label')).toBe('Timeline Display settings')
  })
  it('keeps no-data messaging and suppresses hidden-gap messaging while loading', async () => {
    const { wrapper } = setup({ timelineData: [], timelineNoData: true, showUnknownActivity: false })
    expect(wrapper.find('.timeline-no-data').isVisible()).toBe(true)
    expect(wrapper.text()).not.toContain('Unknown Activity is hidden.')
    await wrapper.setProps({ timelineData: [gap(1)], timelineNoData: false, timelineDataLoading: true })
    expect(wrapper.text()).not.toContain('Unknown Activity is hidden.')
  })
  it('keeps stays and trips on a mixed single day', () => {
    const stay = { id: 2, type: 'stay', timestamp: '2026-01-02T15:00:00Z', stayDuration: 3600 }
    const data = [gap(1), trip(3, '2026-01-02T13:00:00Z'), stay]
    const { wrapper } = setup({ timelineData: data, dateRange: ['2026-01-02T00:00:00Z', '2026-01-02T23:59:59Z'], showUnknownActivity: false })
    expect(shownItems(wrapper)).toEqual([data[1], stay])
    expect(wrapper.text()).not.toContain('Unknown Activity is hidden.')
  })
  it('filters before pagination and counts only displayed items', async () => {
    const gaps = Array.from({ length: 60 }, (_, i) => gap(i))
    const trips = Array.from({ length: 55 }, (_, i) => trip(100 + i))
    const { wrapper } = setup({ timelineData: [...gaps, ...trips], dateRange: ['2026-01-01T00:00:00Z', '2026-01-01T23:59:59Z'], showUnknownActivity: false })
    expect(shownItems(wrapper)).toEqual(trips.slice(0, 50))
    expect(wrapper.find('.timeline-warning').text()).toContain('55')
    await wrapper.find('.load-more-button').trigger('click')
    expect(shownItems(wrapper)).toEqual(trips)
    expect(wrapper.find('.timeline-warning').exists()).toBe(false)
  })
})
