<template></template>

<script setup>
import { onBeforeUnmount, watch } from 'vue'
import L from 'leaflet'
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

const CoverageGridLayer = L.GridLayer.extend({
  createTile(coords, done) {
    const tile = L.DomUtil.create('canvas', 'leaflet-tile')
    const ratio = window.devicePixelRatio || 1
    tile.width = Math.round(COVERAGE_TILE_SIZE * ratio)
    tile.height = tile.width
    this.options.drawTile(coords, tile).then(() => done(null, tile), error => done(error, tile))
    return tile
  }
})

const tracker = createCoverageTileTracker()
let layer = null
// A layer loading behind the shown one, which replaces it once its tiles are in.
let nextLayer = null
let currentMap = null
let generation = 0

const emitState = () => {
  if (!currentMap) return
  const bounds = currentMap.getBounds()
  const keys = coverageTileKeysInView({
    west: bounds.getWest(),
    south: bounds.getSouth(),
    east: bounds.getEast(),
    north: bounds.getNorth()
  }, Math.round(currentMap.getZoom()))
  emit('state', tracker.state(keys))
}

const drawTile = async ({ x, y, z }, canvas) => {
  const tileGeneration = generation
  const grid = coverageGridForZoom(z, props.detail)
  // Tiles of an older layer are still drawn while it is shown, but say nothing about the view.
  const key = () => tileGeneration === generation ? coverageTileKey(z, x, y) : null
  tracker.started()
  emitState()
  try {
    const cells = await props.loadTile(z, x, y, grid)
    drawCoverageTile(canvas.getContext('2d'), cells, {
      z, x, y, grid,
      size: canvas.width,
      color: props.fillColor,
      minOpacity: props.minOpacity,
      maxOpacity: props.maxOpacity
    })
    tracker.settled(key(), cells.length)
  } catch (error) {
    tracker.failed(key())
    throw error
  } finally {
    emitState()
  }
}

const createLayer = () => new CoverageGridLayer({
  pane: 'overlayPane',
  tileSize: COVERAGE_TILE_SIZE,
  // Tiles are only redrawn when they load, so they are not reloaded mid-zoom.
  updateWhenZooming: false,
  drawTile
})

const removeLayers = () => {
  for (const shown of [layer, nextLayer]) {
    try {
      shown?.remove()
    } catch {
      // ignore cleanup errors
    }
  }
  layer = null
  nextLayer = null
  currentMap?.off('moveend', emitState)
  currentMap = null
  tracker.reset()
}

const showLayer = () => {
  if (!props.map || !props.visible) {
    removeLayers()
    return
  }
  if (currentMap && currentMap !== props.map) {
    removeLayers()
  }
  if (layer) return
  generation += 1
  currentMap = props.map
  currentMap.on('moveend', emitState)
  layer = createLayer().addTo(currentMap)
}

const reloadLayer = () => {
  if (!layer) {
    showLayer()
    return
  }
  generation += 1
  tracker.reset()
  nextLayer?.remove()
  const loading = createLayer().setOpacity(0)
  nextLayer = loading
  loading.once('load', () => {
    if (nextLayer !== loading) return
    layer.remove()
    layer = loading.setOpacity(1)
    nextLayer = null
  })
  loading.addTo(currentMap)
}

watch(() => [props.map, props.visible], showLayer, { immediate: true })
watch(() => [props.refreshKey, props.detail, props.fillColor, props.minOpacity, props.maxOpacity], reloadLayer)

onBeforeUnmount(removeLayers)
</script>
