<template>
  <component
    :is="activeComponent"
    :map="map"
    :load-tile="loadTile"
    :detail="detail"
    :refresh-key="refreshKey"
    :visible="visible"
    :fill-color="fillColor"
    :min-opacity="minOpacity"
    :max-opacity="maxOpacity"
    @state="emit('state', $event)"
  />
</template>

<script setup>
import { computed } from 'vue'
import RasterCoverageLayer from '@/maps/raster/layers/RasterCoverageLayer.vue'
import { getVectorEngine } from '@/maps/runtime/vectorEngineRegistry'
import { MAP_RENDER_MODES, resolveMapEngineModeFromInstance } from '@/maps/contracts/mapContracts'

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
  // A COVERAGE_DETAIL_LEVELS key
  detail: {
    type: String,
    default: 'auto'
  },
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

// { loading, error, empty } for the tiles in view
const emit = defineEmits(['state'])

const mapMode = computed(() => resolveMapEngineModeFromInstance(props.map, MAP_RENDER_MODES.RASTER))
const activeComponent = computed(() => mapMode.value === MAP_RENDER_MODES.VECTOR ? getVectorEngine().VectorCoverageLayer : RasterCoverageLayer)
</script>
