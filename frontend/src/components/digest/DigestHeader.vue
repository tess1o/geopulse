<template>
  <div class="digest-header">
    <div class="digest-header-main">
      <!-- Period Type Toggle -->
      <div class="period-toggle" role="group" :aria-label="t('analytics.digest.heatmap.periodAriaLabel')">
        <Button
          :label="t('analytics.digest.header.monthly')"
          icon="pi pi-calendar"
          :class="['toggle-btn', { active: viewMode === 'monthly' }]"
          text
          @click="setViewMode('monthly')"
        />
        <Button
          :label="t('analytics.digest.header.yearly')"
          icon="pi pi-calendar-clock"
          :class="['toggle-btn', { active: viewMode === 'yearly' }]"
          text
          @click="setViewMode('yearly')"
        />
      </div>

      <!-- Period Navigation -->
      <div class="period-navigation">
        <Button
          icon="pi pi-chevron-left"
          @click="previousPeriod"
          outlined
          size="small"
          class="nav-btn"
        />

        <div class="period-display">
          <i :class="viewMode === 'monthly' ? 'pi pi-calendar' : 'pi pi-calendar-clock'"></i>
          <span>{{ displayPeriod }}</span>
        </div>

        <!-- On phones the selects take the place of the period label -->
        <div class="mobile-period-selector">
          <select v-model="selectedYear" @change="onYearChange" class="period-select">
            <option v-for="year in availableYears" :key="year" :value="year">
              {{ year }}
            </option>
          </select>

          <select
            v-if="viewMode === 'monthly'"
            v-model="selectedMonth"
            @change="onMonthChange"
            class="period-select"
          >
            <option v-for="(monthName, index) in monthNames" :key="index" :value="index + 1">
              {{ monthName }}
            </option>
          </select>
        </div>

        <Button
          icon="pi pi-chevron-right"
          @click="nextPeriod"
          :disabled="isCurrentPeriod"
          outlined
          size="small"
          class="nav-btn"
        />
      </div>

      <!-- Quick Year Jump (Mobile Hidden) -->
      <div class="quick-years" v-if="viewMode === 'monthly'">
        <Button
          v-for="year in recentYears"
          :key="year"
          :label="String(year)"
          @click="jumpToYear(year)"
          :outlined="year !== selectedYear"
          size="small"
          class="year-btn"
        />
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'
import { useTimezone } from '@/composables/useTimezone'
import { useLocale } from '@/composables/useLocale'

const { t } = useI18n()
const timezone = useTimezone()
const { locale } = useLocale()

const props = defineProps({
  viewMode: {
    type: String,
    default: 'monthly',
    validator: (value) => ['monthly', 'yearly'].includes(value)
  },
  year: {
    type: Number,
    required: true
  },
  month: {
    type: Number,
    default: null
  }
})

const emit = defineEmits(['update:viewMode', 'update:year', 'update:month', 'period-changed'])

const selectedYear = ref(props.year)
const selectedMonth = ref(props.month || timezone.now().month() + 1)

/**
 * Locale-aware month names via dayjs (its global locale is switched by `useLocale().setLocale()`).
 * Depending on `locale.value` here is what forces a recompute on language switch -- dayjs's own
 * locale mutation isn't itself a reactive dependency Vue can track.
 */
const monthNames = computed(() => {
  void locale.value
  return Array.from({ length: 12 }, (_, index) => timezone.now().date(1).month(index).format('MMMM'))
})

const availableYears = computed(() => {
  const currentYear = timezone.now().year()
  // The arrows can go back past 2020, and the selects must still show that year.
  const firstYear = Math.min(2020, selectedYear.value)
  const years = []
  for (let year = firstYear; year <= currentYear; year++) {
    years.push(year)
  }
  return years.reverse()
})

const recentYears = computed(() => {
  const currentYear = timezone.now().year()
  return [currentYear, currentYear - 1, currentYear - 2].filter(year => year >= 2020)
})

const displayPeriod = computed(() => {
  if (props.viewMode === 'monthly') {
    const monthName = monthNames.value[selectedMonth.value - 1]
    return `${monthName} ${selectedYear.value}`
  } else {
    return `${selectedYear.value}`
  }
})

const isCurrentPeriod = computed(() => {
  const now = timezone.now()
  if (props.viewMode === 'monthly') {
    return selectedYear.value === now.year() && selectedMonth.value === (now.month() + 1)
  } else {
    return selectedYear.value === now.year()
  }
})

