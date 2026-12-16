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
