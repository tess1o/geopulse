<template>
  <BaseLayer
      ref="baseLayerRef"
      :map="map"
      :visible="visible"
      @layer-ready="handleLayerReady"
  />
</template>

<script setup>
import { ref, shallowRef, watch, computed, readonly, onBeforeUnmount } from 'vue'
import { storeToRefs } from 'pinia'
import L from 'leaflet'
import BaseLayer from '@/components/maps/layers/BaseLayer.vue'
import { createHighlightedPathStartMarker, createHighlightedPathEndMarker } from '@/utils/mapHelpers'
import { useAuthStore } from '@/stores/auth'
import { useTimezone } from '@/composables/useTimezone'
import { buildTripHoverTooltipHtml } from '@/maps/shared/popupContentBuilders'
import MapInfoPopup from '@/maps/shared/popups/MapInfoPopup.vue'
import { mountMapPopup } from '@/maps/shared/popups/mountMapPopup'
import {
  buildHighlightedTripPopupModel,
  buildTripEndpointPopupModel
} from '@/maps/shared/popups/timelinePopupModels'
import {
  getMapPopupVariantClassName,
  MAP_POPUP_COMPACT_MAX_WIDTH_PX
} from '@/maps/shared/popups/mapPopupOptions'
import {
  buildTripHoverContext as buildSharedTripHoverContext,
  projectTripHoverContext,
  resolveTripHoverTiming as resolveSharedTripHoverTiming
} from '@/maps/shared/tripHoverMath'
import {
  HIGHLIGHTED_TRIP_BACKGROUND_OPACITY,
  HIGHLIGHTED_TRIP_LINE_WEIGHT,
  HIGHLIGHTED_TRIP_RASTER_HIT_WEIGHT,
  HIGHLIGHTED_TRIP_END_Z_INDEX,
  HIGHLIGHTED_TRIP_START_Z_INDEX,
  buildHighlightedTripData,
  buildReplayEmission,
  getHighlightedTripKey
} from '@/maps/shared/highlightedTripData'
import { createRasterPathReplayController } from '@/maps/raster/layers/rasterPathLayer/replayController'
import { MUTED_DAY_OPACITY } from '@/maps/shared/pathDayColoring'
import { getMapCameraPadding, toLeafletCameraPadding } from '@/maps/shared/mapCameraPadding'
import { buildAntimeridianReplayBounds, unwrapReplayLongitudes } from '@/maps/shared/tripReplayMath'
import {
  PATH_OUTLINE_EXTRA_WIDTH,
  SPEED_BAND_PALETTES,
  getOutlineColor
} from '@/maps/shared/mapAppearance'

const authStore = useAuthStore()
const { distanceUnit } = storeToRefs(authStore)
const timezone = useTimezone()
const HIGHLIGHTED_TRIP_POPUP_AUTO_HIDE_DESKTOP_MS = 10000
const HIGHLIGHTED_TRIP_POPUP_AUTO_HIDE_MOBILE_MS = 5000
const HIGHLIGHTED_TRIP_NON_CAR_DASH = '1 8'
const RASTER_TOUCH_INSPECTION_HIT_TOLERANCE_PX = 28
const RASTER_TOUCH_INSPECTION_LISTENER_OPTIONS = { passive: false, capture: true }
const RASTER_TOUCH_INSPECTION_END_LISTENER_OPTIONS = { capture: true }

const isCarMovementType = (movementType) => String(movementType || '').trim().toUpperCase() === 'CAR'

const resolveHighlightedTripPopupAutoHideMs = () => {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return HIGHLIGHTED_TRIP_POPUP_AUTO_HIDE_DESKTOP_MS
  }

  const isMobileViewport = window.matchMedia('(max-width: 768px)').matches
  const isTouchPrimary = window.matchMedia('(pointer: coarse)').matches

  return (isMobileViewport || isTouchPrimary)
    ? HIGHLIGHTED_TRIP_POPUP_AUTO_HIDE_MOBILE_MS
    : HIGHLIGHTED_TRIP_POPUP_AUTO_HIDE_DESKTOP_MS
}

