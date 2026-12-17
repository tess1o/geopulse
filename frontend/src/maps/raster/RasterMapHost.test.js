import { mount } from '@vue/test-utils'
import { markRaw } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import RasterMapHost from './RasterMapHost.vue'

describe('RasterMapHost camera padding', () => {
  let wrapper
  afterEach(() => {
    wrapper?.unmount()
    vi.clearAllTimers()
    vi.useRealTimers()
  })

  it('preserves sheet padding when fitting a single data location', () => {
    vi.useFakeTimers()
    setActivePinia(createPinia())
    wrapper = mount(RasterMapHost)
    const map = markRaw({ fitBounds: vi.fn(), setView: vi.fn(), getZoom: () => 10, remove: vi.fn() })
    wrapper.vm.$.setupState.map = map
    const options = { paddingTopLeft: [20, 20], paddingBottomRight: [20, 320], maxZoom: 14 }
    wrapper.vm.fitBounds([[50, 30]], options)
    expect(map.fitBounds).toHaveBeenCalledWith([[50, 30]], expect.objectContaining(options))
    expect(map.setView).not.toHaveBeenCalled()
  })
})

describe('RasterMapHost scale control', () => {
  let wrapper
  const sizeProperties = ['offsetWidth', 'offsetHeight', 'clientWidth', 'clientHeight']
  afterEach(() => {
    wrapper?.unmount()
    for (const property of sizeProperties) delete HTMLElement.prototype[property]
    vi.clearAllTimers()
    vi.useRealTimers()
  })

  // A layout change replaces the scale control; the replaced control must stop following the map.
  it('keeps the map movable after the scale control is replaced', async () => {
    vi.useFakeTimers()
    for (const property of sizeProperties) {
      Object.defineProperty(HTMLElement.prototype, property, { configurable: true, get: () => 400 })
    }
    setActivePinia(createPinia())
    wrapper = mount(RasterMapHost, { props: { mapId: 'scale-map', center: [50, 30], zoom: 10 }, attachTo: document.body })
    await vi.advanceTimersByTimeAsync(100)
    const [map] = wrapper.emitted('map-ready')[0]

    window.dispatchEvent(new Event('resize'))

    expect(() => map.setView([50.1, 30.1], 10)).not.toThrow()
  })
})
