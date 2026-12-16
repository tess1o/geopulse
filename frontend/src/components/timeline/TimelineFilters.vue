<template>
  <button type="button" class="timeline-filter-button"
    :aria-label="t('timeline.filters.label')" :aria-expanded="open" aria-haspopup="dialog"
    @click="toggle">
    <i class="pi pi-filter" aria-hidden="true" />
    <span v-if="filters.activeCount" class="timeline-filter-count">{{ filters.activeCount }}</span>
  </button>
  <Popover ref="popover" @show="open = true" @hide="open = false">
    <div class="timeline-filter-panel" role="group" :aria-label="t('timeline.filters.label')">
      <label v-for="[key, label] in toggles" :key="key" class="timeline-filter-toggle">
        <input v-model="filters[key]" type="checkbox" /> {{ t(label) }}
      </label>
      <label for="timeline-filter-search">{{ t('timeline.filters.search') }}</label>
      <InputText id="timeline-filter-search" v-model="filters.query" type="search" :placeholder="t('timeline.filters.placeholder')" />
      <Button :label="t('timeline.filters.clear')" text @click="filters.clear()" />
    </div>
  </Popover>
</template>

<script setup>
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import Popover from 'primevue/popover'
import { useTimelineFiltersStore } from '@/stores/timelineFilters'
const { t } = useI18n()
const filters = useTimelineFiltersStore()
const popover = ref(null)
const open = ref(false)
const toggles = [['showStays', 'timeline.filters.stays'], ['showTrips', 'timeline.filters.trips'], ['showDataGaps', 'timeline.filters.dataGaps']]
const toggle = event => popover.value.toggle(event)
</script>

<style scoped>
.timeline-filter-button { position: relative; display: inline-flex; align-items: center; justify-content: center; flex-shrink: 0; width: 1.5rem; height: 1.5rem; padding: 0; border: 0; border-radius: var(--gp-radius-small); background: transparent; color: var(--gp-text-secondary); cursor: pointer; }
.timeline-filter-button:hover { color: var(--gp-primary); }
.timeline-filter-button:focus-visible { outline: 2px solid var(--gp-primary); outline-offset: 2px; }
.timeline-filter-count { position: absolute; top: -.2rem; right: -.3rem; padding: 0 .2rem; border-radius: var(--gp-radius-pill); background: var(--gp-primary); color: white; font-size: .6rem; }
@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .timeline-filter-button::after { content: ''; position: absolute; top: 50%; left: 50%; width: 44px; height: 44px; transform: translate(-50%, -50%); }
}
.timeline-filter-panel { display: flex; flex-direction: column; gap: .5rem; max-width: min(18rem, 80vw); }
.timeline-filter-toggle { display: flex; align-items: center; gap: .5rem; min-height: 44px; cursor: pointer; }
.timeline-filter-toggle input { accent-color: var(--gp-primary); width: 1.2rem; height: 1.2rem; }
</style>