const props = defineProps({
  map: {
    type: Object,
    required: true
  },
  pathData: {
    type: Array,
    default: () => []
  },
  // Per pathData group, its colored pieces ({ color, points }); null draws every group in the path color.
  pathPieces: {
    type: Array,
    default: null
  },
  visible: {
    type: Boolean,
    default: true
  },
  highlightedTrip: {
    type: Object,
    default: null
  },
  pathOptions: {
    type: Object,
    default: () => ({
      color: '#007bff',
      weight: 4,
      opacity: 0.8,
      smoothFactor: 1
    })
  },
  replayState: {
    type: Object,
    default: null
  },
  focusHighlightedTrip: {
    type: Boolean,
    default: true
  },
  fitHighlightedTrip: {
    type: Boolean,
    default: true
  },
  inspectionEnabled: {
    type: Boolean,
    default: true
  },
  allowPathDataTripFallback: {
    type: Boolean,
    default: false
  },
  showHighlightedTripPopup: {
    type: Boolean,
    default: true
  },
  highlightedPathColor: {
    type: String,
    default: '#ef4444'
  },
  // Colors for car-trip speed bands; null draws car trips solid in highlightedPathColor.
  speedBandColors: {
    type: Object,
    default: () => SPEED_BAND_PALETTES.DEFAULT
  },
  highlightedPathWidth: {
    type: Number,
    default: HIGHLIGHTED_TRIP_LINE_WEIGHT
  },
  // Contrasting casing under the paths.
  outline: {
    type: Boolean,
    default: false
  }
})

const emit = defineEmits([
  'path-click',
  'path-hover',
  'trip-marker-click',
  'highlighted-trip-click',
  'highlighted-trip-replay-data'
])

// State
const baseLayerRef = ref(null)
let focusedTripKey = ''
const pathLayers = ref([])
// Casings live apart from pathLayers, whose indices match pathData groups for highlightPath().
const pathCasingLayers = ref([])

// Computed
const hasPathData = computed(() => props.pathData && props.pathData.length > 0)
const hasFocusedHighlightedTrip = computed(() => (
  props.focusHighlightedTrip
  && props.highlightedTrip?.type === 'trip'
))

// Layer management
const handleLayerReady = () => {
  renderAll()
}

// Non-interactive, wider polyline drawn under a line so it contrasts with any map background.
const createCasingPolyline = (latlngs, { color, weight, opacity = 1, dashArray = null }) => L.polyline(latlngs, {
  color: getOutlineColor(color),
  weight: weight + PATH_OUTLINE_EXTRA_WIDTH,
  opacity,
  lineCap: 'round',
  lineJoin: 'round',
  interactive: false,
  ...(dashArray ? { dashArray } : {})
})

const renderPaths = () => {
  if (!baseLayerRef.value) return

  // Always clear existing paths first so stale polylines are removed when
  // a new range has no path data.
  clearPaths()

  if (!hasPathData.value) return

  props.pathData.forEach((pathGroup, groupIndex) => {
    const pieces = props.pathPieces?.[groupIndex]
    const basePathOptions = hasFocusedHighlightedTrip.value
      ? {
          ...props.pathOptions,
          opacity: HIGHLIGHTED_TRIP_BACKGROUND_OPACITY,
          interactive: false
        }
      : {
          ...props.pathOptions,
          interactive: props.inspectionEnabled
        }

    const lines = (pieces || [{ points: pathGroup, color: null }]).map(({ points, color, muted }) => ({
      latlngs: points.map(point => [point.latitude, point.longitude]),
      color: color || basePathOptions.color,
      muted: Boolean(muted)
    }))

    if (props.outline) {
      // Faded days have no outline: on satellite tiles it would make them stand out again.
      lines.filter(({ muted }) => !muted).forEach(({ latlngs, color }) => {
        const casing = createCasingPolyline(latlngs, {
          color: color || '#007bff',
          weight: basePathOptions.weight || 4,
          opacity: basePathOptions.opacity ?? 0.8,
          dashArray: basePathOptions.dashArray
        })
        baseLayerRef.value.addToLayer(casing)
        pathCasingLayers.value.push(casing)
      })
    }

    // A day-colored group is a FeatureGroup of per-day polylines, so it still takes one pathLayers slot.
    // Pieces of days other than the focused one stay faded and ignore the pointer.
    const createLine = ({ latlngs, color, muted }) => L.polyline(latlngs, {
      ...basePathOptions,
      color,
      ...(muted ? { opacity: mutedOpacity(basePathOptions.opacity), interactive: false } : {}),
      dayColor: pieces ? color : null,
      muted,
      pathId: pathGroup.id || groupIndex
    })
    const polyline = pieces ? L.featureGroup(lines.map(createLine)) : createLine(lines[0])

    if (!hasFocusedHighlightedTrip.value && props.inspectionEnabled) {
      polyline.on('click', (e) => {
        emit('path-click', {
          pathData: pathGroup,
          pathIndex: groupIndex,
          event: e
        })
      })

      polyline.on('mouseover', (e) => {
        forEachLine(polyline, (line) => line.setStyle({
          weight: props.pathOptions.weight + 2,
          opacity: line.options.muted ? mutedOpacity(props.pathOptions.opacity) : 1
        }))
        emit('path-hover', {
          pathData: pathGroup,
          pathIndex: groupIndex,
          event: e
        })
      })

      polyline.on('mouseout', () => {
        resetPathStyle(polyline)
      })
    }

    baseLayerRef.value.addToLayer(polyline)
    pathLayers.value.push(polyline)
  })
}

