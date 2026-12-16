<template>
  <BaseCard class="favorite-history-card">
    <template #header>
      <div class="history-card-header">
        <h3 class="history-card-title">
          <i class="pi pi-history" aria-hidden="true"></i>
          {{ t('favoriteHistory.card.title') }}
        </h3>
        <Button v-if="canEdit"
                :label="t('favoriteHistory.card.manage')"
                icon="pi pi-pencil"
                size="small"
                outlined
                @click="emit('manage')"/>
      </div>
    </template>

    <p class="history-card-note">
      {{ t('favoriteHistory.card.thisVersionNote', { name: current?.name, period: periodText(current) }) }}
    </p>
    <ol class="history-card-list">
      <template v-for="entry in entries" :key="entry.key">
        <li v-if="entry.gap" class="history-card-gap">
          {{ t('favoriteHistory.dialog.gap', { from: formatBound(entry.gap.from), until: formatBound(entry.gap.until) }) }}
        </li>
        <li v-else class="history-card-version" :class="{ current: entry.version.id === currentId }">
          <RouterLink v-if="entry.version.id !== currentId"
                      :to="`/app/place-details/favorite/${entry.version.id}`"
                      class="history-card-name">{{ entry.version.name }}</RouterLink>
          <span v-else class="history-card-name" aria-current="page">{{ entry.version.name }}</span>
          <Tag :value="t(`favoriteHistory.statusName.${entry.version.status}`)" :severity="statusSeverity(entry.version.status)"/>
          <span class="history-card-period">
            {{ periodText(entry.version) }}<template v-if="statusText(entry.version, history.versions)"> · {{ statusText(entry.version, history.versions) }}</template>
          </span>
        </li>
      </template>
    </ol>
  </BaseCard>
</template>

<script setup>
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'
import Tag from 'primevue/tag'
import BaseCard from '@/components/ui/base/BaseCard.vue'
import { useFavoriteHistoryFormat } from '@/composables/useFavoriteHistoryFormat'
import { gapsOf, statusSeverity } from '@/utils/favoriteHistory'

/**
 * The versions of the place a favorite belongs to, on that favorite's page: when each applied, with links to the
 * others. The page's visits and statistics are this version's only.
 */
const props = defineProps({
  history: { type: Object, required: true },
  currentId: { type: Number, required: true },
  canEdit: { type: Boolean, default: false }
})
const emit = defineEmits(['manage'])

const { t } = useI18n()
const { formatBound, periodText, statusText } = useFavoriteHistoryFormat()
const current = computed(() => props.history.versions.find(version => version.id === props.currentId))

const entries = computed(() => {
  const versions = props.history.versions || []
  const gaps = gapsOf(versions)
  const list = []
  versions.forEach((version, index) => {
    list.push({ key: `version-${version.id}`, version })
    const gap = gaps.find(candidate => candidate.from === version.validUntil)
    if (gap && index + 1 < versions.length) list.push({ key: `gap-${gap.from}`, gap })
  })
  return list
})
</script>

<style scoped>
.history-card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 0.75rem;
  flex-wrap: wrap;
}

.history-card-title {
  margin: 0;
  font-size: 1rem;
  display: flex;
  align-items: center;
  gap: 0.5rem;
}

.history-card-note {
  margin: 0 0 0.75rem;
  color: var(--gp-text-secondary);
  font-size: 0.85rem;
}

.history-card-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.history-card-version {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  flex-wrap: wrap;
}

.history-card-version.current .history-card-name {
  font-weight: 600;
}

.history-card-period,
.history-card-gap {
  color: var(--gp-text-secondary);
  font-size: 0.85rem;
}

.history-card-gap {
  padding-left: 1rem;
  border-left: 2px dashed var(--gp-border);
}
</style>
