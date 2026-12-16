<template>
  <section class="favorite-preview" aria-live="polite">
    <strong class="preview-title">{{ t('favoriteHistory.preview.title') }}</strong>
    <ul v-if="changes.length" class="preview-changes">
      <li v-for="(change, index) in changes" :key="index" class="preview-change">
        <div class="change-heading">
          <span class="change-name">{{ change.name }}</span>
          <Tag v-if="change.tag" :value="change.tag.label" :severity="change.tag.severity"/>
        </div>
        <ul class="change-lines">
          <li v-for="(line, lineIndex) in change.lines" :key="lineIndex">{{ line }}</li>
        </ul>
        <svg v-if="change.shapes" :viewBox="change.shapes.viewBox" class="change-shapes" role="img"
             :aria-label="t('favoriteHistory.preview.shapeLabel')">
          <polygon class="shape-before" :points="change.shapes.before"/>
          <polygon class="shape-after" :points="change.shapes.after"/>
        </svg>
      </li>
    </ul>
    <p v-if="message" class="preview-note">
      <i class="pi pi-info-circle" aria-hidden="true"></i>
      <span>{{ message }}</span>
    </p>
  </section>
</template>
<script setup>
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Tag from 'primevue/tag'
import { useFavoriteHistoryFormat } from '@/composables/useFavoriteHistoryFormat'
import { getAreaPolygonLngLat, getFavoritePointLatLng } from '@/maps/favoritesManagement/shared/favoritesManagementGeometry'
import { haversineDistanceMetersFromCoordinates } from '@/utils/geoDistance'
import { formatDistanceRounded } from '@/utils/calculationsHelpers'

/**
 * What a change does to a place, in words: for each of its names, what changes about it and which visits it is used
 * for from then on. Coordinates are not shown; a move reads as a distance and a new area shape is drawn over the old.
 */
const props = defineProps({ rows: { type: Array, default: () => [] }, message: String })
const { t } = useI18n()
const { formatBound, periodText } = useFavoriteHistoryFormat()

const time = instant => instant ? Date.parse(instant) : null

/** Visits in [from, until), a null side being open. */
const visits = (from, until) => from && until ? t('favoriteHistory.preview.visitsBetween', { from: formatBound(from), until: formatBound(until) })
  : from ? t('favoriteHistory.preview.visitsFrom', { date: formatBound(from) })
    : until ? t('favoriteHistory.preview.visitsBefore', { date: formatBound(until) }) : t('favoriteHistory.preview.visitsAll')

/** The visits the name gains or loses when its period changes. */
const periodLines = (before, after) => {
  const lines = []
  const add = (gained, from, until) => lines.push(t(`favoriteHistory.preview.${gained ? 'nowUsed' : 'noLongerUsed'}`, { visits: visits(from, until) }))
  const oldFrom = time(before.validFrom), newFrom = time(after.validFrom)
  const oldUntil = time(before.validUntil), newUntil = time(after.validUntil)
  if (oldFrom !== newFrom) {
    // An open start is the earliest of all
    if (newFrom !== null && (oldFrom === null || newFrom > oldFrom)) add(false, before.validFrom, after.validFrom)
    else add(true, after.validFrom, before.validFrom)
  }
  if (oldUntil !== newUntil) {
    // An open end is the latest of all
    if (newUntil !== null && (oldUntil === null || newUntil < oldUntil)) add(false, after.validUntil, before.validUntil)
    else add(true, before.validUntil, after.validUntil)
  }
  return lines
}

const place = row => [row.city, row.country].filter(Boolean).join(', ')
// A pending point keeps its position as lat/lon
const position = row => getFavoritePointLatLng({ latitude: row.latitude ?? row.lat, longitude: row.longitude ?? row.lon })

const shapes = (before, after) => {
  const old = getAreaPolygonLngLat(before), now = getAreaPolygonLngLat(after)
  if (!old?.length || !now?.length) return null
  const points = [...old, ...now]
  const xs = points.map(point => point[0]), ys = points.map(point => -point[1])
  const minX = Math.min(...xs), minY = Math.min(...ys)
  const width = Math.max(...xs) - minX, height = Math.max(...ys) - minY
  const pad = Math.max(width, height) * 0.08
  const ring = shape => shape.map(([x, y]) => `${x},${-y}`).join(' ')
  return { viewBox: `${minX - pad} ${minY - pad} ${width + 2 * pad} ${height + 2 * pad}`, before: ring(old), after: ring(now) }
}

const describe = ({ before, after }) => {
  if (!before && after) {
    return { name: after.name, tag: { label: t('favoriteHistory.preview.added'), severity: 'success' },
      lines: [t('favoriteHistory.preview.applies', { period: periodText(after) })] }
  }
  if (before && !after) {
    return { name: before.name, tag: { label: t('favoriteHistory.ux.removed'), severity: 'danger' },
      lines: [t('favoriteHistory.preview.noLongerUsed', { visits: visits(before.validFrom, before.validUntil) })] }
  }
  const lines = []
  if (after.name !== before.name) lines.push(t('favoriteHistory.preview.renamed', { name: before.name }))
  if (place(after) !== place(before)) {
    lines.push(t('favoriteHistory.preview.placeChanged', { before: place(before) || '—', after: place(after) || '—' }))
  }
  let drawn = null
  if (before.type === 'AREA') {
    drawn = shapes(before, after)
    if (drawn && drawn.before === drawn.after) drawn = null
    if (drawn) lines.push(t('favoriteHistory.preview.reshaped'))
  } else {
    const from = position(before), to = position(after)
    const moved = from && to ? haversineDistanceMetersFromCoordinates(from.lat, from.lng, to.lat, to.lng) : 0
    if (moved > 0) lines.push(t('favoriteHistory.preview.moved', { distance: formatDistanceRounded(moved) }))
  }
  lines.push(...periodLines(before, after))
  return lines.length ? { name: after.name, lines, shapes: drawn } : null
}

const changes = computed(() => props.rows.map(describe).filter(Boolean))
</script>
<style scoped>
.favorite-preview { display: flex; flex-direction: column; gap: .6rem; border: 1px solid var(--gp-border); background: var(--gp-surface-muted); border-radius: 8px; padding: .75rem 1rem; overflow-wrap: anywhere; }
.preview-title { font-size: .95rem; }
.preview-changes, .change-lines { list-style: none; margin: 0; padding: 0; }
.preview-changes { display: flex; flex-direction: column; gap: .6rem; }
.preview-change + .preview-change { border-top: 1px solid var(--gp-border); padding-top: .6rem; }
.change-heading { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
.change-name { font-weight: 600; }
.change-lines { margin-top: .25rem; display: flex; flex-direction: column; gap: .15rem; color: var(--gp-text-secondary); }
.change-shapes { display: block; width: 9rem; height: 6rem; margin-top: .5rem; overflow: visible; }
.change-shapes polygon { vector-effect: non-scaling-stroke; stroke-width: 2; }
.shape-before { fill: none; stroke: var(--gp-text-secondary); stroke-dasharray: 4 3; }
.shape-after { fill: var(--gp-primary); fill-opacity: .15; stroke: var(--gp-primary); }
.preview-note { display: flex; gap: .5rem; align-items: baseline; margin: 0; font-size: .875rem; color: var(--gp-text-secondary); }
</style>
