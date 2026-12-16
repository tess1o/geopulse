export const MOBILE_MAP_MEDIA = '(max-width: 768px), (max-height: 520px) and (pointer: coarse)'

export const isMobileMapViewport = () => typeof window !== 'undefined'
  && Boolean(window.matchMedia?.(MOBILE_MAP_MEDIA).matches)

export const getMapContainer = (map) => map?.getContainer?.() || map?.getCanvas?.()?.parentElement

export const getMobileMapOcclusion = (container) => {
  if (!container || !isMobileMapViewport()) return 0

  const sheetHeight = Number.parseFloat(getComputedStyle(container).getPropertyValue('--timeline-mobile-sheet-height')) || 0
  const safeAreaProbe = document.createElement('span')
  safeAreaProbe.style.cssText = 'position:absolute;visibility:hidden;pointer-events:none;padding-bottom:env(safe-area-inset-bottom, 0px)'
  container.appendChild(safeAreaProbe)
  const safeArea = Number.parseFloat(getComputedStyle(safeAreaProbe).paddingBottom) || 0
  safeAreaProbe.remove()

  const summary = container.closest('.map-view-container')?.querySelector('.trip-summary')
  const summaryHeight = summary?.getBoundingClientRect().height || 0
  return Math.max(0, sheetHeight) + safeArea + summaryHeight
}

// Read inherited layout state at fit time: dragging the sheet does not change map data.
export const getMapCameraPadding = (map, base = 20) => {
  const padding = Array.isArray(base)
    ? { left: base[0], right: base[0], top: base[1], bottom: base[1] }
    : typeof base === 'number' ? { left: base, right: base, top: base, bottom: base } : { ...base }
  const container = getMapContainer(map)
  padding.bottom += getMobileMapOcclusion(container)
  // Expanded sheets must leave a nonzero viewport for MapLibre's camera calculation.
  if (isMobileMapViewport() && container?.clientHeight > 0) {
    padding.bottom = Math.min(padding.bottom, Math.max(0, container.clientHeight - padding.top - 80))
  }
  return padding
}

export const toLeafletCameraPadding = (padding) => ({
  paddingTopLeft: [padding.left, padding.top],
  paddingBottomRight: [padding.right, padding.bottom]
})

export const hasRoomForMobileScale = (map) => {
  const container = getMapContainer(map)
  return !isMobileMapViewport() || !container || container.clientHeight - getMobileMapOcclusion(container) >= 80
}
