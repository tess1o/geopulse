<template>
  <div ref="layoutRef" class="timeline-split-layout" :style="layoutStyle">
    <div class="timeline-split-main" :class="mainClasses">
      <!-- Rendered before or after the side pane so that focus moves the way the panes read. -->
      <div v-if="!sideStart" class="timeline-split-map-pane">
        <slot name="map" />
      </div>

      <div
        :id="sheetId"
        ref="sheetRef"
        class="timeline-split-side-pane"
        :class="sheetClasses"
        :style="sheetStyle"
        @touchstart.passive="handleSwipeStart"
        @touchend="handleSwipeEnd"
      >
        <div
          v-if="resizable && sheetState !== 'collapsed'"
          class="timeline-split-resizer"
          role="separator"
          tabindex="0"
          aria-orientation="vertical"
          :aria-label="t('timeline.splitLayout.resize')"
          :aria-valuenow="Math.round(currentSideWidth)"
          :aria-valuemin="SIDE_WIDTH_MIN"
          :aria-valuemax="Math.round(maxSideWidth())"
          @pointerdown="handleResizeStart"
          @keydown="handleResizeKeydown"
        ></div>

        <div
          v-if="collapsible"
          class="timeline-sheet-handle"
          :class="{ 'timeline-sheet-handle--mobile-only': handleMobileOnly }"
          @pointerdown="handlePointerDown"
        >
          <span class="timeline-sheet-grip"></span>
          <button
            type="button"
            class="timeline-sheet-toggle-button"
            :aria-label="toggleLabel"
            :title="toggleLabel"
            :aria-expanded="sheetState !== 'collapsed'"
            :aria-controls="sheetId"
            @pointerdown.stop
            @click="cycleSheetState"
          >
            <span class="timeline-sheet-label">{{ sheetLabel }}</span>
            <i class="timeline-sheet-toggle-icon" :class="toggleIcon"></i>
          </button>
          <!-- Sheet mode only: e.g. the way back from a focused day, visible even when the sheet is collapsed. -->
          <div v-if="$slots['handle-extra']" class="timeline-sheet-handle-extra" @pointerdown.stop>
            <slot name="handle-extra" />
          </div>
          <div
            v-if="showDateNavigation && dateLabel && sheetState !== 'collapsed'"
            class="timeline-sheet-date-nav"
            :aria-label="t('timeline.splitLayout.dayNavigationAriaLabel')"
            @pointerdown.stop
          >
            <button
              type="button"
              class="timeline-sheet-date-nav-button"
              :title="t('timeline.splitLayout.previousDay')"
              :aria-label="t('timeline.splitLayout.previousDay')"
              @click="$emit('navigate-date', -1)"
            >
              <i class="pi pi-chevron-left"></i>
            </button>
            <span class="timeline-sheet-date-text">{{ dateLabel }}</span>
            <button
              type="button"
              class="timeline-sheet-date-nav-button"
              :title="t('timeline.splitLayout.nextDay')"
              :aria-label="t('timeline.splitLayout.nextDay')"
              :disabled="!canNavigateNext"
              @click="$emit('navigate-date', 1)"
            >
              <i class="pi pi-chevron-right"></i>
            </button>
          </div>
          <div
            v-if="$slots['handle-actions'] && sheetState !== 'collapsed'"
            class="timeline-sheet-actions"
            @pointerdown.stop
          >
            <slot name="handle-actions" />
          </div>
        </div>

        <slot name="side" />
      </div>

      <div v-if="sideStart" class="timeline-split-map-pane">
        <slot name="map" />
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