const clearPaths = () => {
  pathLayers.value.forEach(layer => {
    baseLayerRef.value?.removeFromLayer(layer)
  })
  pathLayers.value = []
  pathCasingLayers.value.forEach(layer => {
    baseLayerRef.value?.removeFromLayer(layer)
  })
  pathCasingLayers.value = []
}

const mutedOpacity = (opacity) => Math.min(opacity ?? 0.8, MUTED_DAY_OPACITY)

const forEachLine = (layer, callback) => {
  if (typeof layer.eachLayer === 'function') {
    layer.eachLayer(callback)
    return
  }
  callback(layer)
}

// Back to the normal path style; day pieces keep their own color, and muted ones stay faded.
const resetPathStyle = (layer) => {
  forEachLine(layer, (line) => line.setStyle({
    ...props.pathOptions,
    color: line.options.dayColor || props.pathOptions.color,
    ...(line.options.muted ? { opacity: mutedOpacity(props.pathOptions.opacity) } : {})
  }))
}

const highlightPath = (pathIndex) => {
  if (pathLayers.value[pathIndex]) {
    pathLayers.value[pathIndex].setStyle({
      color: props.highlightedPathColor,
      weight: props.pathOptions.weight + 2,
      opacity: 1
    })
  }
}

const unhighlightPath = (pathIndex) => {
  if (pathLayers.value[pathIndex]) {
    resetPathStyle(pathLayers.value[pathIndex])
  }
}

const unhighlightAllPaths = () => {
  pathLayers.value.forEach(resetPathStyle)
}

// (value, locationTimezone): identical to the profile-timezone format unless "location" time mode is on.
const formatDateTimeDisplay = (dateValue, locationTimezone) =>
  timezone.formatDateTimeDisplayAt(dateValue, locationTimezone, { withSeconds: true })

const buildTripHoverContext = (tripPath, map) => {
  if (!Array.isArray(tripPath) || tripPath.length < 2 || !map?.distance) {
    return null
  }

  return buildSharedTripHoverContext(tripPath, {
    distance: (left, right) => map.distance(
      L.latLng(left.latitude, left.longitude),
      L.latLng(right.latitude, right.longitude)
    )
  })
}

const refreshTripHoverContextProjection = (context, map) => {
  if (!context || !map?.latLngToLayerPoint) return

  projectTripHoverContext(context, {
    project: (point) => map.latLngToLayerPoint(L.latLng(point.latitude, point.longitude))
  })
}

const resolveTripHoverTiming = (context, latLng, map) => {
  if (!context || !latLng || !map?.latLngToLayerPoint || !context.projectedPoints.length) {
    return null
  }

  const resolved = resolveSharedTripHoverTiming(context, latLng, {
    toProjectedPoint: (cursorLatLng) => map.latLngToLayerPoint(cursorLatLng),
    unproject: ({ x, y }) => {
      const latLngValue = map.layerPointToLatLng(L.point(x, y))
      return {
        latitude: latLngValue.lat,
        longitude: latLngValue.lng
      }
    }
  })

  if (!resolved) {
    return null
  }

  return {
    ...resolved,
    snappedLatLng: L.latLng(resolved.snappedPoint.latitude, resolved.snappedPoint.longitude)
  }
}

const buildTripHoverTooltipContent = (trip, hoverTiming) => {
  return buildTripHoverTooltipHtml(trip, hoverTiming, { formatDateTimeDisplay })
}

