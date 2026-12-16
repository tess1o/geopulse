<template>
  <div class="progressive-load-banner" role="status" aria-live="polite">
    <div class="progressive-load-text">
      <i class="pi pi-calendar" aria-hidden="true"></i>
      <span>{{ t('timeline.page.progressiveLoad.loaded', { loaded: loadedLabel, total: totalLabel }) }}</span>
    </div>
    <div class="progressive-load-actions">
      <Button
        :label="t('timeline.page.progressiveLoad.loadNext', { count: nextDays }, nextDays)"
        icon="pi pi-angle-double-down"
        size="small"
        :loading="loading"
        :disabled="loading"
        @click="emit('load-more')"
      />
      <Button
        :label="t('timeline.page.progressiveLoad.loadAll')"
        size="small"
        text
        :disabled="loading"
        @click="emit('load-all')"
      />
    </div>
  </div>
</template>

<script setup>
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'

defineOptions({ name: 'TimelineProgressiveLoadBanner' })

defineProps({
  loadedLabel: { type: String, required: true },
  totalLabel: { type: String, required: true },
  nextDays: { type: Number, required: true },
  loading: { type: Boolean, default: false }
})

const emit = defineEmits(['load-more', 'load-all'])
const { t } = useI18n()
</script>

<style scoped>
.progressive-load-banner {
  display: flex;
  flex: 0 0 auto;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--gp-spacing-xs) var(--gp-spacing-sm);
  margin: var(--gp-spacing-sm);
  padding: var(--gp-spacing-sm) var(--gp-spacing-md);
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-medium);
  background: var(--gp-surface-muted);
  color: var(--gp-text-secondary);
  font-size: 0.85rem;
}

.progressive-load-text {
  display: inline-flex;
  align-items: center;
  gap: var(--gp-spacing-xs);
  min-width: 0;
}

.progressive-load-actions {
  display: inline-flex;
  flex-wrap: wrap;
  gap: var(--gp-spacing-xs);
}

@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .progressive-load-actions :deep(.p-button) {
    min-height: 44px;
  }
}
</style>