const props = defineProps({
  collapsible: {
    type: Boolean,
    default: true
  },
  /**
   * Show the drag handle only in sheet mode (mobile / landscape phone). On desktop the
   * handle is a visible bar above the side pane, which is redundant when the pane already
   * renders its own heading. Off by default so the Timeline page is unaffected.
   */
  handleMobileOnly: {
    type: Boolean,
    default: false
  },
  collapsedLabel: {
    type: String,
    default: ''
  },
  expandedLabel: {
    type: String,
    default: ''
  },
  showDateNavigation: {
    type: Boolean,
    default: false
  },
  dateLabel: {
    type: String,
    default: ''
  },
  initialState: {
    type: String,
    default: 'half',
    validator: (value) => ['collapsed', 'half', 'expanded'].includes(value)
  },
  canNavigateNext: {
    type: Boolean,
    default: true
  },
  /** Desktop: drag the side pane's inner edge to resize it; the width is remembered. */
  resizable: {
    type: Boolean,
    default: false
  },
  /** Where the width is remembered; pages with a pane of their own proportions use their own key. */
  widthStorageKey: {
    type: String,
    default: 'gp.timeline.sideWidth'
  },
  /** Desktop: put the side pane before (left of) the map instead of after it. */
  sideStart: {
    type: Boolean,
    default: false
  },
  /** Phones: a horizontal swipe on the sheet steps the date like the arrows. */
  swipeNavigation: {
    type: Boolean,
    default: false
  }
})

const emit = defineEmits(['layout-resize', 'navigate-date'])

const sheetId = `timeline-sheet-${useId()}`

const MOBILE_TIMELINE_MEDIA = '(max-width: 768px), (max-height: 520px) and (pointer: coarse)'

const layoutRef = ref(null)
const sheetRef = ref(null)
const sheetState = ref(props.initialState)
const sheetHeight = ref(null)
const isDragging = ref(false)
const didDrag = ref(false)
const dragStartY = ref(0)
const dragStartHeight = ref(0)
// The list's scroll position, kept while the sheet is folded away so the map can be inspected.
let savedListScrollTop = null

const isMobileViewport = () => (
  typeof window !== 'undefined'
  && typeof window.matchMedia === 'function'
  && window.matchMedia(MOBILE_TIMELINE_MEDIA).matches
)

const emitLayoutResize = () => {
  nextTick(() => {
    emit('layout-resize')
  })
}

const getSheetHeights = () => {
  const pageHeight = layoutRef.value?.getBoundingClientRect().height || 0
  const viewportHeight = window.visualViewport?.height || window.innerHeight || 800
  const containerHeight = Math.max(320, Math.min(pageHeight || viewportHeight, viewportHeight))
  const collapsed = 44
  const half = Math.max(collapsed + 80, containerHeight * 0.5)
  const expanded = Math.max(half + 64, containerHeight * 0.88)
  return {
    collapsed,
    half: Math.min(half, containerHeight - 48),
    expanded: Math.min(expanded, containerHeight - 24)
  }
}

const syncSheetHeight = () => {
  if (!props.collapsible || !isMobileViewport()) {
    sheetHeight.value = null
    return
  }

  sheetHeight.value = getSheetHeights()[sheetState.value]
}

const getListScroller = () => sheetRef.value?.querySelector('.timeline-content') || null

const setSheetState = (state) => {
  if (!props.collapsible) {
    return
  }

  const wasCollapsed = sheetState.value === 'collapsed'
  if (state === 'collapsed' && !wasCollapsed) {
    savedListScrollTop = getListScroller()?.scrollTop ?? null
  }

  sheetState.value = state
  syncSheetHeight()
  emitLayoutResize()

  if (wasCollapsed && state !== 'collapsed' && savedListScrollTop !== null) {
    const scrollTop = savedListScrollTop
    savedListScrollTop = null
    nextTick(() => {
      const scroller = getListScroller()
      if (scroller) scroller.scrollTop = scrollTop
    })
  }
}

const getNextSheetState = () => {
  if (sheetState.value === 'collapsed') return 'half'
  if (isMobileViewport() && sheetState.value === 'half') return 'expanded'
  return 'collapsed'
}

/** Collapses the sheet on a phone so a selection shows on the map; true when it did. */
const collapseForMobileSelection = () => {
  if (!isMobileViewport() || sheetState.value === 'collapsed') {
    return false
  }

  setSheetState('collapsed')
  return true
}

