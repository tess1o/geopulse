import { getMapContainer, isMobileMapViewport, MOBILE_MAP_MEDIA } from './mapCameraPadding'

export const observeMobileMapLayout = (map, sync) => {
  const container = getMapContainer(map)
  const layout = container?.closest('.timeline-split-layout')
  const media = window.matchMedia?.(MOBILE_MAP_MEDIA)
  const observer = layout && typeof MutationObserver !== 'undefined' ? new MutationObserver(sync) : null
  observer?.observe(layout, { attributes: true, attributeFilter: ['style'] })
  const resizeObserver = container && typeof ResizeObserver !== 'undefined' ? new ResizeObserver(sync) : null
  resizeObserver?.observe(container)
  media?.addEventListener?.('change', sync)
  window.addEventListener('resize', sync)
  sync()
  return () => {
    observer?.disconnect()
    resizeObserver?.disconnect()
    media?.removeEventListener?.('change', sync)
    window.removeEventListener('resize', sync)
  }
}

// Keep MapLibre's own credit HTML and native details/summary keyboard behavior.
export const setupMobileAttribution = (map, label) => {
  const container = getMapContainer(map)
  const panel = container?.querySelector('.maplibregl-ctrl-attrib')
  const button = panel?.querySelector('.maplibregl-ctrl-attrib-button')
  if (!panel || !button) return () => {}

  let timer = null
  let mobile = false
  const collapse = () => {
    clearTimeout(timer)
    timer = null
    panel.classList.remove('maplibregl-compact-show')
    panel.removeAttribute('open')
  }
  const sync = () => {
    const nextMobile = isMobileMapViewport()
    panel.classList.toggle('gp-mobile-map-attribution', nextMobile)
    if (nextMobile && !mobile) {
      panel.classList.add('maplibregl-compact', 'maplibregl-compact-show')
      panel.setAttribute('open', '')
      button.setAttribute('aria-label', label)
      timer = setTimeout(collapse, 5000)
    } else if (!nextMobile && mobile) {
      clearTimeout(timer)
      timer = null
    }
    mobile = nextMobile
  }
  const onInteraction = (event) => {
    if (mobile && timer !== null && !panel.contains(event.target)) collapse()
  }
  // Reopening the credits dismisses the initial auto-collapse deadline.
  const onToggle = () => {
    clearTimeout(timer)
    timer = null
  }
  const stopObserving = observeMobileMapLayout(map, sync)
  for (const type of ['pointerdown', 'wheel', 'keydown']) container.addEventListener(type, onInteraction, { capture: true, passive: true })
  button.addEventListener('click', onToggle)
  return () => {
    clearTimeout(timer)
    stopObserving()
    for (const type of ['pointerdown', 'wheel', 'keydown']) container.removeEventListener(type, onInteraction, true)
    button.removeEventListener('click', onToggle)
  }
}
