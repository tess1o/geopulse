import { afterEach, describe, expect, it, vi } from 'vitest'
import { getMapCameraPadding, hasRoomForMobileScale, toLeafletCameraPadding } from './mapCameraPadding'

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

const mapWithSheet = (mobile = true) => {
  vi.stubGlobal('matchMedia', () => ({ matches: mobile }))
  const root = document.createElement('div')
  root.className = 'map-view-container'
  root.innerHTML = '<div class="map"></div><div class="trip-summary"></div>'
  document.body.append(root)
  const container = root.firstElementChild
  container.style.setProperty('--timeline-mobile-sheet-height', '200px')
  Object.defineProperty(container, 'clientHeight', { value: 700 })
  vi.spyOn(root.lastElementChild, 'getBoundingClientRect').mockReturnValue({ height: 60 })
  return { getContainer: () => container }
}

describe('map camera padding', () => {
  it('adds the current sheet and docked summary heights on phones', () => {
    const map = mapWithSheet()
    expect(getMapCameraPadding(map, [20, 30])).toEqual({ left: 20, right: 20, top: 30, bottom: 290 })
    map.getContainer().style.setProperty('--timeline-mobile-sheet-height', '300px')
    expect(getMapCameraPadding(map).bottom).toBe(380)
  })

  it('keeps desktop padding unchanged', () => {
    expect(getMapCameraPadding(mapWithSheet(false), { top: 40, left: 40, right: 40, bottom: 150 }))
      .toEqual({ top: 40, left: 40, right: 40, bottom: 150 })
  })

  it('includes the safe area and drops summary padding when the summary closes', () => {
    const map = mapWithSheet()
    const originalGetComputedStyle = window.getComputedStyle
    vi.spyOn(window, 'getComputedStyle').mockImplementation((element) => element.tagName === 'SPAN'
      ? { paddingBottom: '24px' }
      : originalGetComputedStyle(element))
    expect(getMapCameraPadding(map).bottom).toBe(304)
    map.getContainer().parentElement.querySelector('.trip-summary').remove()
    expect(getMapCameraPadding(map).bottom).toBe(244)
  })

  it('caps padding for an expanded sheet and hides the scale in a short visible map', () => {
    const map = mapWithSheet()
    map.getContainer().style.setProperty('--timeline-mobile-sheet-height', '650px')
    expect(getMapCameraPadding(map).bottom).toBe(600)
    expect(hasRoomForMobileScale(map)).toBe(false)
  })

  it('keeps the native scale visible in a normal compact phone viewport', () => {
    const map = mapWithSheet()
    map.getContainer().style.setProperty('--timeline-mobile-sheet-height', '450px')
    expect(hasRoomForMobileScale(map)).toBe(true)
  })

  it('preserves asymmetric padding in Leaflet', () => {
    expect(toLeafletCameraPadding(getMapCameraPadding(mapWithSheet())))
      .toEqual({ paddingTopLeft: [20, 20], paddingBottomRight: [20, 280] })
  })
})