/** Reopens a collapsed sheet on a phone, e.g. when new results replace the ones it hid. */
const expandForMobileResults = () => {
  if (isMobileViewport() && sheetState.value === 'collapsed') {
    setSheetState('half')
  }
}

const cycleSheetState = () => {
  if (didDrag.value) {
    didDrag.value = false
    return
  }

  setSheetState(getNextSheetState())
}

const handlePointerMove = (event) => {
  if (!isDragging.value) return
  const heights = getSheetHeights()
  const deltaY = dragStartY.value - event.clientY
  if (Math.abs(deltaY) > 4) {
    didDrag.value = true
  }
  const nextHeight = Math.min(
    heights.expanded,
    Math.max(heights.collapsed, dragStartHeight.value + deltaY)
  )
  sheetHeight.value = nextHeight
}

const stopDragging = () => {
  isDragging.value = false
  window.removeEventListener('pointermove', handlePointerMove)
  window.removeEventListener('pointerup', handlePointerUp)
  window.removeEventListener('pointercancel', handlePointerUp)
  // A drag leaves `didDrag` set, and `cycleSheetState` spends that flag on the click the
  // browser fires straight after the drag - which is the intent. Letting it live any longer
  // swallowed the *next*, unrelated tap on the toggle button instead. A task boundary is
  // enough: the drag's own click has run by then, and cycleSheetState clears the flag itself
  // when it consumes one.
  setTimeout(() => {
    didDrag.value = false
  }, 0)
}

const handlePointerUp = () => {
  if (!isDragging.value) return

  // A press that never moved is a tap, and a tap walks the sheet to its next state from
  // wherever it is. This used to be a collapsed -> half special case, so a tap did nothing at
  // all once the sheet was mid or fully open and half was only reachable by dragging to it.
  if (!didDrag.value) {
    stopDragging()
    cycleSheetState()
    return
  }

  const heights = getSheetHeights()
  const currentHeight = sheetHeight.value || heights.collapsed
  const candidates = [
    ['collapsed', heights.collapsed],
    ['half', heights.half],
    ['expanded', heights.expanded]
  ]
  const [nearestState] = candidates.reduce((best, candidate) => (
    Math.abs(candidate[1] - currentHeight) < Math.abs(best[1] - currentHeight)
      ? candidate
      : best
  ))

  stopDragging()
  setSheetState(nearestState)
}

const handlePointerDown = (event) => {
  if (!props.collapsible || !isMobileViewport()) return
  if (event.pointerType === 'mouse' && event.button !== 0) return

  event.preventDefault()
  isDragging.value = true
  didDrag.value = false
  dragStartY.value = event.clientY
  dragStartHeight.value = sheetRef.value?.getBoundingClientRect().height
    || getSheetHeights()[sheetState.value]

  window.addEventListener('pointermove', handlePointerMove)
  window.addEventListener('pointerup', handlePointerUp)
  window.addEventListener('pointercancel', handlePointerUp)
}

const handleViewportResize = () => {
  const mobileViewport = isMobileViewport()
  syncSheetHeight()
  if (!mobileViewport) {
    emitLayoutResize()
  }
}

const sheetClasses = computed(() => ({
  [`timeline-sheet--${sheetState.value}`]: props.collapsible,
  'timeline-sheet--dragging': isDragging.value,
  'timeline-sheet--compact': props.collapsible && sheetState.value === 'collapsed' && !isDragging.value,
  'timeline-split-side-pane--static': !props.collapsible
}))

const mainClasses = computed(() => ({
  'timeline-main--sheet-collapsed': props.collapsible && sheetState.value === 'collapsed',
  'timeline-main--side-start': props.sideStart
}))

const effectiveCollapsedLabel = computed(() => props.collapsedLabel || t('timeline.splitLayout.defaultCollapsedLabel'))
const effectiveExpandedLabel = computed(() => props.expandedLabel || t('timeline.splitLayout.defaultExpandedLabel'))

