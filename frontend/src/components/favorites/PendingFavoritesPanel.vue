<template>
  <BaseCard v-if="hasPendingFavorites" class="pending-panel" variant="highlighted">
    <template #header>
      <div class="panel-header">
        <h3 class="panel-title">{{ t('sharing.favorites.pendingPanel.title') }}</h3>
        <div class="panel-actions">
          <Tag :value="t('sharing.favorites.pendingPanel.pendingCount', { count: pendingCount })" severity="warning" />
          <Button v-if="favoritesStore.pendingNeedsReview"
            :label="t('favoriteHistory.dialog.reviewChanges')" icon="pi pi-refresh" size="small"
            :disabled="disabled" @click="$emit('review')"/>
          <Button
            :label="t('sharing.favorites.pendingPanel.clearAll')"
            icon="pi pi-times"
            severity="secondary"
            size="small"
            outlined
            :disabled="disabled"
            @click="$emit('clear-all')"
          />
          <Button
            :label="t('sharing.favorites.pendingPanel.saveAll')"
            icon="pi pi-check"
            severity="success"
            size="small"
            :disabled="disabled || favoritesStore.pendingNeedsReview || pendingItems.some(item => item.invalid)"
            @click="$emit('save-all')"
          />
        </div>
      </div>
    </template>

    <p v-if="favoritesStore.error && !Object.keys(favoritesStore.pendingErrors).length" class="field-error" role="alert">{{ errorText(favoritesStore.error) }}</p>
    <div class="pending-list">
      <div
        v-for="item in pendingItems"
        :key="item.tempId"
        :class="['pending-item', { 'pending-error': favoritesStore.pendingErrors[item.tempId] || item.invalid }]"
      >
        <div class="item-icon">
          <i :class="item.operation === 'history' ? 'pi pi-history'
            : ['point', 'POINT'].includes(item.type) ? 'pi pi-map-marker' : 'pi pi-stop'" />
        </div>
        <div class="item-details">
          <div class="item-name">{{ item.name }} <Tag :value="t(`sharing.favorites.pendingPanel.${item.operation}`)" /></div>
          <div class="item-location">
            <span v-if="item.operation === 'add' && item.type === 'point'">
              {{ t('sharing.favorites.pendingPanel.pointLocation', { lat: item.lat.toFixed(4), lon: item.lon.toFixed(4) }) }}
            </span>
            <span v-else-if="item.operation === 'add'">
              {{ t('sharing.favorites.pendingPanel.areaLocation', {
                southWestLat: item.southWestLat.toFixed(2),
                southWestLon: item.southWestLon.toFixed(2),
                northEastLat: item.northEastLat.toFixed(2),
                northEastLon: item.northEastLon.toFixed(2)
              }) }}
            </span>
            <span v-else-if="item.operation === 'history'">{{ item.label }}</span>
            <span v-if="item.operation === 'add' && (item.validFrom || item.validUntil)" class="item-period">
              · {{ periodText(item) }}
            </span>
          </div>
          <FavoriteChangePreview v-if="item.structural" :rows="item.preview" :message="item.label"/>
          <p v-if="item.invalid" class="field-error" role="alert">{{ t(item.invalidReason || 'favoriteHistory.ux.invalidTarget') }}</p>
          <p v-if="favoritesStore.pendingErrors[item.tempId]" class="field-error" role="alert">{{ errorText(favoritesStore.pendingErrors[item.tempId]) }}</p>
        </div>
        <Button v-if="item.operation === 'add' || (item.operation === 'history' && item.type === 'SPLIT') || (item.operation === 'update' && item.structural)"
          icon="pi pi-pencil" :aria-label="t('favoriteHistory.actions.edit')" :disabled="disabled"
          size="small" text rounded @click="$emit('edit', item.tempId)"/>
        <Button
          :icon="item.operation === 'add' ? 'pi pi-trash' : 'pi pi-undo'"
          :aria-label="t('favoriteHistory.ux.removePending')"
          :disabled="disabled"
          severity="danger"
          size="small"
          text
          rounded
          @click="$emit('remove', item.tempId)"
        />
      </div>
    </div>

    <template #footer>
      <div class="footer-info">
        <i class="pi pi-info-circle" />
        <span>{{ t('sharing.favorites.pendingPanel.footerInfo') }}</span>
      </div>
    </template>
  </BaseCard>
</template>

<script setup>
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useFavoritesStore } from '@/stores/favorites'
import FavoriteChangePreview from './FavoriteChangePreview.vue'
import BaseCard from '@/components/ui/base/BaseCard.vue'
import { useFavoriteHistoryFormat } from '@/composables/useFavoriteHistoryFormat'
import Button from 'primevue/button'
import Tag from 'primevue/tag'

defineProps({ disabled: Boolean })

defineEmits(['clear-all', 'save-all', 'remove', 'edit', 'review'])

const { t } = useI18n()
const { periodText, errorText } = useFavoriteHistoryFormat()
const favoritesStore = useFavoritesStore()

const hasPendingFavorites = computed(() => favoritesStore.hasPendingFavorites)
const pendingCount = computed(() => favoritesStore.pendingCount)
const pendingItems = computed(() => favoritesStore.getAllPending)
</script>

<style scoped>
.pending-panel {
  margin-bottom: 1.5rem;
  border: 2px solid var(--p-yellow-500);
}

.panel-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
}

.panel-title {
  font-size: 1rem;
  font-weight: 600;
  color: var(--gp-text-primary);
  margin: 0;
}

.panel-actions {
  display: flex;
  gap: 0.5rem;
  align-items: center;
}

.pending-list {
  display: flex;
  flex-direction: column;
  gap: 0.75rem;
}

.pending-item {
  display: flex;
  align-items: center;
  gap: 1rem;
  padding: 0.75rem;
  background: var(--gp-surface-muted);
  border: 1px dashed var(--p-yellow-500);
  border-radius: 6px;
  transition: background-color 0.2s;
}

.pending-error { border-color: var(--p-red-500); }
.field-error { color: var(--p-red-500); }
.pending-item:hover {
  background: var(--gp-surface-muted);
}

.item-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 2.5rem;
  height: 2.5rem;
  background: var(--gp-warning-soft);
  border-radius: 50%;
  color: var(--gp-warning-text);
  font-size: 1.25rem;
}

.item-details {
  flex: 1;
  min-width: 0;
}

.item-name {
  font-weight: 600;
  color: var(--gp-text-primary);
  margin-bottom: 0.25rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.item-location {
  font-size: 0.875rem;
  color: var(--gp-text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.footer-info {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  color: var(--gp-text-secondary);
  font-size: 0.875rem;
}

.footer-info i {
  color: var(--p-blue-500);
}

/* Responsive */
@media (max-width: 768px) {
  .panel-header {
    flex-direction: column;
    align-items: flex-start;
    gap: 1rem;
  }

  .panel-actions {
    width: 100%;
    justify-content: flex-end;
  }

  .item-location {
    font-size: 0.75rem;
  }
}
</style>
