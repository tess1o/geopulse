import L from 'leaflet'
import { describe, expect, it, vi } from 'vitest'
import { createRasterPathReplayController } from './replayController'

describe('raster trip replay world copy', () => {
  it.each([
    [[179, 181, 182], -179.5, 0, 180.5],
    [[-179, -181, -182], 179.5, 0, -180.5],
    [[179, 181, 182], -178, 1, 182],
    [[539, 541, 542], -179, 1, 541]
  ])('places the replay marker and follow camera in the route world copy', (longitudes, longitude, segmentIndex, expected) => {
    const map = { panTo: vi.fn() }
    const host = { isReady: true, addToLayer: vi.fn(), removeFromLayer: vi.fn() }
    const controller = createRasterPathReplayController({
      getMap: () => map,
      getLayerHost: () => host,
      getHighlightedTrip: () => ({ movementType: 'CAR', longitude: longitudes[0] }),
      getReplayPathPoints: () => longitudes.map(longitude => ({ latitude: 10, longitude })),
      isVisible: () => true
    })
    controller.syncReplayMarker({ replayState: {
      enabled: true, playing: true, followCamera: true,
      cursor: { latitude: 10, longitude, segmentIndex }
    } })
    const marker = host.addToLayer.mock.calls[0][0]
    expect(marker).toBeInstanceOf(L.Marker)
    expect(marker.getLatLng().lng).toBe(expected)
    expect(map.panTo).toHaveBeenCalledWith([10, expected], { animate: false })
    controller.cleanupReplay()
    expect(host.removeFromLayer).toHaveBeenCalledWith(marker)
  })

  it('keeps paused seeks in the route world copy without moving the camera', () => {
    const map = { panTo: vi.fn() }
    const host = { isReady: true, addToLayer: vi.fn(), removeFromLayer: vi.fn() }
    const controller = createRasterPathReplayController({
      getMap: () => map,
      getLayerHost: () => host,
      getHighlightedTrip: () => ({ longitude: 179 }),
      getReplayPathPoints: () => [{ longitude: 179 }, { longitude: 181 }],
      isVisible: () => true
    })
    controller.syncReplayMarker({ replayState: { enabled: true, playing: false, followCamera: true, cursor: { latitude: 10, longitude: -179, segmentIndex: 0 } } })
    const marker = host.addToLayer.mock.calls[0][0]
    expect(marker.getLatLng().lng).toBe(181)
    expect(map.panTo).not.toHaveBeenCalled()

    controller.syncReplayMarker({ replayState: { enabled: true, cursor: { latitude: 10, longitude: NaN } } })
    expect(host.removeFromLayer).toHaveBeenCalledWith(marker)
    expect(host.addToLayer).toHaveBeenCalledTimes(1)
  })
})
