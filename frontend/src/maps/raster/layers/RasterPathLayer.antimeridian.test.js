import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import L from 'leaflet'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { layers } = vi.hoisted(() => ({ layers: [] }))
vi.mock('@/components/maps/layers/BaseLayer.vue', async () => {
  const { defineComponent, h, onMounted } = await import('vue')
  return { default: defineComponent({
    emits: ['layer-ready'],
    setup(_, { emit, expose }) {
      expose({
        isReady: true,
        addToLayer: layer => layers.push(layer),
        removeFromLayer: layer => { const index = layers.indexOf(layer); if (index >= 0) layers.splice(index, 1) }
      })
      onMounted(() => emit('layer-ready'))
      return () => h('div')
    }
  }) }
})
vi.mock('@/utils/mapHelpers', async () => {
  const { default: L } = await import('leaflet')
  return {
    createHighlightedPathStartMarker: (latitude, longitude) => L.marker([latitude, longitude]),
    createHighlightedPathEndMarker: (latitude, longitude) => L.marker([latitude, longitude])
  }
})
vi.mock('@/maps/shared/popups/mountMapPopup', () => ({
  mountMapPopup: () => ({ element: document.createElement('div'), unmount: vi.fn() })
}))

import RasterPathLayer from './RasterPathLayer.vue'

describe('raster highlighted trip world copy', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    layers.length = 0
  })

  it.each([null, { slow: '#111', medium: '#222', fast: '#333', unknown: '#444' }])('aligns paths, endpoints, replay and bounds across the date line with speed bands %s', async (speedBandColors) => {
    const points = [179, -179, -178].map((longitude, index) => ({
      latitude: 10,
      longitude,
      timestamp: `2026-01-01T10:0${index}:00Z`
    }))
    const map = {
      on: vi.fn(), off: vi.fn(), stop: vi.fn(), closePopup: vi.fn(), fitBounds: vi.fn(), panTo: vi.fn(),
      distance: (left, right) => L.latLng(left).distanceTo(right),
      latLngToLayerPoint: point => L.point(point.lng, point.lat)
    }
    const wrapper = mount(RasterPathLayer, { props: {
      map,
      pathData: [points],
      highlightedTrip: {
        id: 7, type: 'trip', movementType: 'CAR', timestamp: points[0].timestamp, tripDuration: 120,
        latitude: 10, longitude: 179, endLatitude: 10, endLongitude: -178
      },
      speedBandColors,
      showHighlightedTripPopup: false
    } })
    await flushPromises()

    const visualLines = layers.filter(layer => layer instanceof L.Polyline && layer.options.opacity === 1)
    expect(visualLines.length).toBe(speedBandColors ? 2 : 1)
    expect(visualLines.flatMap(line => line.getLatLngs().map(point => point.lng)))
      .toEqual(speedBandColors ? [179, 181, 181, 182] : [179, 181, 182])
    const hitLine = layers.find(layer => layer instanceof L.Polyline && layer.options.opacity === 0)
    expect(hitLine.getLatLngs()[0].map(point => point.lng)).toEqual([179, 181, 182])
    expect(layers.filter(layer => layer instanceof L.Marker).map(marker => marker.getLatLng().lng)).toEqual([179, 182])
    const bounds = map.fitBounds.mock.calls[0][0]
    expect([bounds.getWest(), bounds.getEast()]).toEqual([179, 182])
    expect(wrapper.emitted('highlighted-trip-replay-data')[0][0].points.map(point => point.longitude)).toEqual([179, 181, 182])
    expect(points.map(point => point.longitude)).toEqual([179, -179, -178])

    await wrapper.setProps({ replayState: {
      enabled: true, playing: true, followCamera: true,
      cursor: { longitude: -179.5, latitude: 10, segmentIndex: 0 }
    } })
    expect(layers.filter(layer => layer instanceof L.Marker).at(-1).getLatLng().lng).toBe(180.5)
    expect(map.panTo).toHaveBeenLastCalledWith([10, 180.5], { animate: false })
    wrapper.unmount()
  })
})
