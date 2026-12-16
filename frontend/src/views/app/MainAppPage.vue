<template>
  <AppLayout variant="app" padding="none" class="main-app-layout" :class="{ 'main-app-layout--timeline': isTimelinePage }">
    <template #navbar>
      <AppNavbarWithDatePicker @date-change="handleDateChange" @navigate="handleNavigate">
        <template #end-before>
          <!-- Location Search Bar -->
          <LocationSearchBar v-if="shouldShowSearch" class="navbar-search" />

          <Button
            v-if="shouldShowSearch"
            icon="pi pi-search"
            :aria-label="t('ui.mainApp.searchAria')"
            class="mobile-search-btn"
            outlined
            @click="mobileSearchVisible = true"
          />

          <!-- Share button - only show on Timeline page -->
          <Button
            v-if="isTimelinePage"
            :label="t('ui.mainApp.shareLabel')"
            :aria-label="t('ui.mainApp.shareAria')"
            :title="t('ui.mainApp.shareAria')"
            icon="pi pi-share-alt"
            @click="showShareDialog"
            outlined
            class="share-btn timeline-share-btn"
          />
          <Button
            v-if="isTimelinePage"
            v-tooltip.bottom="t('ui.mainApp.reconstructTooltip')"
            :label="t('ui.mainApp.reconstructLabel')"
            :aria-label="t('ui.mainApp.reconstructAria')"
            :title="t('ui.mainApp.reconstructAria')"
            icon="pi pi-map"
            @click="requestTimelineReconstruction"
            outlined
            class="share-btn timeline-reconstruct-btn"
          />
        </template>
      </AppNavbarWithDatePicker>
    </template>

    <router-view v-slot="{ Component }">
      <keep-alive include="TimelinePage">
        <component :is="Component" :key="route.path" />
      </keep-alive>
    </router-view>

    <Dialog v-model:visible="mobileSearchVisible" modal :header="t('ui.mainApp.searchAria')"
      :style="{ width: '36rem', maxWidth: 'calc(100vw - 2rem)' }" :draggable="false">
      <LocationSearchBar v-if="mobileSearchVisible" @select="mobileSearchVisible = false" />
    </Dialog>

  </AppLayout>
</template>