const sheetLabel = computed(() => (
  sheetState.value === 'collapsed' && !isDragging.value
    ? effectiveCollapsedLabel.value
    : effectiveExpandedLabel.value
))

// A tap names what it does next, since on phones it steps through three heights.
const SHEET_STATE_ACTION_KEYS = {
  collapsed: 'timeline.splitLayout.modes.map',
  half: 'timeline.splitLayout.modes.split',
  expanded: 'timeline.splitLayout.modes.list'
}
const toggleLabel = computed(() => {
  // Read so the label follows the sheet; the next state itself depends on the viewport.
  void sheetState.value
  return t(SHEET_STATE_ACTION_KEYS[getNextSheetState()])
})

// Desktop side pane width
const SIDE_WIDTH_MIN = 320
const readStoredSideWidth = () => {
  try {
    const value = Number(window.localStorage?.getItem(props.widthStorageKey))
    return Number.isFinite(value) && value >= SIDE_WIDTH_MIN ? value : null
  } catch {
    return null
  }
}
const sideWidth = ref(props.resizable ? readStoredSideWidth() : null)
const maxSideWidth = () => {
  const layoutWidth = layoutRef.value?.getBoundingClientRect().width || window.innerWidth || 1280
  return Math.max(SIDE_WIDTH_MIN, Math.min(760, layoutWidth * 0.6))
}
const clampSideWidth = (width) => Math.min(maxSideWidth(), Math.max(SIDE_WIDTH_MIN, width))
const currentSideWidth = computed(() => (
  sideWidth.value ?? sheetRef.value?.getBoundingClientRect().width ?? SIDE_WIDTH_MIN
))

const setSideWidth = (width, { persist = false } = {}) => {
  sideWidth.value = clampSideWidth(width)
  if (persist) {
    try {
      window.localStorage?.setItem(props.widthStorageKey, String(Math.round(sideWidth.value)))
    } catch {
      // Remembering the width is a convenience; private windows may refuse storage.
    }
  }
  emitLayoutResize()
}

const handleResizeMove = (event) => {
  const bounds = layoutRef.value?.getBoundingClientRect()
  setSideWidth(props.sideStart
    ? event.clientX - (bounds?.left ?? 0)
    : (bounds?.right ?? window.innerWidth) - event.clientX)
}

const stopResizing = () => {
  window.removeEventListener('pointermove', handleResizeMove)
  window.removeEventListener('pointerup', stopResizing)
  window.removeEventListener('pointercancel', stopResizing)
  if (sideWidth.value !== null) {
    setSideWidth(sideWidth.value, { persist: true })
  }
}

const handleResizeStart = (event) => {
  if (isMobileViewport() || (event.pointerType === 'mouse' && event.button !== 0)) return
  event.preventDefault()
  window.addEventListener('pointermove', handleResizeMove)
  window.addEventListener('pointerup', stopResizing)
  window.addEventListener('pointercancel', stopResizing)
}

const RESIZE_KEY_STEP = 24
const handleResizeKeydown = (event) => {
  const width = currentSideWidth.value
  // The arrow keys move the separator itself, so which one widens the pane depends on its side.
  const step = props.sideStart ? -RESIZE_KEY_STEP : RESIZE_KEY_STEP
  const next = {
    ArrowLeft: width + step,
    ArrowRight: width - step,
    Home: maxSideWidth(),
    End: SIDE_WIDTH_MIN
  }[event.key]
  if (next === undefined) return
  event.preventDefault()
  setSideWidth(next, { persist: true })
}

// Phone swipe between days
const SWIPE_MIN_DISTANCE = 70
const SWIPE_MAX_DURATION_MS = 600
const SWIPE_IGNORED_TARGETS = 'input, textarea, select, button, [data-no-swipe], .p-galleria, .p-carousel'
let swipeStart = null

