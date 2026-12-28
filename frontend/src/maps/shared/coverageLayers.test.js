import { flushPromises, mount } from '@vue/test-utils'
import { markRaw } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import L from 'leaflet'
import { addProtocol } from 'maplibre-gl'
import RasterCoverageLayer from '@/maps/raster/layers/RasterCoverageLayer.vue'
import VectorCoverageLayer from '@/maps/vector/layers/VectorCoverageLayer.vue'

vi.mock('maplibre-gl', () => ({ addProtocol: vi.fn() }))

// Tile 12/1206/1540 near (-74.0, 40.7); Auto draws 250 m cells at zoom 12 and 50 m cells at zoom 13.
const VIEW = { getWest: () => -74.0, getSouth: () => 40.7, getEast: () => -73.99, getNorth: () => 40.71 }

let fillRects
beforeEach(() => {
  fillRects = []
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(() => ({
    clearRect: vi.fn(),
    fillRect: (...rect) => fillRects.push(rect)
  }))
})

afterEach(() => {
  vi.restoreAllMocks()
})

describe('raster coverage tiles', () => {
  let wrapper
  let layers
  let map

  beforeEach(() => {
    layers = []
    vi.spyOn(L.GridLayer.prototype, 'addTo').mockImplementation(function addTo() {
      layers.push(this)
      return this
    })
    vi.spyOn(L.GridLayer.prototype, 'remove').mockImplementation(function remove() {
      this.removed = true
      return this
    })
    map = markRaw({ getZoom: () => 12, getBounds: () => VIEW, on: vi.fn(), off: vi.fn() })
  })

  afterEach(() => {
    wrapper?.unmount()
  })

  const loadTile = vi.fn()
  const mountLayer = (props = {}) => {
    wrapper = mount(RasterCoverageLayer, { props: { map, loadTile, ...props } })
  }

  it('draws the cells of each tile at the grid for its zoom and detail', async () => {
    loadTile.mockResolvedValue([[-32950, 19870, 3]])
    mountLayer({ detail: 'more' })

    expect(layers).toHaveLength(1)
    expect(layers[0].options).toMatchObject({ pane: 'overlayPane', tileSize: 256 })
    const done = vi.fn()
    const tile = layers[0].createTile({ x: 1206, y: 1540, z: 12 }, done)
    await flushPromises()

    expect(loadTile).toHaveBeenCalledWith(12, 1206, 1540, 50)
    expect(done).toHaveBeenCalledWith(null, tile)
    expect(fillRects).toHaveLength(1)
    expect(wrapper.emitted('state').at(-1)).toEqual([{ loading: false, error: false, empty: false }])
  })

  it('reports an empty view once every tile in view loaded without cells, and a failed tile', async () => {
    loadTile.mockResolvedValue([])
    mountLayer()
    layers[0].createTile({ x: 1206, y: 1540, z: 12 }, vi.fn())
    expect(wrapper.emitted('state').at(-1)).toEqual([{ loading: true, error: false, empty: false }])
    await flushPromises()
    expect(loadTile).toHaveBeenCalledWith(12, 1206, 1540, 250)
    expect(wrapper.emitted('state').at(-1)).toEqual([{ loading: false, error: false, empty: true }])

    loadTile.mockRejectedValueOnce(new Error('offline'))
    const done = vi.fn()
    const tile = layers[0].createTile({ x: 1206, y: 1540, z: 12 }, done)
    await flushPromises()
    expect(done).toHaveBeenCalledWith(expect.any(Error), tile)
    expect(wrapper.emitted('state').at(-1)).toEqual([{ loading: false, error: true, empty: false }])
  })

  it('keeps the shown tiles until a refreshed layer has loaded', async () => {
    loadTile.mockResolvedValue([])
    mountLayer()
    await wrapper.setProps({ refreshKey: 1 })

    expect(layers).toHaveLength(2)
    expect(layers[1].options.opacity).toBe(0)
    expect(layers[0].removed).toBeUndefined()
    layers[1].fire('load')
    expect(layers[0].removed).toBe(true)
    expect(layers[1].options.opacity).toBe(1)

    await wrapper.setProps({ visible: false })
    expect(layers[1].removed).toBe(true)
    expect(map.off).toHaveBeenCalledWith('moveend', expect.any(Function))
  })
})

describe('vector coverage tiles', () => {
  let wrapper
  let map
  let sources
  let layerIds
  let handlers

  beforeEach(() => {
    sources = new Map()
    layerIds = new Map()
    handlers = {}
    vi.stubGlobal('createImageBitmap', vi.fn(async canvas => ({ bitmapOf: canvas })))
    map = markRaw({
      style: {},
      getZoom: () => 12,
      getBounds: () => VIEW,
      addSource: vi.fn((id, source) => sources.set(id, source)),
      getSource: id => sources.get(id),
      removeSource: vi.fn(id => sources.delete(id)),
      addLayer: vi.fn(layer => layerIds.set(layer.id, layer)),
      getLayer: id => layerIds.get(id),
      removeLayer: vi.fn(id => layerIds.delete(id)),
      setPaintProperty: vi.fn(),
      isSourceLoaded: vi.fn(() => true),
      on: vi.fn((event, handler) => { handlers[event] = handler }),
      off: vi.fn()
    })
  })

  afterEach(() => {
    wrapper?.unmount()
    vi.unstubAllGlobals()
  })

  const loadTile = vi.fn()
  const loadThroughProtocol = url => addProtocol.mock.calls[0][1]({ url })

  it('serves raster tiles drawn from the cells of each tile', async () => {
    loadTile.mockResolvedValue([[-32950, 19870, 3]])
    wrapper = mount(VectorCoverageLayer, { props: { map, loadTile } })

    expect(addProtocol).toHaveBeenCalledWith('gp-coverage', expect.any(Function))
    const [[sourceId, source]] = [...sources]
    expect(source).toMatchObject({ type: 'raster', tileSize: 256 })
    expect([...layerIds.values()][0]).toMatchObject({ type: 'raster', source: sourceId })

    const response = await loadThroughProtocol(source.tiles[0].replace('{z}/{x}/{y}', '13/2412/3080'))
    expect(loadTile).toHaveBeenCalledWith(13, 2412, 3080, 50)
    expect(response.data.bitmapOf).toBeInstanceOf(HTMLCanvasElement)
    expect(fillRects).toHaveLength(1)
  })

  it('swaps in a refreshed source once it has loaded', async () => {
    wrapper = mount(VectorCoverageLayer, { props: { map, loadTile } })
    const [first] = [...sources.keys()]
    await wrapper.setProps({ detail: 'less' })

    const [, second] = [...sources.keys()]
    expect(layerIds.get(second.replace('source', 'layer')).paint['raster-opacity']).toBe(0)
    handlers.sourcedata({ sourceId: second })
    expect(map.setPaintProperty).toHaveBeenCalledWith(second.replace('source', 'layer'), 'raster-opacity', 1)
    expect([...sources.keys()]).toEqual([second])
    expect(sources.has(first)).toBe(false)

    await wrapper.setProps({ visible: false })
    expect(sources.size).toBe(0)
    expect(layerIds.size).toBe(0)
  })
})
