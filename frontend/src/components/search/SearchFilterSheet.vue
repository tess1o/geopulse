<template>
  <Drawer :visible="visible" position="bottom" :header="t('search.filtersButton')" :style="{ height: 'auto', maxHeight: '85dvh' }"
    @update:visible="emit('update:visible', $event)">
    <ul class="search-sheet-filters">
      <li v-for="filter in filters" :key="filter.kind">
        <button type="button" :data-filter="filter.kind" aria-haspopup="dialog" @click="emit('edit', filter.kind)">
          <i :class="filter.icon" aria-hidden="true" />
          <span class="search-sheet-text">
            {{ filter.name }}
            <span v-if="filter.value" class="search-sheet-value">{{ filter.value }}</span>
          </span>
          <i class="pi pi-chevron-right" aria-hidden="true" />
        </button>
      </li>
    </ul>
    <template #footer>
      <div class="search-sheet-actions">
        <Button v-if="filters.some(filter => filter.value)" type="button" text :label="t('search.clearFilters')" @click="emit('clear')" />
        <Button type="button" class="search-sheet-done" :label="t('search.showDays')" @click="emit('update:visible', false)" />
      </div>
    </template>
  </Drawer>
</template>

<script setup>
// The filters of the search page on phones, where a row of buttons has no room: all of them with their values.
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'
import Drawer from 'primevue/drawer'

defineProps({
  visible: Boolean,
  /** [{ kind, icon, name, value }], value only for active filters */
  filters: { type: Array, required: true }
})
const emit = defineEmits(['update:visible', 'edit', 'clear'])
const { t } = useI18n()
</script>

<style scoped>
.search-sheet-filters {
  margin: 0;
  padding: 0;
  list-style: none;
}

.search-sheet-filters li + li { border-top: 1px solid var(--gp-border); }

.search-sheet-filters button {
  display: flex;
  align-items: center;
  gap: 0.85rem;
  width: 100%;
  min-height: 3.5rem;
  padding: 0.4rem 0;
  border: 0;
  background: transparent;
  color: var(--gp-text-primary);
  font: inherit;
  font-size: 1rem;
  text-align: start;
  cursor: pointer;
}

.search-sheet-filters button:focus-visible { outline: 2px solid var(--gp-primary); outline-offset: -2px; }
.search-sheet-filters i { flex: none; color: var(--gp-text-secondary); }
.search-sheet-filters .pi-chevron-right { font-size: 0.75rem; }
.search-sheet-text { flex: 1; min-width: 0; }

.search-sheet-value {
  display: block;
  font-size: 0.875rem;
  overflow-wrap: anywhere;
  color: var(--gp-primary-text);
}

.search-sheet-actions {
  display: flex;
  gap: 0.5rem;
  padding-bottom: env(safe-area-inset-bottom);
}

.search-sheet-done { flex: 1; min-height: 2.75rem; }
</style>