const handleSwipeStart = (event) => {
  swipeStart = null
  if (!props.swipeNavigation || !props.showDateNavigation || !isMobileViewport() || event.touches.length !== 1) return
  if (event.target instanceof Element && event.target.closest(SWIPE_IGNORED_TARGETS)) return
  const touch = event.touches[0]
  swipeStart = { x: touch.clientX, y: touch.clientY, time: Date.now() }
}

const handleSwipeEnd = (event) => {
  const start = swipeStart
  swipeStart = null
  if (!start || event.changedTouches.length === 0) return

  const touch = event.changedTouches[0]
  const deltaX = touch.clientX - start.x
  const deltaY = touch.clientY - start.y
  const isSwipe = Math.abs(deltaX) >= SWIPE_MIN_DISTANCE
    && Math.abs(deltaX) > Math.abs(deltaY) * 2
    && Date.now() - start.time <= SWIPE_MAX_DURATION_MS
  if (!isSwipe) return

  // Swiping left brings the next day in from the right, like turning a page.
  const direction = deltaX < 0 ? 1 : -1
  if (direction > 0 && !props.canNavigateNext) return
  emit('navigate-date', direction)
}

const toggleIcon = computed(() => (
  sheetState.value === 'collapsed'
    ? 'pi pi-chevron-left'
    : 'pi pi-chevron-right'
))

const sheetStyle = computed(() => (
  sheetHeight.value
    ? { '--timeline-sheet-height': `${sheetHeight.value}px` }
    : {}
))

const layoutStyle = computed(() => ({
  '--timeline-mobile-sheet-height': sheetHeight.value ? `${sheetHeight.value}px` : '0px',
  ...(sideWidth.value ? { '--timeline-split-side-width': `${sideWidth.value}px` } : {})
}))

onMounted(() => {
  syncSheetHeight()
  window.addEventListener('resize', handleViewportResize)
  // The on-screen keyboard and browser bars resize the visual viewport without a window resize.
  window.visualViewport?.addEventListener('resize', handleViewportResize)
})

onUnmounted(() => {
  window.removeEventListener('resize', handleViewportResize)
  window.visualViewport?.removeEventListener('resize', handleViewportResize)
  window.removeEventListener('pointermove', handlePointerMove)
  window.removeEventListener('pointerup', handlePointerUp)
  window.removeEventListener('pointercancel', handlePointerUp)
  stopResizing()
})

defineExpose({
  collapseForMobileSelection,
  expandForMobileResults,
  setSheetState,
  syncSheetHeight
})
</script>

<style scoped>
.timeline-split-layout {
  flex: 1;
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  overflow: hidden;
  overscroll-behavior: contain;
}

.timeline-split-main {
  position: relative;
  flex: 1;
  display: grid;
  grid-template-columns:
    minmax(0, var(--timeline-split-map-column, 1fr))
    minmax(var(--timeline-split-side-min, 320px), var(--timeline-split-side-width, clamp(360px, 32vw, 520px)));
  grid-template-rows: minmax(0, 1fr);
  min-height: 0;
  overflow: hidden;
}

.timeline-split-map-pane {
  display: flex;
  margin: 0.5rem 1rem 0.5rem 0.5rem;
  height: auto;
  min-height: 0;
  min-width: 0;
  flex-direction: column;
}

.timeline-split-side-pane {
  position: relative;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  height: auto;
  min-height: 0;
  min-width: 320px;
  border-radius: var(--gp-radius-medium);
}

/* Desktop: the pane's left edge is a handle that resizes it. */
.timeline-split-resizer {
  position: absolute;
  top: 0;
  bottom: 0;
  left: 0;
  z-index: 2;
  width: 8px;
  cursor: col-resize;
  touch-action: none;
}

.timeline-split-resizer::after {
  content: '';
  position: absolute;
  top: 0;
  bottom: 0;
  left: 2px;
  width: 3px;
  border-radius: 2px;
  background: transparent;
  transition: background-color 0.15s ease;
}

.timeline-main--side-start {
  grid-template-columns:
    minmax(var(--timeline-split-side-min, 320px), var(--timeline-split-side-width, clamp(360px, 32vw, 520px)))
    minmax(0, var(--timeline-split-map-column, 1fr));
}

