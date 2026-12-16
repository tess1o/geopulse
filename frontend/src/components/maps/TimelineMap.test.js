import { shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick, markRaw } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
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