const showTripHoverTooltip = (tripLayer, map, trip, hoverTiming) => {
  if (!tripLayer || !map || !hoverTiming) return

  if (!tripLayer.getTooltip()) {
    tripLayer.bindTooltip('', {
      direction: 'top',
      sticky: true,
      opacity: 0.95,
      className: 'trip-hover-tooltip-container'
    })
  }

  tripLayer.setTooltipContent(buildTripHoverTooltipContent(trip, hoverTiming))
  tripLayer.openTooltip(hoverTiming.snappedLatLng)
}

const hideTripHoverTooltip = (tripLayer) => {
  if (!tripLayer) return
  tripLayer.closeTooltip()
}

// Trip-specific state
const tripPathLayer = shallowRef(null)
const tripVisualPathLayers = shallowRef([])
const tripStartMarker = shallowRef(null)
const tripEndMarker = shallowRef(null)
let tripHoverContext = null
let refreshTripHoverContext = null
let tripHoverContextMapHandler = null
let tripPopupTimeoutId = null
let tripPopupAutoHideTimeoutId = null
let tripTouchInspecting = false
let tripTouchMoveHandler = null
let tripTouchEndHandler = null
let tripContainerTouchStartHandler = null
let tripContainerTouchMoveHandler = null
let tripContainerTouchEndHandler = null
let tripContainerTouchBoundElement = null
let lastReplayEmissionKey = ''
let tripPopupMount = null
let tripStartPopupMount = null
let tripEndPopupMount = null
const replayController = createRasterPathReplayController({
  getMap: () => props.map,
  getLayerHost: () => baseLayerRef.value,
  getHighlightedTrip: () => props.highlightedTrip,
  getReplayPathPoints: () => tripHoverContext?.points,
  isVisible: () => props.visible,
  onReplayPlaying: () => {
    props.map?.closePopup?.()
    hideTripHoverTooltip(tripPathLayer.value)
  }
})

const clearTripPopupTimeout = () => {
  if (tripPopupTimeoutId) {
    clearTimeout(tripPopupTimeoutId)
    tripPopupTimeoutId = null
  }
}

const clearTripPopupAutoHideTimeout = () => {
  if (tripPopupAutoHideTimeoutId) {
    clearTimeout(tripPopupAutoHideTimeoutId)
    tripPopupAutoHideTimeoutId = null
  }
}

const clearTripHoverState = () => {
  if (tripPathLayer.value) {
    hideTripHoverTooltip(tripPathLayer.value)
  }

  if (tripHoverContextMapHandler && props.map) {
    props.map.off('zoomend', tripHoverContextMapHandler)
    props.map.off('moveend', tripHoverContextMapHandler)
  }

  tripHoverContext = null
  refreshTripHoverContext = null
  tripHoverContextMapHandler = null
}

const clearTripPopupMounts = () => {
  tripPopupMount?.unmount?.()
  tripStartPopupMount?.unmount?.()
  tripEndPopupMount?.unmount?.()
  tripPopupMount = null
  tripStartPopupMount = null
  tripEndPopupMount = null
}

const clearTripTouchInspection = ({ removeContainerListeners = false } = {}) => {
  tripTouchInspecting = false
  if (tripTouchMoveHandler && props.map) {
    props.map.off('touchmove', tripTouchMoveHandler)
  }
  if (tripTouchEndHandler && props.map) {
    props.map.off('touchend', tripTouchEndHandler)
    props.map.off('touchcancel', tripTouchEndHandler)
  }
  tripTouchMoveHandler = null
  tripTouchEndHandler = null
  if (removeContainerListeners) {
    if (tripContainerTouchBoundElement && tripContainerTouchStartHandler) {
      tripContainerTouchBoundElement.removeEventListener(
        'touchstart',
        tripContainerTouchStartHandler,
        RASTER_TOUCH_INSPECTION_LISTENER_OPTIONS
      )
    }
    if (tripContainerTouchBoundElement && tripContainerTouchMoveHandler) {
      tripContainerTouchBoundElement.removeEventListener(
        'touchmove',
        tripContainerTouchMoveHandler,
        RASTER_TOUCH_INSPECTION_LISTENER_OPTIONS
      )
    }
    if (tripContainerTouchBoundElement && tripContainerTouchEndHandler) {
      tripContainerTouchBoundElement.removeEventListener(
        'touchend',
        tripContainerTouchEndHandler,
        RASTER_TOUCH_INSPECTION_END_LISTENER_OPTIONS
      )
      tripContainerTouchBoundElement.removeEventListener(
        'touchcancel',
        tripContainerTouchEndHandler,
        RASTER_TOUCH_INSPECTION_END_LISTENER_OPTIONS
      )
    }
    tripContainerTouchStartHandler = null
    tripContainerTouchMoveHandler = null
    tripContainerTouchEndHandler = null
    tripContainerTouchBoundElement = null
  }
  props.map?.dragging?.enable?.()
}

