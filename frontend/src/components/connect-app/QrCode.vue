<template>
  <!-- Always dark on white: scanners need it in the dark theme too. -->
  <svg class="qr-code" :viewBox="`0 0 ${qr.size} ${qr.size}`" shape-rendering="crispEdges" role="img" :aria-label="label">
    <rect width="100%" height="100%" fill="#fff" />
    <path :d="path" fill="#000" />
  </svg>
</template>

<script setup>
import { computed } from 'vue'
import { encode } from 'uqr'

const props = defineProps({
  text: { type: String, required: true },
  label: { type: String, required: true }
})

// Four modules of white around the code, as the standard asks.
const qr = computed(() => encode(props.text, { ecc: 'M', border: 4 }))
const path = computed(() => qr.value.data
  .flatMap((row, y) => row.map((dark, x) => (dark ? `M${x} ${y}h1v1h-1z` : '')))
  .join(''))
</script>

<style scoped>
.qr-code {
  display: block;
  width: min(100%, 15rem);
  aspect-ratio: 1;
  border-radius: var(--gp-radius-medium);
}
</style>