.timeline-main--side-start .timeline-split-resizer {
  right: 0;
  left: auto;
}

.timeline-main--side-start .timeline-split-resizer::after {
  right: 2px;
  left: auto;
}

.timeline-split-resizer:hover::after,
.timeline-split-resizer:focus-visible::after {
  background: var(--gp-primary);
}

.timeline-split-resizer:focus-visible {
  outline: none;
}

.timeline-sheet-handle {
  position: relative;
  display: flex;
  flex: 0 0 auto;
  flex-wrap: wrap;
  width: 100%;
  min-height: 44px;
  align-items: center;
  justify-content: center;
  gap: 0.5rem;
  padding: 0.35rem 2.75rem 0.4rem var(--gp-spacing-md);
  border: none;
  border-bottom: 2px solid var(--gp-primary-light);
  background: transparent;
  color: var(--gp-primary-text);
  font: inherit;
  font-size: 1.1rem;
  font-weight: 600;
  cursor: pointer;
  user-select: none;
}

.timeline-sheet-handle:hover {
  background: var(--gp-surface-muted);
}

/* Opt-in: the handle is a sheet affordance, so on desktop it is hidden rather than
   stacked above a side pane that already has its own heading. */
.timeline-sheet-handle--mobile-only {
  display: none;
}

@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .timeline-sheet-handle--mobile-only {
    display: flex;
  }
}

/* Collapsed, the handle is the floating pill that brings the pane back, so it must show on
   desktop too - the pane's own heading (the reason for mobile-only) is hidden with the pane. */
.timeline-main--sheet-collapsed .timeline-sheet-handle--mobile-only {
  display: flex;
}

.timeline-sheet-toggle-button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-basis: 100%;
  min-width: 0;
  padding: 0;
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  font-weight: inherit;
  cursor: pointer;
}

.timeline-sheet-toggle-button:focus-visible,
.timeline-sheet-date-nav-button:focus-visible {
  outline: 2px solid var(--gp-primary);
  outline-offset: 2px;
}

.timeline-sheet-grip {
  display: none;
}

.timeline-sheet-label {
  line-height: 1.2;
}

.timeline-sheet-date-nav {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-basis: 100%;
  gap: var(--gp-spacing-sm);
  max-width: 100%;
}

.timeline-sheet-handle-extra {
  display: none;
}

.timeline-sheet-date-text {
  flex: 0 0 clamp(10rem, 38vw, 13rem);
  width: clamp(10rem, 38vw, 13rem);
  min-width: 0;
  color: var(--gp-text-secondary);
  font-size: 0.9rem;
  font-weight: 600;
  text-align: center;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.timeline-sheet-date-nav-button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 1.5rem;
  width: 1.5rem;
  height: 1.5rem;
  padding: 0;
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-small);
  background: var(--gp-surface-card);
  color: var(--gp-text-secondary);
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}

.timeline-sheet-date-nav-button:hover:not(:disabled) {
  background: var(--gp-primary);
  border-color: var(--gp-primary);
  color: #fff;
}

.timeline-sheet-date-nav-button:disabled {
  opacity: 0.4;
  cursor: default;
}

/* Desktop: the pane's actions sit at the end of the date row. */
.timeline-sheet-handle:has(.timeline-sheet-actions) .timeline-sheet-date-nav {
  flex: 1 1 auto;
}

.timeline-sheet-actions {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  gap: var(--gp-spacing-xs);
  cursor: default;
}

/* The arrows keep their small face; the hit area around them is a finger wide. */
.timeline-sheet-date-nav-button {
  position: relative;
}

.timeline-sheet-date-nav-button::before {
  content: '';
  position: absolute;
  inset: -10px;
}

.timeline-sheet-date-nav-button i {
  font-size: 0.7rem;
}

.timeline-sheet-toggle-icon {
  position: absolute;
  right: var(--gp-spacing-md);
  font-size: 0.9rem;
}