const clearHighlightedTripLayers = () => {
  clearTripPopupTimeout()
  clearTripPopupAutoHideTimeout()
  clearTripPopupMounts()
  clearTripHoverState()
  clearTripTouchInspection({ removeContainerListeners: true })
  clearReplayMarker()

  // Stop in-progress zoom/pan animations before removing layers.
  // Leaflet can otherwise dispatch zoom animation callbacks to markers
  // that have already been detached, causing "_map is null" errors.
  props.map?.stop?.()
  props.map?.closePopup?.()

  // Leaflet scroll-wheel zoom uses a deferred timer. Rapid highlight switching
  // can remove layers before that timer fires, which then triggers zoomanim on
  // detached overlays/markers.
  const wheelZoom = props.map?.scrollWheelZoom
  if (wheelZoom?._timer) {
    clearTimeout(wheelZoom._timer)
    wheelZoom._timer = null
  }

  if (tripPathLayer.value) {
    baseLayerRef.value?.removeFromLayer(tripPathLayer.value)
    tripPathLayer.value = null
  }
  tripVisualPathLayers.value.forEach((visualLayer) => {
    baseLayerRef.value?.removeFromLayer(visualLayer)
  })
  tripVisualPathLayers.value = []
  if (tripStartMarker.value) {
    baseLayerRef.value?.removeFromLayer(tripStartMarker.value)
    tripStartMarker.value = null
  }
  if (tripEndMarker.value) {
    baseLayerRef.value?.removeFromLayer(tripEndMarker.value)
    tripEndMarker.value = null
  }
}

const emitReplayPathData = (tripPath) => {
  const replayEmission = buildReplayEmission({
    trip: props.highlightedTrip,
    tripPathPoints: tripPath,
    previousEmissionKey: lastReplayEmissionKey
  })

  if (!replayEmission.changed) {
    return
  }

  lastReplayEmissionKey = replayEmission.emissionKey
  emit('highlighted-trip-replay-data', replayEmission.payload)
}

const clearReplayMarker = () => replayController.clearReplayMarker()

const syncReplayMarker = () => {
  replayController.syncReplayMarker({
    replayState: props.replayState
  })
}

const showInspectionTooltipAtLatLng = (latlng, trip, options = {}) => {
  if (!props.inspectionEnabled || !tripPathLayer.value) {
    return null
  }

  clearTripPopupTimeout()
  clearTripPopupAutoHideTimeout()
  tripPathLayer.value?.closePopup?.()

  const hoverTiming = resolveTripHoverTiming(tripHoverContext, latlng, props.map)
  if (!hoverTiming) {
    hideTripHoverTooltip(tripPathLayer.value)
    return null
  }

  if (
    Number.isFinite(options.maxDistancePx)
    && Number.isFinite(hoverTiming.distanceSq)
    && hoverTiming.distanceSq > options.maxDistancePx * options.maxDistancePx
  ) {
    hideTripHoverTooltip(tripPathLayer.value)
    return null
  }

  showTripHoverTooltip(tripPathLayer.value, props.map, trip, hoverTiming)
  return hoverTiming
}

const resolveTouchLatLng = (event) => {
  const originalEvent = event?.originalEvent
  const touch = originalEvent?.touches?.[0] || originalEvent?.changedTouches?.[0]
  if (!touch || !props.map?.mouseEventToLatLng) {
    return event?.latlng || null
  }
  return props.map.mouseEventToLatLng(touch)
}

const resolveDomTouchLatLng = (event) => {
  const touch = event?.touches?.[0] || event?.changedTouches?.[0]
  if (!touch || !props.map?.mouseEventToLatLng) {
    return null
  }
  return props.map.mouseEventToLatLng(touch)
}

const beginTripTouchInspection = (latlng, trip, originalEvent, options = {}) => {
  const hoverTiming = showInspectionTooltipAtLatLng(latlng, trip, options)
  if (!hoverTiming) {
    return false
  }

  originalEvent?.preventDefault?.()
  originalEvent?.stopPropagation?.()
  tripTouchInspecting = true
  props.map?.dragging?.disable?.()
  return true
}