<script setup>
import { ref, watch, onMounted, computed, provide, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { storeToRefs } from 'pinia'
import { useTimezone } from '@/composables/useTimezone'

// New Layout Components
import AppLayout from '@/components/ui/layout/AppLayout.vue'
import AppNavbarWithDatePicker from '@/components/ui/layout/AppNavbarWithDatePicker.vue'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import LocationSearchBar from '@/components/search/LocationSearchBar.vue'

// Stores
import { useDateRangeStore } from '@/stores/dateRange'
import { useAuthStore } from '@/stores/auth'
import { readCachedUserProfile } from '@/utils/userProfileCache'

// Composables
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const timezone = useTimezone()

// Pinia store
const dateRangeStore = useDateRangeStore()
const authStore = useAuthStore()
const { dateRange: dates } = storeToRefs(dateRangeStore)
const { defaultDateRangePreset } = storeToRefs(authStore)

// Reactive state
const mobileSearchVisible = ref(false)
const shareDialogVisible = ref(false)
const timelineReconstructionRequestToken = ref(0)
const isUpdatingUrl = ref(false)

// Computed
const isTimelinePage = computed(() => route.path === '/app/timeline')
const shouldShowSearch = computed(() => route.path === '/app/timeline' || route.path === '/app/dashboard' || route.path === '/app/timeline-reports')

// Provide share dialog state for child components
provide('shareDialogVisible', shareDialogVisible)
provide('timelineReconstructionRequestToken', timelineReconstructionRequestToken)

// Methods
const handleDateChange = (dateRange) => {
  // Additional logic if needed
}

const handleNavigate = (item) => {
  // Additional logic if needed
}

const showShareDialog = () => {
  // Open share dialog via provided state
  shareDialogVisible.value = true
}

const requestTimelineReconstruction = () => {
  timelineReconstructionRequestToken.value += 1
}

const getRangeForDefaultPreset = () => {
  const preset = defaultDateRangePreset.value || readCachedUserProfile().defaultDateRangePreset || ''

  switch (preset) {
    case 'yesterday':
      return timezone.getYesterdayRangeUtc()
    case 'lastWeek':
      return timezone.getLastWeekRange()
    case 'lastMonth':
      return timezone.getLastMonthRange()
    case 'today':
    default:
      return timezone.getTodayRangeUtc()
  }
}

const initializeDateRangeFromQuery = () => {
  const defaultRange = getRangeForDefaultPreset()
  const startFromQuery = timezone.parseUrlDate(route.query.start, false);
  const endFromQuery = timezone.parseUrlDate(route.query.end, true);

  const startDate = timezone.isValidDate(startFromQuery) ? startFromQuery : defaultRange.start;
  const endDate = timezone.isValidDate(endFromQuery) ? endFromQuery : defaultRange.end;

  dateRangeStore.setDateRange([startDate, endDate]);
}

// Initialize date range on mount
onMounted(() => {
  initializeDateRangeFromQuery()
})

// Watchers
watch(() => route.fullPath, () => {
  mobileSearchVisible.value = false
})

// Watch for query parameter changes to update date range
watch(() => route.query, (newQuery, oldQuery) => {
  // Skip if we just updated the URL ourselves
  if (isUpdatingUrl.value) return

  // Only update if start or end changed
  if (newQuery.start !== oldQuery?.start || newQuery.end !== oldQuery?.end) {
    const startFromQuery = timezone.parseUrlDate(newQuery.start, false)
    const endFromQuery = timezone.parseUrlDate(newQuery.end, true)

    if (timezone.isValidDate(startFromQuery) && timezone.isValidDate(endFromQuery)) {
      // Check if these dates are different from current store values to prevent circular updates
      const currentStart = dateRangeStore.startDate
      const currentEnd = dateRangeStore.endDate

      // Only update if actually different
      if (startFromQuery !== currentStart || endFromQuery !== currentEnd) {
        dateRangeStore.setDateRange([startFromQuery, endFromQuery])
      }
    }
  }
}, { deep: true })

// Watch date range changes to update URL
watch(dates, (newValue) => {
  if (newValue && timezone.isValidDateRange(newValue)) {
    const [newStartDate, newEndDate] = newValue;

    const newStart = timezone.formatUrlDate(newStartDate);
    const newEnd = timezone.formatUrlDate(newEndDate);

    if (route.query.start !== newStart || route.query.end !== newEnd) {
      isUpdatingUrl.value = true
      router.replace({
        query: {
          ...route.query,
          start: newStart,
          end: newEnd,
        },
      });
      nextTick(() => {
        isUpdatingUrl.value = false
      })
    }
  }
}, { deep: true });
</script>

<style scoped>
.main-app-layout.main-app-layout--timeline {
  height: 100dvh;
  min-height: 0;
  box-sizing: border-box;
  /* The map runs to the screen edge; the timeline sheet keeps its own content clear of the home indicator. */
  padding-bottom: 0;
}

.main-app-layout :deep(.gp-app-main) {
  min-height: 0;
}

.main-app-layout.main-app-layout--timeline.gp-app-layout--padding-none :deep(.gp-app-main) {
  padding: 0;
  overflow: hidden;
}

.mobile-search-btn {
  display: none;
}

/* Navbar search styling */
.navbar-search {
  max-width: 400px;
  min-width: 300px;
  flex: 1;
}

.navbar-search :deep(.location-search) {
  max-width: 100%;
}

.navbar-search :deep(.p-autocomplete-input) {
  padding: 0.5rem 0.75rem;
  font-size: 0.9rem;
  height: 38px;
}

/* Share button styling */
.share-btn {
  flex-shrink: 0;
}

/* Medium screens - reduce search bar width */
@media (min-width: 1024px) and (max-width: 1280px) {
  .navbar-search {
    min-width: 250px;
    max-width: 300px;
  }
}

/* Tablet - more compact search */
@media (max-width: 1024px) {
  .navbar-search {
    min-width: 200px;
    max-width: 250px;
  }

  .navbar-search :deep(.p-autocomplete-input) {
    padding: 0.4rem 0.6rem;
    font-size: 0.85rem;
    height: 36px;
  }
}

/* Tablet desktop - prevent navbar controls from wrapping into the tab row */
@media (min-width: 769px) and (max-width: 971px) {
  .navbar-search {
    display: none;
  }

  .share-btn :deep(.p-button-label) {
    display: none;
  }

  .share-btn {
    width: 2.25rem;
    height: 2.25rem;
    padding: 0;
    flex: 0 0 2.25rem;
  }

  .timeline-reconstruct-btn,
  .timeline-share-btn {
    min-width: 2.25rem;
  }
}

/* Mobile and phone landscape - keep the navbar to one row */
@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .navbar-search,
  .timeline-reconstruct-btn,
  .timeline-share-btn {
    display: none;
  }

  .mobile-search-btn {
    display: inline-flex;
    width: 44px;
    height: 44px;
    padding: 0;
    flex: 0 0 44px;
  }
}
</style>