const setViewMode = (newMode) => {
  if (newMode === props.viewMode) return
  emit('update:viewMode', newMode)
  emit('period-changed', {
    viewMode: newMode,
    year: selectedYear.value,
    month: newMode === 'monthly' ? selectedMonth.value : null
  })
}

const previousPeriod = () => {
  if (props.viewMode === 'monthly') {
    if (selectedMonth.value === 1) {
      selectedMonth.value = 12
      selectedYear.value--
    } else {
      selectedMonth.value--
    }
  } else {
    selectedYear.value--
  }
  emitChange()
}

const nextPeriod = () => {
  if (!isCurrentPeriod.value) {
    if (props.viewMode === 'monthly') {
      if (selectedMonth.value === 12) {
        selectedMonth.value = 1
        selectedYear.value++
      } else {
        selectedMonth.value++
      }
    } else {
      selectedYear.value++
    }
    emitChange()
  }
}

const jumpToYear = (year) => {
  selectedYear.value = year
  emitChange()
}

const onYearChange = () => {
  emitChange()
}

const onMonthChange = () => {
  emitChange()
}

const emitChange = () => {
  emit('update:year', selectedYear.value)
  emit('update:month', selectedMonth.value)
  emit('period-changed', {
    viewMode: props.viewMode,
    year: selectedYear.value,
    month: props.viewMode === 'monthly' ? selectedMonth.value : null
  })
}

watch(() => props.year, (newYear) => {
  selectedYear.value = newYear
})

watch(() => props.month, (newMonth) => {
  if (newMonth) {
    selectedMonth.value = newMonth
  }
})
</script>

<style scoped>
.digest-header {
  background: color-mix(in srgb, var(--gp-surface-card) 90%, var(--gp-primary));
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-large);
  padding: var(--gp-spacing-lg);
  margin-bottom: var(--gp-spacing-xl);
}

.digest-header-main {
  display: flex;
  align-items: center;
  gap: var(--gp-spacing-lg);
  flex-wrap: wrap;
}

.period-toggle {
  display: flex;
  padding: 3px;
  border: 1px solid var(--gp-border);
  border-radius: 10px;
  background: var(--gp-surface-muted);
  flex-shrink: 0;
}

.toggle-btn {
  font-weight: 600;
  color: var(--gp-text-secondary);
  padding: .45rem .65rem;
}

.toggle-btn.active { color: white; background: var(--gp-primary); }

.period-navigation {
  display: flex;
  align-items: center;
  gap: var(--gp-spacing-md);
  flex: 1;
  justify-content: center;
}

.nav-btn {
  width: 36px;
  height: 36px;
}

.period-display {
  display: flex;
  align-items: center;
  gap: var(--gp-spacing-sm);
  font-size: 1.25rem;
  font-weight: 700;
  color: var(--gp-text-primary);
  min-width: 180px;
  justify-content: center;
}

.period-display i {
  color: var(--gp-primary);
}

.quick-years {
  display: flex;
  gap: var(--gp-spacing-sm);
  flex-shrink: 0;
}

.year-btn {
  font-weight: 600;
  min-width: 60px;
}

/* Mobile Period Selector */
.mobile-period-selector {
  display: none;
  flex: 1;
  min-width: 0;
  gap: var(--gp-spacing-sm);
}

.period-select {
  flex: 1;
  min-width: 0;
  padding: var(--gp-spacing-sm) var(--gp-spacing-md);
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-medium);
  background: var(--gp-surface-card);
  color: var(--gp-text-primary);
  font-size: 1rem;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.2s ease;
}

.period-select:hover {
  border-color: var(--gp-primary);
}

.period-select:focus {
  outline: none;
  border-color: var(--gp-primary);
  box-shadow: 0 0 0 3px rgba(59, 130, 246, 0.1);
}

/* Responsive Design */
@media (max-width: 768px) {
  .digest-header {
    padding: var(--gp-spacing-md);
    margin-bottom: var(--gp-spacing-lg);
  }

  .digest-header-main {
    gap: var(--gp-spacing-md);
  }

  .period-toggle {
    order: 1;
    width: 100%;
  }

  .toggle-btn { flex: 1; }

  .period-navigation {
    order: 2;
    flex: 1 1 100%;
    min-width: 0;
    gap: var(--gp-spacing-sm);
  }

  .nav-btn {
    flex-shrink: 0;
    width: 2.75rem;
    height: 2.75rem;
  }

  .period-select {
    height: 2.75rem;
  }

  .period-display {
    display: none;
  }

  .quick-years {
    display: none;
  }

  .mobile-period-selector {
    display: flex;
  }
}
</style>