const registerTripContainerTouchInspection = (trip) => {
  const container = props.map?.getContainer?.()
  if (!container || tripContainerTouchStartHandler) {
    return
  }

  tripContainerTouchStartHandler = (event) => {
    if (!props.inspectionEnabled || !tripPathLayer.value || !tripHoverContext) {
      return
    }

    beginTripTouchInspection(resolveDomTouchLatLng(event), trip, event, {
      maxDistancePx: RASTER_TOUCH_INSPECTION_HIT_TOLERANCE_PX
    })
  }

  tripContainerTouchMoveHandler = (event) => {
    if (!tripTouchInspecting) {
      return
    }

    event?.preventDefault?.()
    showInspectionTooltipAtLatLng(resolveDomTouchLatLng(event), trip)
  }

  tripContainerTouchEndHandler = () => {
    if (!tripTouchInspecting) {
      return
    }

    tripTouchInspecting = false
    props.map?.dragging?.enable?.()
  }

  container.addEventListener('touchstart', tripContainerTouchStartHandler, RASTER_TOUCH_INSPECTION_LISTENER_OPTIONS)
  container.addEventListener('touchmove', tripContainerTouchMoveHandler, RASTER_TOUCH_INSPECTION_LISTENER_OPTIONS)
  container.addEventListener('touchend', tripContainerTouchEndHandler, RASTER_TOUCH_INSPECTION_END_LISTENER_OPTIONS)
  container.addEventListener('touchcancel', tripContainerTouchEndHandler, RASTER_TOUCH_INSPECTION_END_LISTENER_OPTIONS)
  tripContainerTouchBoundElement = container
}

