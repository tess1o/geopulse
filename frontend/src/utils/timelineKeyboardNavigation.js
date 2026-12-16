/**
 * The Timeline steps its date range with the left and right arrow keys. They are left alone wherever
 * an arrow already means something: typing in a field, a widget that moves with arrows (sliders,
 * menus, tabs, the map canvas), an open dialog, or with a modifier held.
 */

const ARROW_OWNERS = [
  'input', 'textarea', 'select', '[contenteditable=""]', '[contenteditable="true"]',
  '[role="slider"]', '[role="tab"]', '[role="menu"]', '[role="menuitem"]', '[role="listbox"]',
  '[role="option"]', '[role="separator"]', '[role="spinbutton"]',
  '.maplibregl-canvas-container', '.leaflet-container', '.p-datepicker', '.p-dialog'
].join(',')

export const isTimelineNavigationKeyEvent = (event) => {
  if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return false
  if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return false

  const target = event.target
  if (target instanceof Element && target.closest(ARROW_OWNERS)) return false

  // A modal dialog anywhere on the page owns the keyboard.
  return typeof document === 'undefined' || !document.querySelector('.p-dialog-mask, [role="dialog"][aria-modal="true"]')
}
