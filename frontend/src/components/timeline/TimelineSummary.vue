<template>
  <div class="timeline-summary" :aria-label="t('timeline.summary.label')">
    <span :title="t('timeline.summary.distance')"><i class="pi pi-map" aria-hidden="true" /> {{ formatDistance(summary.distance) }}</span>
    <span :title="t('timeline.summary.movingTime')"><i class="pi pi-clock" aria-hidden="true" /> {{ formatDuration(summary.movingTime) }}</span>
    <span class="timeline-summary-count">{{ t('timeline.summary.stays', { count: summary.stays }) }}</span>
    <span class="timeline-summary-count">{{ t('timeline.summary.places', { count: summary.places }) }}</span>
  </div>
</template>

<script setup>
import { useI18n } from 'vue-i18n'
import { formatDistance, formatDuration } from '@/utils/calculationsHelpers'
defineProps({ summary: { type: Object, required: true } })
const { t } = useI18n()
</script>

<style scoped>
.timeline-summary { display: flex; flex-wrap: wrap; gap: .3rem .75rem; font-size: .75rem; font-weight: 400; color: var(--gp-text-secondary); }
.timeline-summary span { white-space: nowrap; }
@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .timeline-summary { flex-wrap: nowrap; gap: .5rem; }
  .timeline-summary-count { display: none; }
}
</style>