const renderHighlightedTrip = (newTrip) => {
  clearHighlightedTripLayers()

  if (newTrip?.type !== 'trip' || !props.fitHighlightedTrip || props.replayState?.suppressTripPopup) {
    focusedTripKey = ''
  }

  if (!baseLayerRef.value?.isReady) {
    return
  }

  if (newTrip && newTrip.type === 'trip') {
    const highlightedData = buildHighlightedTripData({
      highlightedTrip: newTrip,
      pathData: props.pathData,
      allowPathDataFallback: props.allowPathDataTripFallback
    })
    const tripPath = highlightedData.renderedTripPoints
    if (!tripPath || tripPath.length < 2) {
      focusedTripKey = ''
      console.warn('Could not reconstruct trip path - insufficient GPS points')
      emitReplayPathData([])
      return
    }

    const coordinates = unwrapReplayLongitudes(tripPath.map(point => [point.longitude, point.latitude]))
    tripPath.forEach((point, index) => { point.longitude = coordinates[index][0] })
    const tripCoords = tripPath.map(point => [point.latitude, point.longitude])
    const tripCoordinateSegments = highlightedData.renderedTripSegments.map(segment => (
      segment.map(point => [point.latitude, point.longitude])
    ))
    const startEndpoint = highlightedData.endpointMarkers.find((marker) => marker.markerType === 'start')
    const endEndpoint = highlightedData.endpointMarkers.find((marker) => marker.markerType === 'end')
    if (startEndpoint) startEndpoint.longitude = tripPath[0].longitude
    if (endEndpoint) endEndpoint.longitude = tripPath.at(-1).longitude

    const isCarTrip = isCarMovementType(newTrip.movementType)
    // Car trips stay solid even without speed bands; the dash is what marks non-car trips.
    const visualLines = isCarTrip && props.speedBandColors
      ? tripCoordinateSegments.flatMap(segment => segment.slice(1).map((point, index) => [segment[index], point])).map((latLngs, index) => ({
          latLngs,
          color: props.speedBandColors[highlightedData.highlightedSegments.segments[index]?.speedBand] || props.speedBandColors.unknown,
          dashArray: null
        }))
      : tripCoordinateSegments.map((segment) => ({
          latLngs: segment,
          color: props.highlightedPathColor,
          dashArray: isCarTrip ? null : HIGHLIGHTED_TRIP_NON_CAR_DASH
        }))

    // Casings go first so every one of them sits under the lines.
    const casingLayers = props.outline
      ? visualLines.map((line) => createCasingPolyline(line.latLngs, {
          color: line.color,
          weight: props.highlightedPathWidth,
          dashArray: line.dashArray
        }))
      : []
    tripVisualPathLayers.value = [
      ...casingLayers,
      ...visualLines.map((line) => L.polyline(line.latLngs, {
        color: line.color,
        weight: props.highlightedPathWidth,
        opacity: 1,
        lineCap: 'round',
        lineJoin: 'round',
        interactive: false,
        ...(line.dashArray ? { dashArray: line.dashArray } : {})
      }))
    ]

    tripPathLayer.value = L.polyline(tripCoordinateSegments, {
      color: '#000000',
      weight: Math.max(HIGHLIGHTED_TRIP_RASTER_HIT_WEIGHT, props.highlightedPathWidth + PATH_OUTLINE_EXTRA_WIDTH + 8),
      opacity: 0,
      lineCap: 'round',
      lineJoin: 'round'
    })

    if (startEndpoint) {
      tripStartMarker.value = createHighlightedPathStartMarker(
        startEndpoint.latitude,
        startEndpoint.longitude,
        true,
        startEndpoint.styleOverrides || {}
      )
    }

    if (endEndpoint) {
      tripEndMarker.value = createHighlightedPathEndMarker(
        endEndpoint.latitude,
        endEndpoint.longitude,
        true,
        endEndpoint.styleOverrides || {}
      )
    }

    // Keep start/end trip markers above timeline/cluster markers.
    tripStartMarker.value?.setZIndexOffset((startEndpoint?.zIndex || HIGHLIGHTED_TRIP_START_Z_INDEX) * 10)
    tripEndMarker.value?.setZIndexOffset((endEndpoint?.zIndex || HIGHLIGHTED_TRIP_END_Z_INDEX) * 10)

    if (props.showHighlightedTripPopup) {
      tripPopupMount = mountMapPopup(
        MapInfoPopup,
        buildHighlightedTripPopupModel(newTrip, {
          formatDateTimeDisplay,
          unit: distanceUnit.value
        })
      )
    }
    tripStartPopupMount = mountMapPopup(
      MapInfoPopup,
      buildTripEndpointPopupModel(newTrip, 'start', {
        formatDateTimeDisplay,
        unit: distanceUnit.value
      })
    )
    tripEndPopupMount = mountMapPopup(
      MapInfoPopup,
      buildTripEndpointPopupModel(newTrip, 'end', {
        formatDateTimeDisplay,
        unit: distanceUnit.value
      })
    )

    tripStartMarker.value?.on('click', (e) => {
      emit('trip-marker-click', {
        tripData: newTrip,
        markerType: 'start',
        event: e
      })
    })

    tripStartMarker.value?.on('mouseover', function () {
      this.openPopup()
    })
    tripStartMarker.value?.on('mouseout', function () {
      this.closePopup()
    })

    tripEndMarker.value?.on('click', (e) => {
      emit('trip-marker-click', {
        tripData: newTrip,
        markerType: 'end',
        event: e
      })
    })

    tripEndMarker.value?.on('mouseover', function () {
      this.openPopup()
    })
    tripEndMarker.value?.on('mouseout', function () {
      this.closePopup()
    })

    tripHoverContext = buildTripHoverContext(tripPath, props.map)
    refreshTripHoverContext = () => {
      if (tripHoverContext && props.map) {
        refreshTripHoverContextProjection(tripHoverContext, props.map)
      }
    }
    refreshTripHoverContext()
    emitReplayPathData(tripPath)

    tripHoverContextMapHandler = () => {
      refreshTripHoverContext?.()
    }
    props.map?.on?.('zoomend', tripHoverContextMapHandler)
    props.map?.on?.('moveend', tripHoverContextMapHandler)
    registerTripContainerTouchInspection(newTrip)

    tripPathLayer.value.on('mousemove', (e) => {
      // While inspecting hover timing, hide the static highlighted-trip popup.
      showInspectionTooltipAtLatLng(e.latlng, newTrip)
    })

    tripPathLayer.value.on('mouseout', () => {
      hideTripHoverTooltip(tripPathLayer.value)
    })

    tripPathLayer.value.on('click', (e) => {
      e?.originalEvent?.preventDefault?.()
      e?.originalEvent?.stopPropagation?.()
      props.map?.closePopup?.()
      emit('highlighted-trip-click', {
        tripData: newTrip,
        event: e
      })
    })

    tripPathLayer.value.on('touchstart', (e) => {
      if (!props.inspectionEnabled) return
      if (!beginTripTouchInspection(resolveTouchLatLng(e), newTrip, e?.originalEvent)) return

      if (!tripTouchMoveHandler) {
        tripTouchMoveHandler = (moveEvent) => {
          if (!tripTouchInspecting) return
          moveEvent?.originalEvent?.preventDefault?.()
          showInspectionTooltipAtLatLng(resolveTouchLatLng(moveEvent), newTrip)
        }
        props.map?.on?.('touchmove', tripTouchMoveHandler)
      }

      if (!tripTouchEndHandler) {
        tripTouchEndHandler = () => {
          clearTripTouchInspection()
        }
        props.map?.on?.('touchend', tripTouchEndHandler)
        props.map?.on?.('touchcancel', tripTouchEndHandler)
      }
    })

    if (props.showHighlightedTripPopup && tripPopupMount) {
      tripPathLayer.value.bindPopup(tripPopupMount.element, {
        maxWidth: MAP_POPUP_COMPACT_MAX_WIDTH_PX,
        className: getMapPopupVariantClassName('compact', 'gp-trip-popup-container')
      })
    }
    tripStartMarker.value?.bindPopup(tripStartPopupMount.element, {
      maxWidth: MAP_POPUP_COMPACT_MAX_WIDTH_PX,
      className: getMapPopupVariantClassName('compact', 'gp-trip-popup-container')
    })
    tripEndMarker.value?.bindPopup(tripEndPopupMount.element, {
      maxWidth: MAP_POPUP_COMPACT_MAX_WIDTH_PX,
      className: getMapPopupVariantClassName('compact', 'gp-trip-popup-container')
    })

    tripVisualPathLayers.value.forEach((visualLayer) => {
      baseLayerRef.value?.addToLayer(visualLayer)
    })
    baseLayerRef.value?.addToLayer(tripPathLayer.value)
    if (tripStartMarker.value) {
      baseLayerRef.value?.addToLayer(tripStartMarker.value)
    }
    if (tripEndMarker.value) {
      baseLayerRef.value?.addToLayer(tripEndMarker.value)
    }
    syncReplayMarker()

    if (props.map) {
      const replayBounds = buildAntimeridianReplayBounds(tripCoords.map(([latitude, longitude]) => [longitude, latitude]))
      const bounds = replayBounds && L.latLngBounds(
        [replayBounds[0][1], replayBounds[0][0]],
        [replayBounds[1][1], replayBounds[1][0]]
      )
      const tripKey = getHighlightedTripKey(newTrip)
      if (bounds && props.fitHighlightedTrip && !props.replayState?.suppressTripPopup && tripKey !== focusedTripKey) {
        focusedTripKey = tripKey
        props.map.fitBounds(bounds, {
          ...toLeafletCameraPadding(getMapCameraPadding(props.map, [20, 20])),
          // Animated zoom can race with trip layer replacement when users click
          // multiple trips in quick succession, leaving detached markers in the
          // zoom animation callback queue.
          animate: false
        })
      }

      if (props.showHighlightedTripPopup) {
        tripPopupTimeoutId = setTimeout(() => {
          tripPopupTimeoutId = null
          tripPathLayer.value?.openPopup?.()
          clearTripPopupAutoHideTimeout()
          tripPopupAutoHideTimeoutId = setTimeout(() => {
            tripPopupAutoHideTimeoutId = null
            tripPathLayer.value?.closePopup?.()
          }, resolveHighlightedTripPopupAutoHideMs())
        }, 500)
      } else {
        clearTripPopupAutoHideTimeout()
      }
    }
    return
  }

  emitReplayPathData([])
}

const renderAll = () => {
  if (!baseLayerRef.value?.isReady) {
    return
  }

  renderPaths()
  renderHighlightedTrip(props.highlightedTrip)
}

watch(() => props.replayState, () => {
  syncReplayMarker()
}, { deep: true })

watch(
  () => [
    props.pathData,
    props.pathPieces,
    props.highlightedTrip,
    props.pathOptions,
    props.focusHighlightedTrip,
    props.fitHighlightedTrip,
    props.allowPathDataTripFallback,
    props.showHighlightedTripPopup,
    props.highlightedPathColor,
    props.speedBandColors,
    props.highlightedPathWidth,
    props.outline,
    distanceUnit.value
  ],
  renderAll,
  { deep: true }
)

onBeforeUnmount(() => {
  clearHighlightedTripLayers()
  if (lastReplayEmissionKey !== '') {
    emit('highlighted-trip-replay-data', { tripKey: '', points: [] })
  }
})

// Expose methods
defineExpose({
  baseLayerRef,
  pathLayers: readonly(pathLayers),
  highlightPath,
  unhighlightPath,
  unhighlightAllPaths,
  clearPaths
})
</script>
