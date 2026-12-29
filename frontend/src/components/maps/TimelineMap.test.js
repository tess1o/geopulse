import { shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick, markRaw } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useDateRangeStore } from '@/stores/dateRange'
import { useHighlightStore } from '@/stores/highlight'
import TimelineMap from './TimelineMap.vue'

vi.mock('primevue/useconfirm', () => ({ useConfirm: () => ({ require: vi.fn() }) }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@/components/maps/dialogs/PanoramaxViewerDialog.vue', () => ({ default: { template: '<div />' } }))

describe('TimelineMap camera ownership', () => {
  let wrapper
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
  })
  afterEach(() => {
    wrapper?.unmount()
    vi.clearAllTimers()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it.each(['trip', 'stay'])('cancels a pending data fit when a %s is selected', async (type) => {
    const fitBounds = vi.fn()
    wrapper = shallowMount(TimelineMap, {
      global: { stubs: { AddFavoriteDialog: true, MapContainer: { name: 'MapContainer', template: '<div />', methods: { fitBounds } } } }
    })
    wrapper.vm.$.setupState.map = markRaw({})
    await wrapper.setProps({ timelineData: [{ type: 'stay', latitude: 50, longitude: 30 }, { type: 'stay', latitude: 51, longitude: 31 }] })
    await nextTick()
    await vi.advanceTimersByTimeAsync(100)
    useHighlightStore().setHighlightedItem({ type, id: 5, latitude: 50, longitude: 30 })
    await nextTick()
    await vi.advanceTimersByTimeAsync(50)
    useHighlightStore().clearAllHighlights()
    await nextTick()
    await vi.advanceTimersByTimeAsync(200)
    expect(fitBounds).not.toHaveBeenCalled()
  })

  it.each([false, true])('fits current data above the phone sheet (collapsed: %s)', async (collapsed) => {
    vi.stubGlobal('matchMedia', () => ({ matches: true }))
    const container = document.createElement('div')
    container.style.setProperty('--timeline-mobile-sheet-height', '300px')
    Object.defineProperty(container, 'clientHeight', { value: 700 })
    const fitBounds = vi.fn()
    wrapper = shallowMount(TimelineMap, {
      global: { stubs: { AddFavoriteDialog: true, MapContainer: { name: 'MapContainer', template: '<div />', methods: { fitBounds, setView: vi.fn() } } } }
    })
    wrapper.vm.$.setupState.map = markRaw({ getContainer: () => container })
    await wrapper.setProps({ timelineData: [{ type: 'stay', latitude: 50, longitude: 30 }] })
    if (!collapsed) await wrapper.setProps({ timelineData: [{ type: 'stay', latitude: 50, longitude: 30 }, { type: 'stay', latitude: 51, longitude: 31 }] })
    await nextTick()
    await vi.advanceTimersByTimeAsync(200)
    expect(fitBounds).toHaveBeenCalledTimes(1)
    expect(fitBounds.mock.calls[0][1]).toMatchObject({ paddingBottomRight: [20, 320], maxZoom: collapsed ? 14 : 16 })
  })

  it('keeps an explicit selection in charge when the map becomes ready', async () => {
    const fitBounds = vi.fn()
    wrapper = shallowMount(TimelineMap, {
      props: { timelineData: [{ type: 'stay', latitude: 50, longitude: 30 }, { type: 'stay', latitude: 51, longitude: 31 }] },
      global: { stubs: { AddFavoriteDialog: true, MapContainer: { name: 'MapContainer', template: '<div />', methods: { fitBounds } } } }
    })
    useHighlightStore().setHighlightedItem({ type: 'stay', id: 5, latitude: 50, longitude: 30 })
    wrapper.findComponent({ name: 'MapContainer' }).vm.$emit('map-ready', { on: vi.fn(), off: vi.fn(), addLayer: vi.fn(), removeLayer: vi.fn(), setView: vi.fn() })
    await nextTick()
    expect(fitBounds).not.toHaveBeenCalled()
  })
})

describe('TimelineMap day preview', () => {
  const mountPreview = (props) => {
    setActivePinia(createPinia())
    return shallowMount(TimelineMap, {
      props: { dayPreview: true, readOnly: true, ...props },
      global: {
        stubs: {
          AddFavoriteDialog: true,
          MapContainer: {
            name: 'MapContainer',
            setup: () => ({ map: markRaw({}) }),
            template: '<div><slot name="controls" :map="map" :is-ready="true" /><slot name="overlays" :map="map" :is-ready="true" /></div>'
          }
        }
      }
    })
  }

  it.each([true, false])('shows the page\'s Immich photos and their control only when allowed (%s)', async (showPhotos) => {
    const photos = [{ id: 'p1', latitude: 50, longitude: 30 }]
    const wrapper = mountPreview({ showPhotos, photos, photosLoading: true })
    const controls = wrapper.findComponent({ name: 'MapControls' })
    expect(controls.props('immichConfigured')).toBe(showPhotos)
    expect(controls.props('immichLoading')).toBe(true)
    const layer = wrapper.findComponent({ name: 'ImmichLayer' })
    expect(layer.exists()).toBe(showPhotos)
    if (showPhotos) {
      expect(layer.props('photos')).toEqual(photos)
      controls.vm.$emit('toggle-immich', true)
      await nextTick()
      expect(layer.props('visible')).toBe(true)
      expect(wrapper.emitted('immich-visibility-change')).toEqual([[true]])
    }
    wrapper.unmount()
  })

  it('ignores the timeline date range when the page gives no day', async () => {
    const wrapper = mountPreview({ dayRange: null })
    useDateRangeStore().setDateRange(['2026-12-01T00:00:00Z', '2026-12-04T23:59:59Z'])
    await nextTick()
    expect(wrapper.findComponent({ name: 'MapControls' }).props('showDayColorsControl')).toBe(false)
    wrapper.unmount()
  })

  describe('camera', () => {
    const item = (id, latitude, longitude) => ({ type: 'stay', id, latitude, longitude, timestamp: '2026-12-14T12:00:00Z', stayDuration: 600 })
    let fitBounds
    let wrapper
    const mountWithData = async (props) => {
      setActivePinia(createPinia())
      fitBounds = vi.fn()
      wrapper = shallowMount(TimelineMap, {
        props: { dayPreview: true, readOnly: true },
        global: { stubs: { AddFavoriteDialog: true, MapContainer: { name: 'MapContainer', template: '<div />', methods: { fitBounds, setView: vi.fn() } } } }
      })
      wrapper.vm.$.setupState.map = markRaw({})
      await wrapper.setProps(props)
      await nextTick()
      await vi.advanceTimersByTimeAsync(250)
    }
    const fitted = () => fitBounds.mock.calls.map(([points]) => points)

    beforeEach(() => { vi.useFakeTimers() })
    afterEach(() => {
      wrapper.unmount()
      vi.useRealTimers()
    })

    it('frames the given items, stays put when more days load, and fits everything on request', async () => {
      const near = [item(1, 49.8, 24), item(2, 49.9, 24.1)]
      await mountWithData({ timelineData: near, cameraItems: near })
      expect(fitted()).toEqual([[[49.8, 24], [49.9, 24.1]]])
      await wrapper.setProps({ timelineData: [...near, item(3, 37.8, -122.4)] })
      await vi.advanceTimersByTimeAsync(250)
      expect(fitted()).toHaveLength(1)
      wrapper.vm.zoomToData()
      expect(fitted()[1]).toContainEqual([37.8, -122.4])
    })
  })

  it('marks the places of one day without choosing it', async () => {
    const wrapper = mountPreview({ emphasizedDay: '2026-12-14' })
    expect(wrapper.findComponent({ name: 'TimelineLayer' }).props('focusedDay')).toBe('2026-12-14')
    wrapper.unmount()
  })
})