.timeline-split-side-pane :deep(.timeline-container) {
  flex: 1 1 auto;
  min-height: 0;
  height: 100%;
  max-height: 100%;
  overflow: hidden;
}

.timeline-split-side-pane :deep(.timeline-content) {
  flex: 1 1 0;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
}

.timeline-split-side-pane :deep(.timeline-header) {
  margin-bottom: 0;
  border-bottom: 0;
}

.timeline-split-side-pane :deep(.timeline-title),
.timeline-split-side-pane :deep(.timeline-header-date-nav) {
  display: none;
}

.timeline-main--sheet-collapsed .timeline-split-map-pane {
  margin-right: 0.5rem;
}

.timeline-main--sheet-collapsed {
  grid-template-columns: minmax(0, 1fr);
}

.timeline-main--sheet-collapsed .timeline-split-side-pane {
  position: absolute;
  top: calc(1rem + env(safe-area-inset-top));
  right: calc(5.5rem + env(safe-area-inset-right));
  z-index: 950;
  flex: none;
  width: min(12rem, calc(100% - 7rem));
  height: 44px;
  min-width: 0;
  min-height: 0;
  background: var(--gp-surface-card);
  border: 1px solid var(--gp-border);
  border-radius: 999px;
  box-shadow: 0 8px 24px rgba(15, 23, 42, 0.18);
}

.timeline-main--sheet-collapsed .timeline-sheet-handle {
  height: 100%;
  min-height: 44px;
  border-bottom: none;
  border-radius: inherit;
  font-size: 0.9rem;
}

.timeline-main--sheet-collapsed .timeline-sheet-toggle-icon {
  right: var(--gp-spacing-sm);
}

/* Collapsed, the pane is just its handle: whatever the page put in it is hidden, not only the
   timeline list, so other side content (e.g. the trip stops rail) can't paint over the pill. */
.timeline-sheet--compact > :deep(:not(.timeline-sheet-handle)) {
  display: none;
}

.timeline-sheet--compact :deep(.timeline-container) {
  display: none;
}

