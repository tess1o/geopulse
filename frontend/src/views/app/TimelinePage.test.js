import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import { useDateRangeStore } from '@/stores/dateRange'
import { useTimezone } from '@/composables/useTimezone'
import TimelinePage from './TimelinePage.vue'

const { route } = vi.hoisted(() => ({ route: { query: {}, path: '/app/timeline' } }))
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() })
}))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn(), removeGroup: vi.fn() }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), post: vi.fn() } }))
// The map pulls in WebGL and viewer packages jsdom cannot load; the page only passes it props.
vi.mock('@/components/maps/TimelineMap.vue', () => ({ default: { name: 'TimelineMap', template: '<div />' } }))

const timezone = useTimezone()

const stay = (id, timestamp) => ({
  id, type: 'stay', timestamp, stayDuration: 3600, latitude: 49.84, longitude: 24.03, locationName: `Stay ${id}`
})

const routeApi = (handlers) => {
  apiService.get.mockImplementation(async (url, params) => {
    const handler = handlers[url]
    if (typeof handler === 'function') return handler(params)
    if (handler !== undefined) return handler
    return {}
  })
}

const timelineCalls = () => apiService.get.mock.calls.filter(([url]) => url === '/timeline')

const mountPage = () => shallowMount(TimelinePage, {
  global: {
    provide: {
      shareDialogVisible: ref(false),
      timelineReconstructionRequestToken: ref(0)
    },
    stubs: {
      TimelineSplitLayout: {
        props: ['canNavigateNext', 'showDateNavigation', 'dateLabel'],
        template: '<div class="split-stub"><slot name="handle-actions" /><slot name="map" /><slot name="side" /></div>'
      },
      TimelineContainer: {
        name: 'TimelineContainer',
        props: ['timelineData', 'loadError', 'canNavigateNext', 'timelineNoData', 'timelineDataLoading'],
        emits: ['retry'],
        template: '<div class="container-stub" />'
      }
    }
  }
})

const setRange = (startDay, endDay) => {
  const { start, end } = timezone.createDateRangeUtc(startDay, endDay)
  useDateRangeStore().setDateRange([start, end])
}

describe('TimelinePage loading', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    apiService.get.mockReset()
    route.query = {}
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('shows a load error in the list and reloads the same range on retry', async () => {
    let attempts = 0
    routeApi({
      '/timeline/count': { totalItems: 1, stays: 1, trips: 0, dataGaps: 0, limit: 150 },
      '/timeline': () => {
        attempts += 1
        if (attempts === 1) throw new Error('boom')
        return { stays: [stay(1, '2026-12-01T10:00:00Z')], trips: [], dataGaps: [] }
      },
      '/gps/points/path': { points: [] }
    })
    setRange('2026-12-01', '2026-12-01')
    const wrapper = mountPage()
    await flushPromises()

    const container = wrapper.findComponent({ name: 'TimelineContainer' })
    expect(container.props('loadError')).toBeTruthy()

    container.vm.$emit('retry')
    await flushPromises()

    expect(timelineCalls()).toHaveLength(2)
    expect(wrapper.findComponent({ name: 'TimelineContainer' }).props('loadError')).toBeFalsy()
    expect(wrapper.findComponent({ name: 'TimelineContainer' }).props('timelineData')).toHaveLength(1)
    wrapper.unmount()
  })

  it('loads a long range in day windows instead of blocking the page', async () => {
    routeApi({
      // 31 days with 310 items against a limit of 150: about 10 items a day, so 15-day windows.
      '/timeline/count': { totalItems: 310, stays: 200, trips: 110, dataGaps: 0, limit: 150 },
      '/timeline': (params) => ({ stays: [stay(params.from, params.from)], trips: [], dataGaps: [] }),
      '/gps/points/path': { points: [], segments: [] }
    })
    setRange('2026-11-01', '2026-12-01')
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findComponent({ name: 'TimelineLargeDatasetWarning' }).exists()).toBe(false)
    expect(timelineCalls()).toHaveLength(1)
    expect(wrapper.findComponent({ name: 'TimelineContainer' }).props('timelineData')).toHaveLength(1)

    const banner = wrapper.findComponent({ name: 'TimelineProgressiveLoadBanner' })
    expect(banner.exists()).toBe(true)
    banner.vm.$emit('load-more')
    await flushPromises()

    expect(timelineCalls()).toHaveLength(2)
    const [, secondParams] = timelineCalls()[1]
    const [, firstParams] = timelineCalls()[0]
    expect(new Date(secondParams.from).getTime()).toBeGreaterThan(new Date(firstParams.from).getTime())
    expect(wrapper.findComponent({ name: 'TimelineContainer' }).props('timelineData')).toHaveLength(2)
    wrapper.unmount()
  })

  it('does not allow stepping past today', async () => {
    routeApi({
      '/timeline/count': { totalItems: 0, limit: 150 },
      '/timeline': { stays: [], trips: [], dataGaps: [] },
      '/gps/points/path': { points: [] }
    })
    const today = timezone.now().format('YYYY-MM-DD')
    setRange(today, today)
    const wrapper = mountPage()
    await flushPromises()

    expect(wrapper.findComponent({ name: 'TimelineContainer' }).props('canNavigateNext')).toBe(false)
    wrapper.unmount()
  })
})
