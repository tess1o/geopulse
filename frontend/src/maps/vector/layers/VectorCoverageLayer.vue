<template></template>

<script setup>
import { onBeforeUnmount, watch } from 'vue'
import {
  ensureLayer,
  hasMapLibreSource,
  hasMapLibreStyle,
  isMapLibreMap,
  nextLayerToken,
  removeLayers,
  removeSources
} from '@/maps/vector/utils/maplibreLayerUtils'
import { coverageTileUrl, registerCoverageTileDrawer } from '@/maps/vector/utils/coverageTileProtocol'
import {
  COVERAGE_TILE_SIZE,
  coverageGridForZoom,
  coverageTileKey,
  coverageTileKeysInView,
  createCoverageTileTracker,
  drawCoverageTile
} from '@/maps/shared/coverageTiles'

const props = defineProps({
  map: {
    type: Object,
    default: null
  },
  // (z, x, y, grid) => Promise of [cellX, cellY, count] cells
  loadTile: {
    type: Function,
    required: true
  },
  detail: {
    type: String,
    default: 'auto'
  },
  // A change reloads every tile, keeping the drawn ones until the new ones are in.
  refreshKey: {
    type: [Number, String],
    default: 0
  },
  visible: {
    type: Boolean,
    default: true
  },
  fillColor: {
    type: String,
    default: '#1d4ed8'
  },
  minOpacity: {
    type: Number,
    default: 0.15
  },
  maxOpacity: {
    type: Number,
    default: 0.85
  }
})

const emit = defineEmits(['state'])

// Raster tiles of 256 px are requested one zoom above the map's, which counts 512 px tiles.
const MAX_SOURCE_ZOOM = 22

const token = nextLayerToken('gp-coverage')
const sourceId = generation => `${token}-source-${generation}`
const layerId = generation => `${token}-layer-${generation}`

const tracker = createCoverageTileTracker()
let boundMap = null
let generation = 0
let shownGeneration = null
// Loads behind the shown generation and replaces it once its tiles are in.
let loadingGeneration = null

const createCanvas = (size) => {
  if (typeof OffscreenCanvas === 'function') {
    return new OffscreenCanvas(size, size)
  }
  const canvas = document.createElement('canvas')
  canvas.width = size
  canvas.height = size
  return canvas
}

const tileZoom = () => Math.min(MAX_SOURCE_ZOOM, Math.max(0, Math.round(boundMap.getZoom() + 1)))

const emitState = () => {
  if (!boundMap) return
  const bounds = boundMap.getBounds()
  emit('state', tracker.state(coverageTileKeysInView({
    west: bounds.getWest(),
    south: bounds.getSouth(),
    east: bounds.getEast(),
    north: bounds.getNorth()
  }, tileZoom())))
}

const drawTile = async ({ generation: tileGeneration, z, x, y }) => {
  const grid = coverageGridForZoom(z, props.detail)
  // Tiles of an older generation are still drawn while it is shown, but say nothing about the view.
  const key = () => tileGeneration === generation ? coverageTileKey(z, x, y) : null
  tracker.started()
  emitState()
  try {
    const cells = await props.loadTile(z, x, y, grid)
    const canvas = createCanvas(Math.round(COVERAGE_TILE_SIZE * (window.devicePixelRatio || 1)))
    drawCoverageTile(canvas.getContext('2d'), cells, {
      z, x, y, grid,
      size: canvas.width,
      color: props.fillColor,
      minOpacity: props.minOpacity,
      maxOpacity: props.maxOpacity
    })
    tracker.settled(key(), cells.length)
    return await createImageBitmap(canvas)
  } catch (error) {
    tracker.failed(key())
    throw error
  } finally {
    emitState()
  }
}

const unregisterDrawer = registerCoverageTileDrawer(token, drawTile)

const addGeneration = (tileGeneration, opacity) => {
  // Without a style yet, style.load adds the layer.
  if (!hasMapLibreStyle(boundMap) || hasMapLibreSource(boundMap, sourceId(tileGeneration))) return
  boundMap.addSource(sourceId(tileGeneration), {
    type: 'raster',
    tiles: [coverageTileUrl(token, tileGeneration)],
    tileSize: COVERAGE_TILE_SIZE,
    maxzoom: MAX_SOURCE_ZOOM
  })
  ensureLayer(boundMap, {
    id: layerId(tileGeneration),
    type: 'raster',
    source: sourceId(tileGeneration),
    paint: {
      'raster-opacity': opacity,
      'raster-fade-duration': 0,
      'raster-resampling': 'nearest'
    }
  })
}

const removeGeneration = (targetMap, tileGeneration) => {
  if (tileGeneration === null) return
  removeLayers(targetMap, [layerId(tileGeneration)])
  removeSources(targetMap, [sourceId(tileGeneration)])
}

const onSourceData = (event) => {
  if (loadingGeneration === null || event?.sourceId !== sourceId(loadingGeneration)) return
  if (!boundMap.isSourceLoaded(sourceId(loadingGeneration))) return
  boundMap.setPaintProperty(layerId(loadingGeneration), 'raster-opacity', 1)
  removeGeneration(boundMap, shownGeneration)
  shownGeneration = loadingGeneration
  loadingGeneration = null
}

// A new base style drops every source and layer.
const onStyleLoad = () => {
  removeGeneration(boundMap, loadingGeneration)
  removeGeneration(boundMap, shownGeneration)
  loadingGeneration = null
  generation += 1
  tracker.reset()
  shownGeneration = generation
  addGeneration(shownGeneration, 1)
}

const clearLayer = () => {
  const targetMap = boundMap
  if (!targetMap) return
  targetMap.off('moveend', emitState)
  targetMap.off('sourcedata', onSourceData)
  targetMap.off('style.load', onStyleLoad)
  removeGeneration(targetMap, loadingGeneration)
  removeGeneration(targetMap, shownGeneration)
  shownGeneration = null
  loadingGeneration = null
  boundMap = null
  tracker.reset()
}

const showLayer = () => {
  if (!isMapLibreMap(props.map) || !props.visible) {
    clearLayer()
    return
  }
  if (boundMap && boundMap !== props.map) {
    clearLayer()
  }
  if (boundMap) return
  boundMap = props.map
  boundMap.on('moveend', emitState)
  boundMap.on('sourcedata', onSourceData)
  boundMap.on('style.load', onStyleLoad)
  generation += 1
  shownGeneration = generation
  addGeneration(shownGeneration, 1)
}

const reloadLayer = () => {
  if (!boundMap || shownGeneration === null || !hasMapLibreSource(boundMap, sourceId(shownGeneration))) {
    showLayer()
    return
  }
  removeGeneration(boundMap, loadingGeneration)
  generation += 1
  tracker.reset()
  loadingGeneration = generation
  addGeneration(loadingGeneration, 0)
}

watch(() => [props.map, props.visible], showLayer, { immediate: true })
watch(() => [props.refreshKey, props.detail, props.fillColor, props.minOpacity, props.maxOpacity], reloadLayer)

onBeforeUnmount(() => {
  clearLayer()
  unregisterDrawer()
})
</script>