@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .timeline-split-main {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 0;
    height: 100%;
    overflow: hidden;
    overscroll-behavior: contain;
  }

  .timeline-split-map-pane {
    position: absolute;
    inset: 0;
    flex: none;
    width: 100%;
    height: 100%;
    min-height: 0;
    max-height: none;
    margin: 0;
  }

  .timeline-split-side-pane {
    position: absolute;
    left: env(safe-area-inset-left);
    right: env(safe-area-inset-right);
    bottom: 0;
    z-index: 1050;
    flex: none;
    width: auto;
    height: var(--timeline-sheet-height, 168px);
    max-height: calc(100% - 24px);
    min-height: 0;
    margin: 0;
    overflow: hidden;
    background: var(--gp-surface-card);
    border: 1px solid var(--gp-border);
    border-bottom: none;
    border-radius: 16px 16px 0 0;
    box-shadow: 0 -10px 28px rgba(15, 23, 42, 0.18);
    transition: height 0.22s ease;
    will-change: height, transform;
    /* The page reaches the screen edge, so the open sheet keeps its list clear of the home indicator. */
    box-sizing: border-box;
    padding-bottom: env(safe-area-inset-bottom);
  }

  .timeline-main--sheet-collapsed .timeline-split-map-pane {
    margin: 0;
  }

  .timeline-main--sheet-collapsed .timeline-split-side-pane {
    position: absolute;
    top: auto;
    left: env(safe-area-inset-left);
    right: env(safe-area-inset-right);
    bottom: 0;
    z-index: 1050;
    width: auto;
    height: var(--timeline-sheet-height, 168px);
    min-width: 320px;
    background: var(--gp-surface-card);
    border-bottom: none;
    border-radius: 16px 16px 0 0;
    box-shadow: 0 -10px 28px rgba(15, 23, 42, 0.18);
    transform: none;
  }

  /* The collapsed state is matched by two rules: this one, and
     `.timeline-main--sheet-collapsed .timeline-split-side-pane` above (two classes + the scope
     attribute) which pins the pane full-width to the bottom edge. At one class + attribute the
     pill geometry below lost on specificity whatever the source order, so the collapsed sheet
     rendered as a full-width bar. Matching that specificity here lets order decide - this block
     is later - and the floating pill is what renders. */
  .timeline-main--sheet-collapsed .timeline-sheet--compact {
    left: 50%;
    right: auto;
    padding-bottom: 0;
    bottom: calc(0.55rem + env(safe-area-inset-bottom));
    width: min(16rem, calc(100% - 2rem - env(safe-area-inset-left) - env(safe-area-inset-right)));
    height: var(--timeline-sheet-height, 44px);
    max-height: none;
    min-width: 0;
    border: 1px solid var(--gp-border);
    border-radius: 999px;
    box-shadow: 0 8px 24px rgba(15, 23, 42, 0.22);
    transform: translateX(-50%);
  }

  .timeline-sheet--compact :deep(.timeline-container) {
    display: none;
  }

  .timeline-sheet--dragging {
    transition: none;
  }

  .timeline-sheet-handle {
    position: relative;
    display: flex;
    width: 100%;
    min-height: 44px;
    align-items: center;
    justify-content: center;
    gap: 0.5rem;
    padding: 0.45rem 2.25rem 0.5rem;
    border: none;
    border-bottom: 1px solid var(--gp-border);
    background: var(--gp-surface-card);
    color: var(--gp-text-secondary);
    font: inherit;
    font-size: 0.85rem;
    font-weight: 700;
    touch-action: none;
    cursor: grab;
  }

  .timeline-sheet-toggle-icon {
    display: none;
  }

  .timeline-sheet--compact .timeline-sheet-handle {
    height: 100%;
    min-height: 44px;
    padding: 0 1rem;
    border-bottom: none;
    border-radius: inherit;
  }

  .timeline-sheet--compact .timeline-sheet-toggle-button {
    width: auto;
    flex: 1 1 auto;
    min-width: 0;
  }

  .timeline-sheet-handle-extra {
    display: inline-flex;
    justify-content: center;
    flex-basis: 100%;
    cursor: default;
  }

  /* Comments from a v-if'd slot do not count, so an idle slot takes no space. */
  .timeline-sheet-handle-extra:empty {
    display: none;
  }

  /* Collapsed, the handle is one row: label, then the extra at the end. */
  .timeline-sheet--compact .timeline-sheet-handle {
    flex-wrap: nowrap;
  }

  .timeline-sheet--compact .timeline-sheet-handle-extra {
    flex: 0 0 auto;
  }

  .timeline-sheet--dragging .timeline-sheet-handle {
    cursor: grabbing;
  }

  .timeline-sheet-grip {
    display: block;
    position: absolute;
    top: 7px;
    width: 42px;
    height: 4px;
    border-radius: 999px;
    background: var(--gp-border-medium);
  }

  .timeline-sheet-label {
    padding-top: 8px;
  }

  .timeline-sheet-date-nav {
    flex-basis: 100%;
    gap: var(--gp-spacing-xs);
  }

  .timeline-sheet-date-text {
    flex-basis: clamp(10rem, 52vw, 14rem);
    width: clamp(10rem, 52vw, 14rem);
    font-size: 0.8rem;
  }

  .timeline-sheet--compact .timeline-sheet-label {
    padding-top: 0;
    font-size: 0.8rem;
  }

  .timeline-sheet--compact .timeline-sheet-grip {
    position: static;
    flex: 0 0 36px;
    width: 36px;
  }

  .timeline-split-resizer {
    display: none;
  }

  /* Phones: the actions menu sits at the end of the title row, out of the date row's way. */
  .timeline-sheet-actions {
    position: absolute;
    top: 0.2rem;
    right: 0.35rem;
  }

  .timeline-split-side-pane :deep(.timeline-content) {
    padding: 0 var(--gp-spacing-sm) var(--gp-spacing-md);
  }
}

</style>
