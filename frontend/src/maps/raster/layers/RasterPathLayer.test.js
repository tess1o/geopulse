import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import RasterPathLayer from './RasterPathLayer.vue'

vi.mock('@/utils/mapHelpers', () => ({
  createHighlightedPathStartMarker: () => null,
  createHighlightedPathEndMarker: () => null
}))
vi.mock('@/maps/shared/popups/mountMapPopup', () => ({
  mountMapPopup: () => ({ element: document.createElement('div'), unmount: vi.fn() })
}))

const trip = { id: 7, type: 'trip', timestamp: '2026-01-01T10:00:00Z', tripDuration: 120, latitude: 50, longitude: 30, endLatitude: 51, endLongitude: 31 }
const path = [
  { latitude: 50, longitude: 30, timestamp: '2026-01-01T10:00:00Z' },
  { latitude: 51, longitude: 31, timestamp: '2026-01-01T10:02:00Z' }
]
const mountLayer = (props = {}) => {
  const map = { fitBounds: vi.fn(), on: vi.fn(), off: vi.fn(), latLngToLayerPoint: () => ({ x: 0, y: 0 }) }
  const wrapper = mount(RasterPathLayer, {
    props: { map, highlightedTrip: trip, pathData: [path], showHighlightedTripPopup: false, ...props },
    global: { stubs: { BaseLayer: {
      name: 'BaseLayer', template: '<div />', data: () => ({ isReady: true }),
      methods: { addToLayer() {}, removeFromLayer() {} }
    } } }
  })
  wrapper.findComponent({ name: 'BaseLayer' }).vm.$emit('layer-ready')
  return { wrapper, map }
}

describe('RasterPathLayer selection camera', () => {
  beforeEach(() => setActivePinia(createPinia()))

  it.each([
    [{ focusHighlightedTrip: false }, 1],
    [{ fitHighlightedTrip: false }, 0],
    [{ replayState: { suppressTripPopup: true } }, 0]
  ])('respects camera ownership independently of styling and popups: %j', (props, count) => {
    const { wrapper, map } = mountLayer(props)
    expect(map.fitBounds).toHaveBeenCalledTimes(count)
    wrapper.unmount()
  })

  it('does not refit for cosmetics, but refits after a stay or cleared selection', async () => {
    const { wrapper, map } = mountLayer()
    await wrapper.setProps({ highlightedPathColor: '#00ff00' })
    expect(map.fitBounds).toHaveBeenCalledTimes(1)
    await wrapper.setProps({ highlightedTrip: { id: 3, type: 'stay' } })
    await wrapper.setProps({ highlightedTrip: trip })
    expect(map.fitBounds).toHaveBeenCalledTimes(2)
    await wrapper.setProps({ highlightedTrip: null })
    await wrapper.setProps({ highlightedTrip: trip })
    expect(map.fitBounds).toHaveBeenCalledTimes(3)
    wrapper.unmount()
  })
})
