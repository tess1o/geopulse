<template>
  <div class="timeline-page">
    <Message v-if="matchingTripWorkspace" severity="info" :closable="false" class="trip-workspace-banner">
      <div class="trip-workspace-banner-content">
        <span>
          {{ t('timeline.page.workspaceBanner.lead') }}
          <strong>{{ matchingTripWorkspace.name }}</strong>
        </span>
        <Button
          :label="t('timeline.page.workspaceBanner.openPlanner')"
          icon="pi pi-briefcase"
          size="small"
          outlined
          @click="openMatchingTripWorkspace"
        />
      </div>
    </Message>

    <!-- Large Dataset Warning -->
    <TimelineLargeDatasetWarning
      v-if="showLargeDatasetWarning"
      :totalItems="datasetCounts.totalItems"
      :stays="datasetCounts.stays"
      :trips="datasetCounts.trips"
      :dataGaps="datasetCounts.dataGaps"
      @force-load="handleForceLoad"
    />

    <!-- Normal Timeline View -->
    <template v-else>
      <TimelineSplitLayout
        ref="timelineSplitLayoutRef"
        :show-date-navigation="selectedDayKeys.length > 0"
        :date-label="selectedDateLabel"
        :can-navigate-next="canNavigateNext"
        :collapsed-label="t('timeline.layout.collapsedLabel')"
        :expanded-label="t('timeline.layout.expandedLabel')"
        :resizable="true"
        :swipe-navigation="true"
        @navigate-date="navigateTimelineRange"
        @layout-resize="triggerMapResize"
      >
        <template #handle-extra>
          <FocusedDayChip :day-colors="dayColors" />
        </template>

        <template #handle-actions>
          <Button
            icon="pi pi-ellipsis-v"
            text
            rounded
            class="timeline-actions-menu-button"
            :aria-label="t('timeline.page.actions.menu')"
            :title="t('timeline.page.actions.menu')"
            aria-haspopup="true"
            aria-controls="timeline-actions-menu"
            @click="toggleTimelineActionsMenu"
          />
          <Menu id="timeline-actions-menu" ref="timelineActionsMenuRef" :model="timelineActionItems" popup />
        </template>

        <template #map>
          <div v-if="mapNoData && !manualTimelineGeometry && !mapDataLoading" class="loading-messages" :role="mapLoadError ? 'alert' : null">
            <template v-if="mapLoadError">
              <span>{{ t('timeline.page.mapLoadFailed') }}</span>
              <span class="load-error-detail">{{ mapLoadError }}</span>
              <Button :label="t('timeline.page.retry')" icon="pi pi-refresh" size="small" @click="handleTimelineRetry" />
            </template>
            <template v-else>{{ t('timeline.page.map.noData') }}</template>
          </div>
          <div v-if="mapDataLoading" class="loading-messages">
            <ProgressSpinner />
          </div>
          <TimelineMap
              v-if="mapPreferencesLoaded"
              v-show="(!mapNoData || manualTimelineGeometry) && !mapDataLoading"
              ref="mapViewRef"
              @reconstruct-range="openTimelineReconstructionDialog"
              :pathData="activePathData"
              :raw-path-data="pathData"
              :matched-trip-ids="matchedTripIds"
              :map-matching-status-text="mapMatchingStatusText"
              :timelineData="filteredTimelineData"
              :weather-samples="weatherSamples"
              :favoritePlaces="favoritePlaces"
              :currentLocation="currentLocation"
              :showCurrentLocation="timeframeIncludesToday"
              :custom-tile-url="customMapTileUrl"
              :custom-style-url="customMapStyleUrl"
              :map-render-mode="mapRenderMode"
              :panoramax-available="panoramaxAvailable"
              :panoramax-endpoint="panoramaxEndpoint"
              :enable-trip-replay="true"
              :enable3d-buildings-by-default="enable3dBuildingsByDefault"
              :read-only="demoReadOnly"
              @timeline-marker-click="handleTimelineMarkerClick"
              @highlighted-path-click="handleHighlightedPathClick"
              @day-colors-change="dayColors = $event"
              @edit-favorite="handleEditFavorite"
              @delete-favorite="handleFavoriteDelete"
          />
        </template>

        <template #side>
          <TimelineProgressiveLoadBanner
              v-if="progressiveLoadLabels"
              :loaded-label="progressiveLoadLabels.loaded"
              :total-label="progressiveLoadLabels.total"
              :next-days="progressiveLoadLabels.nextDays"
              :loading="progressiveLoad?.loading"
              @load-more="loadMoreTimelineWindows()"
              @load-all="loadMoreTimelineWindows({ all: true })"
          />
          <TimelineContainer
              ref="timelineContainerRef"
              :timelineData="filteredTimelineData"
              :load-error="timelineLoadError"
              :can-navigate-next="canNavigateNext"
              @retry="handleTimelineRetry"
              :show-unknown-activity="showUnknownActivity"
              :weather-samples="weatherSamples"
              :timelineNoData="timelineNoData"
              :timelineDataLoading="timelineDataLoading"
              :dateRange="dateRange"
              :data-window="dataWindow"
              :day-colors="dayColors"
              @day-focus-change="handleDayFocusChange"
              :read-only="demoReadOnly"
              :map-matching-by-trip-id="mapMatchingByTripId"
              @timeline-item-click="handleTimelineItemClick"
              @tag-clicked="handleTagClicked"
              @rename-stay="handleRenameStay"
              @timeline-refresh-requested="handleTimelineRefreshRequested"
              @reconstruct-gap="openTimelineReconstructionDialog"
              @photo-show-on-map="handleTimelinePhotoShowOnMap"
              @navigate-date="handleNavigateDate"
              @timeline-edit-submitted="handleTimelineEditSubmitted"
          />
        </template>
      </TimelineSplitLayout>

        <!-- Timeline Share Dialog -->
        <TimelineShareDialog
            v-model:visible="showShareDialog"
            :prefill-dates="shareDates"
            @created="handleShareCreated"
        />

        <TimelineLocationEditDialogs
            ref="locationEditDialogs"
            :favorite-visible="showFavoriteDialog"
            :selected-favorite="selectedFavorite"
            :geocoding-visible="showGeocodingEditDialog"
            :edit-geocoding-data="editGeocodingData"
            v-model:regeneration-visible="timelineRegenerationVisible"
            :regeneration-type="timelineRegenerationType"
            :current-job-id="currentJobId"
            :job-progress="jobProgress"
            :rename-visit="renameVisit"
            @save-favorite="handleFavoriteDialogSave"
            @close-favorite="closeFavoriteEditor"
            @edit-favorite-version="openFavoriteVersionEditor"
            @history-changed="reloadCurrentRange"
            @save-geocoding="handleSaveGeocoding"
            @close-geocoding="closeGeocodingDialog"
        />

        <MissingActivityEditor
            v-if="showReconstructionDialog"
            :visible="showReconstructionDialog"
            :context-start-time="timelineReconstructionStart"
            :context-end-time="timelineReconstructionEnd"
            :fallback-center="timelineReconstructionFallbackCenter"
            :initial-viewport="reconstructionContext"
            :recorded-points="reconstructionContext?.points || []"
            :suggested-range="reconstructionSuggestedRange"
            :location-suggestion="reconstructionLocationSuggestion"
            :timeline-data="timelineDataWithStayTelemetry"
            :available-gaps="missingActivityGaps(timelineDataWithStayTelemetry, timelineReconstructionStart, timelineReconstructionEnd)"
            :read-only="demoReadOnly"
            @close="showReconstructionDialog = false"
            @committed="handleReconstructionCommitted"
        />

        <TimelineRegenerationModal
            v-model:visible="reconstructionRegenerationVisible"
            :type="reconstructionRegenerationType"
            :job-id="reconstructionJobId"
            :job-progress="reconstructionJobProgress"
        />
    </template>
  </div>
</template>

<script setup>
import { ref, watch, nextTick, onMounted, onActivated, onDeactivated, onBeforeUnmount, computed, inject } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { storeToRefs } from 'pinia'
import { useToast } from 'primevue/usetoast'
import { useConfirm } from 'primevue/useconfirm'
import { TimelineContainer, TimelineLocationEditDialogs, TimelineSplitLayout } from '@/components/timeline'
import FocusedDayChip from '@/components/timeline/FocusedDayChip.vue'
import TimelineMap from '@/components/maps/TimelineMap.vue'
import TimelineLargeDatasetWarning from '@/components/timeline/TimelineLargeDatasetWarning.vue'
import TimelineProgressiveLoadBanner from '@/components/timeline/TimelineProgressiveLoadBanner.vue'
import Menu from 'primevue/menu'
import ProgressSpinner from 'primevue/progressspinner'
import Button from 'primevue/button'
import Message from 'primevue/message'
import { useTimezone } from '@/composables/useTimezone'
import { readCachedUserProfile } from '@/utils/userProfileCache'
import TimelineShareDialog from '@/components/sharing/TimelineShareDialog.vue'
import TimelineRegenerationModal from '@/components/dialogs/TimelineRegenerationModal.vue'
import MissingActivityEditor from '@/components/timeline/MissingActivityEditor.vue'
import { missingActivityGaps } from '@/utils/timelineReconstructionContext'
import { useTimelineRegeneration } from '@/composables/useTimelineRegeneration'
import { useTimelineItemSelection } from '@/composables/useTimelineItemSelection'
import { useTimelineLocationEditing } from '@/composables/useTimelineLocationEditing'
import { useTimelineMapMatching } from '@/composables/useTimelineMapMatching'
import { getWeatherQueryRange, padWeatherBounds } from '@/utils/timelineWeatherQuery'
import { showDemoModeToast } from '@/utils/demoMode'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'
import { errorToastOptions } from '@/utils/errorHandler'
import { planTimelineLoadWindows } from '@/utils/timelineLoadWindows'
import { isTimelineNavigationKeyEvent } from '@/utils/timelineKeyboardNavigation'

const timezone = useTimezone()
import { useAuthStore } from '@/stores/auth'
import { useDateRangeStore } from '@/stores/dateRange'
import { useFavoritesStore } from '@/stores/favorites'
import { hasOtherHistoryPeriods } from '@/utils/favoriteHistory'
import { useLocationStore } from '@/stores/location'
import { useTimelineStore } from '@/stores/timeline'
import { useHighlightStore } from '@/stores/highlight'
import { useTripsStore } from '@/stores/trips'
import { useTimelineFiltersStore, filterTimelineItems } from '@/stores/timelineFilters'

const toast = useToast()
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const authStore = useAuthStore()
const dateRangeStore = useDateRangeStore()
const favoritesStore = useFavoritesStore()
const locationStore = useLocationStore()
const timelineStore = useTimelineStore()
const highlightStore = useHighlightStore()
const tripsStore = useTripsStore()
const timelineFiltersStore = useTimelineFiltersStore()
const confirm = useConfirm()

const timelineSplitLayoutRef = ref(null)
const locationEditDialogs = ref(null)

const {
  showFavoriteDialog,
  selectedFavorite,
  openFavoriteEditor,
  closeFavoriteEditor,
  handleFavoriteDialogSave,
  withTimelineRegeneration,
  timelineRegenerationVisible,
  timelineRegenerationType,
  currentJobId,
  jobProgress,
  showGeocodingEditDialog,
  editGeocodingData,
  closeGeocodingDialog,
  handleSaveGeocoding,
  handleRenameStay,
  renameVisit,
  openFavoriteVersionEditor
} = useTimelineLocationEditing({
  onFavoriteSaved: (data) => {
    timelineStore.applyStayFavoriteUpdate(data)
  },
  onCorrectionSaved: (result) => handleTimelineEditSubmitted(result),
  onGeocodingSaved: (oldGeocodingId, updated) => {
    timelineStore.applyStayGeocodingUpdate(oldGeocodingId, updated)
  }
})

const { dateRange, dataWindow } = storeToRefs(dateRangeStore)
const { demoReadOnly } = storeToRefs(authStore)
const { favoritePlaces } = storeToRefs(favoritesStore)
const { locationPath: pathData } = storeToRefs(locationStore)
const { timelineData, weatherSamples } = storeToRefs(timelineStore)

// Template refs
const mapViewRef = ref(null)
const timelineContainerRef = ref(null)
// Day colors from the map while it colors the path by day, for the timeline's day headers.
const dayColors = ref(null)

// On mobile, focusing a day switches to the map, the same way selecting a trip does.
const handleDayFocusChange = (dayKey) => {
  if (dayKey) {
    timelineSplitLayoutRef.value?.collapseForMobileSelection?.()
  }
}

const {
  handleTimelineItemClick,
  handleTimelineMarkerClick,
  handleHighlightedPathClick
} = useTimelineItemSelection({
  collapseForMobileSelection: () => {
    timelineSplitLayoutRef.value?.collapseForMobileSelection?.()
  },
  revealTimelineItem: (item) => timelineContainerRef.value?.scrollToTimelineItem?.(item)
})

const normalizeTimelineMapRenderMode = (mode) => (
  mode === 'RASTER' ? 'RASTER' : 'VECTOR'
)

const hasOwnPreference = (source, key) => (
  source && Object.prototype.hasOwnProperty.call(source, key)
)

const readTimelineDisplayFallback = () => {
  const cachedProfile = readCachedUserProfile()
  const user = authStore.user || {}
  const customMapTileUrlSource = hasOwnPreference(user, 'customMapTileUrl')
    ? user.customMapTileUrl
    : cachedProfile.customMapTileUrl
  const customMapStyleUrlSource = hasOwnPreference(user, 'customMapStyleUrl')
    ? user.customMapStyleUrl
    : cachedProfile.customMapStyleUrl
  const mapMatchingAvailable = user.mapMatchingAvailable ?? cachedProfile.mapMatchingAvailable
  const mapMatchingExcludedMovementTypes = user.mapMatchingExcludedMovementTypes
    ?? cachedProfile.mapMatchingExcludedMovementTypes
    ?? []

  return {
    showUnknownActivity: user.showUnknownActivity ?? cachedProfile.showUnknownActivity ?? true,
    showCurrentLocationTelemetry: user.showCurrentLocationTelemetry
      ?? cachedProfile.showCurrentLocationTelemetry
      ?? true,
    customMapTileUrl: customMapTileUrlSource || null,
    customMapStyleUrl: customMapStyleUrlSource || null,
    mapRenderMode: normalizeTimelineMapRenderMode(user.mapRenderMode || cachedProfile.mapRenderMode),
    enable3dBuildingsByDefault: user.enable3dBuildingsByDefault
      ?? cachedProfile.enable3dBuildingsByDefault
      ?? false,
    mapMatchingEnabled: mapMatchingAvailable === false
      ? false
      : (user.mapMatchingEnabled ?? cachedProfile.mapMatchingEnabled ?? false),
    mapMatchingExcludedMovementTypes: Array.isArray(mapMatchingExcludedMovementTypes)
      ? mapMatchingExcludedMovementTypes
      : [],
    panoramaxAvailable: false,
    panoramaxEndpoint: null
  }
}

const initialTimelineDisplaySettings = readTimelineDisplayFallback()

// Reactive state
const mapDataLoading = ref(false)
const mapNoData = ref(false)
const manualTimelineGeometry = computed(() => timelineDataWithStayTelemetry.value?.some(item => item.manualRoute?.length || item.explanation?.start?.code === 'MANUAL_RECONSTRUCTION'))
const mapLoadError = ref('')
const timelineNoData = ref(false)
const timelineDataLoading = ref(true)
const timelineLoadError = ref('')
const lastFetchedRange = ref(null)
const lastAppliedFocusKey = ref(null)
const currentLocation = ref(null)
let currentLocationRequestToken = 0
const mapPreferencesLoaded = ref(false)
const showUnknownActivity = ref(initialTimelineDisplaySettings.showUnknownActivity)
const showCurrentLocationTelemetry = ref(initialTimelineDisplaySettings.showCurrentLocationTelemetry)
const customMapTileUrl = ref(initialTimelineDisplaySettings.customMapTileUrl)
const customMapStyleUrl = ref(initialTimelineDisplaySettings.customMapStyleUrl)
const mapRenderMode = ref(initialTimelineDisplaySettings.mapRenderMode)
const enable3dBuildingsByDefault = ref(initialTimelineDisplaySettings.enable3dBuildingsByDefault)
const mapMatchingEnabled = ref(initialTimelineDisplaySettings.mapMatchingEnabled)
const mapMatchingExcludedMovementTypes = ref(initialTimelineDisplaySettings.mapMatchingExcludedMovementTypes)
const panoramaxAvailable = ref(initialTimelineDisplaySettings.panoramaxAvailable)
const panoramaxEndpoint = ref(initialTimelineDisplaySettings.panoramaxEndpoint)
const isFetching = ref(false) // Flag to prevent concurrent fetches
const pendingFetchKey = ref(null) // Track the currently pending fetch
const queuedFetchRange = ref(null) // Keep latest requested range while a fetch is running
const showReconstructionDialog = ref(false)
const reconstructionContext = ref(null)
const reconstructionSuggestedRange = ref(null)
const reconstructionLocationSuggestion = ref(null)
let reconstructionOpening = false
const {
  timelineRegenerationVisible: reconstructionRegenerationVisible,
  timelineRegenerationType: reconstructionRegenerationType,
  currentJobId: reconstructionJobId,
  jobProgress: reconstructionJobProgress,
  trackExistingTimelineJob,
  trackCorrectionRegeneration
} = useTimelineRegeneration()

// Large dataset warning state: only a single day over the server's limit, which cannot be split, still shows it.
const showLargeDatasetWarning = ref(false)
const datasetCounts = ref({ totalItems: 0, stays: 0, trips: 0, dataGaps: 0, limit: 150 })
const forceLoadLargeDataset = ref(false)
// A range over the limit loads a window of days at a time: { rangeKey, windows, nextIndex, loading }.
const progressiveLoad = ref(null)

// Share dialog state - injected from MainAppPage
const showShareDialog = inject('shareDialogVisible', ref(false))
const timelineReconstructionRequestToken = inject('timelineReconstructionRequestToken', ref(0))
const shareDates = computed(() => ({
  start: dateRangeStore.startDate,
  end: dateRangeStore.endDate
}))
const canReconstructTimeline = computed(() => (
  Array.isArray(dateRange.value) && dateRange.value.length === 2 && Boolean(dateRange.value[0]) && Boolean(dateRange.value[1])
))
const timelineReconstructionStart = computed(() => dateRange.value?.[0] || null)
const timelineReconstructionEnd = computed(() => dateRange.value?.[1] || null)
const timelineReconstructionFallbackCenter = computed(() => {
  const firstPathPoint = pathData.value?.points?.[0]
  if (
    firstPathPoint
    && Number.isFinite(firstPathPoint.latitude)
    && Number.isFinite(firstPathPoint.longitude)
  ) {
    return [firstPathPoint.latitude, firstPathPoint.longitude]
  }

  const firstTimelinePoint = (timelineDataWithStayTelemetry.value || []).find((item) => (
    Number.isFinite(item?.latitude) && Number.isFinite(item?.longitude)
  ))
  if (firstTimelinePoint) {
    return [firstTimelinePoint.latitude, firstTimelinePoint.longitude]
  }

  return [37.7749, -122.4194]
})

const visibleTrips = computed(() => {
  const items = Array.isArray(timelineData.value) ? timelineData.value : []
  return items.filter(item => item?.type === 'trip' && item?.id)
})

const {
  activePathData,
  matchedTripIds,
  mapMatchingByTripId,
  statusText: mapMatchingStatusText,
  resolve: resolveMapMatching,
  reset: resetMapMatching
} = useTimelineMapMatching({
  enabled: mapMatchingEnabled,
  excludedMovementTypes: mapMatchingExcludedMovementTypes,
  visibleTrips,
  rawPathData: pathData
})

const selectedDayKeys = computed(() => (
  dateRange.value?.length === 2 && dateRange.value[0] && dateRange.value[1]
    ? timezone.getDateRangeArray(dateRange.value[0], dateRange.value[1])
    : []
))

const todayKey = () => timezone.now().format('YYYY-MM-DD')

// Stepping forward stops once the range reaches today.
const canNavigateNext = computed(() => {
  const days = selectedDayKeys.value
  return days.length > 0 && days[days.length - 1] < todayKey()
})

const selectedDateLabel = computed(() => {
  const days = selectedDayKeys.value
  if (days.length === 0) return ''
  if (days.length === 1) return timezone.formatDateLong(days[0])
  return `${timezone.formatDateShort(days[0])} – ${timezone.formatDateWithYear(days[days.length - 1])}`
})

const filteredTimelineData = computed(() => (
  filterTimelineItems(timelineDataWithStayTelemetry.value, timelineFiltersStore)
))

const timelineActionsMenuRef = ref(null)
const timelineActionItems = computed(() => [
  { label: t('ui.mainApp.shareLabel'), icon: 'pi pi-share-alt', command: () => { showShareDialog.value = true } },
  { label: t('ui.mainApp.reconstructLabel'), icon: 'pi pi-map', command: () => openTimelineReconstructionDialog() },
  // The menu is the phone's, where the sheet can show the map, both, or the list.
  { separator: true },
  { label: t('timeline.splitLayout.modes.map'), icon: 'pi pi-map', command: () => timelineSplitLayoutRef.value?.setSheetState('collapsed') },
  { label: t('timeline.splitLayout.modes.split'), icon: 'pi pi-pause', command: () => timelineSplitLayoutRef.value?.setSheetState('half') },
  { label: t('timeline.splitLayout.modes.list'), icon: 'pi pi-list', command: () => timelineSplitLayoutRef.value?.setSheetState('expanded') }
])
const toggleTimelineActionsMenu = (event) => timelineActionsMenuRef.value?.toggle(event)

// Methods
const triggerMapResize = () => {
  nextTick(() => {
    const invalidateMap = () => {
      mapViewRef.value?.invalidateSize?.()
    }

    invalidateMap()
    setTimeout(invalidateMap, 260)
  })
}

const showDemoReadOnlyToast = () => {
  showDemoModeToast(toast)
}

const handleEditFavorite = (favorite) => {
  if (demoReadOnly.value) {
    showDemoReadOnlyToast()
    return
  }

  // Open the edit dialog with full favorite data
  openFavoriteEditor(favorite)
}

const handleFavoriteDelete = (favorite) => {
  if (demoReadOnly.value) {
    showDemoReadOnlyToast()
    return
  }

  if (hasOtherHistoryPeriods(favorite, [...favoritePlaces.value.points, ...favoritePlaces.value.areas])) {
    locationEditDialogs.value.openHistory(favorite, 'delete')
    return
  }

  confirm.require({
    message: t('favoriteHistory.ux.singleDelete', { name: favorite.name }),
    header: t('timeline.page.favorite.deleteConfirm.header'),
    icon: 'pi pi-exclamation-triangle',
    accept: () => {
      const action = () => favoritesStore.deleteFavorite(favorite.id, favorite.historyRevision)

      withTimelineRegeneration(action, {
        modalType: 'favorite-delete',
        successMessage: t('timeline.page.favorite.deleteSuccess', { name: favorite.name }),
        errorMessage: t('timeline.page.favorite.deleteFailed'),
        onSuccess: () => {
          favoritesStore.fetchFavoritePlaces()
        }
      })
    }
  })
}

const fetchLocationData = async (startDate, endDate, { append = false } = {}) => {
  mapDataLoading.value = true
  mapNoData.value = false
  mapLoadError.value = ''

  try {
    await locationStore.fetchLocationPath(startDate, endDate, { append })


    if (!pathData.value || !pathData.value.points || pathData.value.points.length === 0) {
      toast.add({
        severity: 'info',
        detail: t('timeline.page.toasts.noLocationData'),
        life: 3000
      })
      mapNoData.value = true
    }
  } catch (error) {
    console.error('Error fetching location data:', error)
    mapNoData.value = true
    mapLoadError.value = formatApiErrorDetail(error, t('timeline.page.toasts.locationFetchFailed'))
    toast.add({
      severity: 'error',
      summary: t('timeline.page.toasts.locationFetchFailed'),
      detail: formatApiErrorDetail(error, t('timeline.page.toasts.locationFetchFailed')),
      ...errorToastOptions(error, 3000)
    })
  } finally {
    mapDataLoading.value = false
  }
}

// The windows to load the range in, or null to load it whole. A failed count loads it whole (fail open).
const planDatasetLoad = async (startDate, endDate) => {
  try {
    // Location time mode: count everything the local days may reach (the timeline is fetched with the same padding).
    const countRange = timezone.getLocalDayFetchRange(startDate, endDate)
    const counts = await timelineStore.fetchTimelineCount(countRange.start, countRange.end)
    datasetCounts.value = {
      totalItems: counts.totalItems || 0,
      stays: counts.stays || 0,
      trips: counts.trips || 0,
      dataGaps: counts.dataGaps || 0,
      limit: counts.limit || 150
    }
  } catch (error) {
    console.error('Error checking dataset size:', error)
    return { windows: null, blocked: false }
  }

  if (forceLoadLargeDataset.value || datasetCounts.value.totalItems <= datasetCounts.value.limit) {
    return { windows: null, blocked: false }
  }

  const windows = planTimelineLoadWindows(timezone.getDateRangeArray(startDate, endDate), datasetCounts.value)
  return { windows, blocked: !windows }
}

const getWindowRangeUtc = (firstWindow, lastWindow = firstWindow) => {
  const { start } = timezone.createDateRangeUtc(firstWindow.startDay, firstWindow.startDay)
  const { end } = timezone.createDateRangeUtc(lastWindow.endDay, lastWindow.endDay)
  return [start, end]
}

const fetchTimelineData = async (startDate, endDate, { append = false } = {}) => {
  timelineDataLoading.value = true
  timelineNoData.value = false
  timelineLoadError.value = ''

  try {
    await timelineStore.fetchMovementTimeline(startDate, endDate, { append })

    if (timelineData.value == null || timelineData.value.length === 0) {
      toast.add({
        severity: 'info',
        detail: t('timeline.page.toasts.noTimelineData'),
        life: 3000
      })
      timelineNoData.value = true
    }
  } catch (error) {
    console.error('Error fetching timeline data:', error)
    timelineLoadError.value = formatApiErrorDetail(error, t('timeline.page.toasts.timelineLoadFailed'))
    toast.add({
      severity: 'error',
      summary: t('timeline.page.toasts.timelineFetchFailed'),
      detail: timelineLoadError.value,
      ...errorToastOptions(error, 8000)
    })
    timelineNoData.value = true
    // A failed range was not fetched: picking it again must load it.
    lastFetchedRange.value = null
  } finally {
    timelineDataLoading.value = false
  }
}

const fetchWeatherData = async (startDate, endDate) => {
  if (timelineNoData.value) {
    timelineStore.clearWeatherSamples()
    return
  }

  const weatherRange = getWeatherQueryRange(startDate, endDate, timelineData.value)
  const apiBounds = padWeatherBounds(timelineStore.getGeographicBounds)

  try {
    await timelineStore.fetchWeatherSamples(weatherRange.startTime, weatherRange.endTime, apiBounds)
  } catch (error) {
    console.warn('Weather samples unavailable:', error)
    timelineStore.clearWeatherSamples()
  }
}

const refreshCurrentLocation = async () => {
  const requestToken = ++currentLocationRequestToken

  if (!timeframeIncludesToday.value) {
    currentLocation.value = null
    return
  }

  try {
    const latestPoint = await locationStore.getLastKnownPosition()

    if (requestToken !== currentLocationRequestToken || !timeframeIncludesToday.value) {
      return
    }

    const latitude = Number(latestPoint?.lat)
    const longitude = Number(latestPoint?.lon)

    if (!Number.isFinite(latitude) || !Number.isFinite(longitude)) {
      currentLocation.value = null
      return
    }

    currentLocation.value = {
      latitude,
      longitude,
      timestamp: latestPoint.timestamp,
      telemetryCurrentPopup: showCurrentLocationTelemetry.value
        ? (latestPoint.telemetryCurrentPopup || [])
        : []
    }
  } catch (error) {
    if (requestToken === currentLocationRequestToken) {
      currentLocation.value = null
      console.warn('Failed to load current location:', error)
    }
  }
}

const handleForceLoad = async () => {
  forceLoadLargeDataset.value = true
  showLargeDatasetWarning.value = false
  progressiveLoad.value = null

  // Re-run the fetch pipeline directly for the same range.
  // The date range store deduplicates identical values, so simply setting the
  // same range again will not trigger the watcher.
  const currentRange = dateRange.value
  if (currentRange && currentRange.length === 2) {
    const [startDate, endDate] = currentRange
    const normalizedStart = new Date(startDate).toISOString()
    const normalizedEnd = new Date(endDate).toISOString()
    const rangeKey = `${normalizedStart}-${normalizedEnd}`
    await executeFetchForRange(startDate, endDate, rangeKey)
  }
}

const handleShareCreated = (share) => {
  // Dialog will stay open to show the success state with copy link
  // No need to show toast as the dialog already shows success message
}

const handleNavigateDate = (targetDate) => {
  if (!targetDate || targetDate > todayKey()) return
  const { start, end } = timezone.createDateRangeUtc(targetDate, targetDate)
  dateRangeStore.setDateRange([start, end])
}

// Steps the selected range by its own length: a day moves a day, a week a week. Never into the future.
const navigateTimelineRange = (direction) => {
  const days = selectedDayKeys.value
  if (days.length === 0 || (direction > 0 && !canNavigateNext.value)) return

  const offset = direction * days.length
  const shift = (day) => timezone.create(day).add(offset, 'day').format('YYYY-MM-DD')
  const startDay = shift(days[0])
  const endDay = shift(days[days.length - 1])
  const today = todayKey()
  const { start, end } = timezone.createDateRangeUtc(startDay, endDay > today ? today : endDay)
  dateRangeStore.setDateRange([start, end])
}

const handleTagClicked = (tag) => {
  // Update date range to show full tag period
  const startDate = new Date(tag.startTime)
  const endDate = tag.endTime ? new Date(tag.endTime) : new Date()

  dateRangeStore.setDateRange([startDate, endDate])

  toast.add({
    severity: 'info',
    summary: t('timeline.page.toasts.viewingTag', { name: tag.name }),
    detail: t('timeline.page.toasts.tagPeriod', { name: tag.name }),
    life: 3000
  })
}

const reloadCurrentRange = async () => {
  if (!dateRange.value || dateRange.value.length !== 2) {
    return
  }

  const [startDate, endDate] = dateRange.value
  const normalizedStart = new Date(startDate).toISOString()
  const normalizedEnd = new Date(endDate).toISOString()
  const rangeKey = `${normalizedStart}-${normalizedEnd}`
  await executeFetchForRange(startDate, endDate, rangeKey)
}

const handleTimelineRefreshRequested = async () => {
  await reloadCurrentRange()
}

const editActionBusy = ref(false)
const handleTimelineEditSubmitted = async (result) => {
  result = { ...result, edit: result.edit || result.edits?.[0] }
  const scrollY = window.scrollY
  const operation = result.operation || 'create'
  toast.add({ severity: 'info', summary: t('timeline.edit.updating'), group: 'timeline-edit-progress' })
  const finishProgress = () => toast.removeGroup('timeline-edit-progress')
  await trackCorrectionRegeneration(result, {
    failedDetail: t('timeline.edit.updateFailed'),
    failureSummary: t('timeline.edit.updateFailed'),
    onFailed: async () => { finishProgress(); await result.onUpdateFailed?.() },
    onCompleted: async () => {
      finishProgress()
      await reloadCurrentRange()
      await result.onUpdated?.()
      window.scrollTo({ top: scrollY })
      timelineContainerRef.value?.scrollToTimelineItem?.({ timestamp: result.edit?.payload?.start || result.edit?.anchorStart })
      toast.add({
        severity: 'success',
        summary: t(`timeline.edit.${operation === 'undo' ? 'undone' : operation === 'redo' ? 'redone' : 'saved'}`),
        detail: t('timeline.edit.resultHint'), life: 7000, group: 'timeline-edit',
        data: { actionLabel: t(`timeline.edit.${operation === 'undo' ? 'restore' : 'undo'}`), undo: () => changeTimelineEdit(result.groupId || result.edit?.groupId, operation === 'undo') }
      })
    }
  })
  if (result.timelineJobQueued) finishProgress()
}
const changeTimelineEdit = async (groupId, restore = false) => {
  if (!groupId || editActionBusy.value) return
  editActionBusy.value = true
  toast.removeGroup('timeline-edit')
  try {
    const result = restore ? await timelineStore.restoreCorrection(groupId) : await timelineStore.undoCorrection(groupId)
    const finish = () => { editActionBusy.value = false }
    await handleTimelineEditSubmitted({ ...result, operation: restore ? 'redo' : 'undo', onUpdated: finish, onUpdateFailed: finish })
    if (!result.timelineJobId || result.timelineJobQueued) finish()
  } catch (error) {
    editActionBusy.value = false
    toast.add({ severity: 'error', summary: t('common.error'), detail: formatApiErrorDetail(error, t('timeline.edit.undoFailed')), life: 5000 })
  }
}

const openMatchingTripWorkspace = () => {
  if (!matchingTripWorkspace.value?.id || !dateRange.value || dateRange.value.length !== 2) {
    return
  }

  const [startDate, endDate] = dateRange.value
  router.push({
    path: `/app/trips/${matchingTripWorkspace.value.id}`,
    query: {
      start: timezone.formatUrlDate(startDate),
      end: timezone.formatUrlDate(endDate)
    }
  })
}

const handleTimelinePhotoShowOnMap = (photo) => {
  mapViewRef.value?.focusOnPhoto?.(photo)
}

const openTimelineReconstructionDialog = async (range = null) => {
  if (!canReconstructTimeline.value || range?.ongoing || reconstructionOpening) return
  reconstructionOpening = true
  try {
    reconstructionLocationSuggestion.value = range?.locationSuggestion || null
    reconstructionSuggestedRange.value = range?.startTime && range?.endTime
      ? { startTime: range.startTime, endTime: range.endTime } : null
    reconstructionContext.value = await mapViewRef.value?.captureReconstructionContext?.() || null
    showReconstructionDialog.value = true
  } finally {
    reconstructionOpening = false
  }
}

const handleReconstructionCommitted = async (result) => {
  showReconstructionDialog.value = false

  const jobId = result?.timelineJobId || result?.jobId
  if (result?.timelineJobQueued) {
    toast.add({ severity: 'info', detail: t('missingActivity.pending'), life: 5000 })
    return
  }
  if (!jobId) {
    await reloadCurrentRange()
    return
  }

  await trackExistingTimelineJob(String(jobId), {
    modalType: 'reconstruction',
    onCompleted: async () => {
      await reloadCurrentRange()
      toast.add({
        severity: 'success',
        summary: t('timeline.page.reconstruction.updatedSummary'),
        detail: t('timeline.page.reconstruction.updatedDetail'),
        life: 3200
      })
    },
    onFailed: (progress) => {
      toast.add({
        severity: 'error',
        summary: t('timeline.page.reconstruction.failedSummary'),
        detail: progress?.errorMessage || t('timeline.page.reconstruction.failedDetail'),
        life: 5000
      })
    },
    onTrackingError: (error) => {
      toast.add({
        severity: 'error',
        summary: t('timeline.page.reconstruction.trackingFailedSummary'),
        detail: error,
        life: 5000
      })
    }
  })
}

const loadTimelineDisplaySettings = async () => {
  const fallback = readTimelineDisplayFallback()

  try {
    const data = await authStore.fetchTimelineDisplayPreferences()
    showUnknownActivity.value = data?.showUnknownActivity ?? fallback.showUnknownActivity
    showCurrentLocationTelemetry.value = data?.showCurrentLocationTelemetry ?? fallback.showCurrentLocationTelemetry
    customMapTileUrl.value = hasOwnPreference(data, 'customMapTileUrl')
      ? data.customMapTileUrl || null
      : fallback.customMapTileUrl
    customMapStyleUrl.value = hasOwnPreference(data, 'customMapStyleUrl')
      ? data.customMapStyleUrl || null
      : fallback.customMapStyleUrl
    mapRenderMode.value = normalizeTimelineMapRenderMode(data?.mapRenderMode || fallback.mapRenderMode)
    enable3dBuildingsByDefault.value = data?.enable3dBuildingsByDefault ?? fallback.enable3dBuildingsByDefault
    mapMatchingEnabled.value = data?.mapMatchingEnabled ?? fallback.mapMatchingEnabled
    mapMatchingExcludedMovementTypes.value = Array.isArray(data?.mapMatchingExcludedMovementTypes)
      ? data.mapMatchingExcludedMovementTypes
      : fallback.mapMatchingExcludedMovementTypes
    panoramaxAvailable.value = data?.panoramaxAvailable ?? false
    panoramaxEndpoint.value = data?.panoramaxEndpoint || null
  } catch (error) {
    showUnknownActivity.value = fallback.showUnknownActivity
    showCurrentLocationTelemetry.value = fallback.showCurrentLocationTelemetry
    customMapTileUrl.value = fallback.customMapTileUrl
    customMapStyleUrl.value = fallback.customMapStyleUrl
    mapRenderMode.value = fallback.mapRenderMode
    enable3dBuildingsByDefault.value = fallback.enable3dBuildingsByDefault
    mapMatchingEnabled.value = fallback.mapMatchingEnabled
    mapMatchingExcludedMovementTypes.value = fallback.mapMatchingExcludedMovementTypes
    panoramaxAvailable.value = false
    panoramaxEndpoint.value = null
  } finally {
    mapPreferencesLoaded.value = true
  }
}

const queueLatestFetchRange = (startDate, endDate, rangeKey) => {
  queuedFetchRange.value = { startDate, endDate, rangeKey }
  console.info('Fetch in progress, queued latest range:', rangeKey)
}

// Loads [startDate, endDate] into the page; `append` adds it to the days already shown.
const loadTimelineRange = async (startDate, endDate, { append = false } = {}) => {
  if (!append) {
    resetMapMatching()
  }

  let dataStart = startDate
  let dataEnd = endDate
  if (timezone.isLocationTimeMode()) {
    // Local days start and end in each place's zone, so the GPS path and weather wait for the timeline's window.
    // Appending, the store's window grows to cover every loaded day; the path only needs the part after the old one.
    const loadedEnd = append ? timelineStore.localDayWindow?.end : null
    await fetchTimelineData(startDate, endDate, { append })
    const window = timelineStore.localDayWindow
    if (window) {
      dataStart = window.start
      dataEnd = window.end
      dateRangeStore.setDataWindow([dataStart, dataEnd])
    }
    resolveMapMatching()
    await fetchLocationData(loadedEnd || dataStart, dataEnd, { append })
  } else {
    const locationPromise = fetchLocationData(startDate, endDate, { append })
    const timelinePromise = fetchTimelineData(startDate, endDate, { append })
    await timelinePromise
    resolveMapMatching()
    await locationPromise
    if (append) {
      dataStart = dateRange.value?.[0] || startDate
    }
  }
  await nextTick()
  triggerMapResize()
  await fetchWeatherData(dataStart, dataEnd)
  await refreshCurrentLocation()
}

// Runs one fetch at a time; a range requested meanwhile runs after it, so date changes are never lost.
const runExclusiveFetch = async (rangeKey, task) => {
  isFetching.value = true
  pendingFetchKey.value = rangeKey

  try {
    await task()
  } finally {
    isFetching.value = false
    pendingFetchKey.value = null

    const queued = queuedFetchRange.value
    queuedFetchRange.value = null
    if (queued && queued.rangeKey !== rangeKey) {
      await executeFetchForRange(queued.startDate, queued.endDate, queued.rangeKey)
    }
  }
}

const executeFetchForRange = async (startDate, endDate, rangeKey) => {
  if (isFetching.value) {
    queueLatestFetchRange(startDate, endDate, rangeKey)
    return
  }

  // Set the range before starting the async operation
  lastFetchedRange.value = rangeKey

  await runExclusiveFetch(rangeKey, async () => {
    // Clear stale map/timeline highlights immediately on date-range change.
    // Otherwise the previously selected trip path can remain visible while the
    // new range loads, which is confusing UX.
    highlightStore.clearAllHighlights()
    progressiveLoad.value = null

    const { windows, blocked } = await planDatasetLoad(startDate, endDate)
    if (blocked) {
      showLargeDatasetWarning.value = true
      mapDataLoading.value = false
      timelineDataLoading.value = false
      return
    }

    showLargeDatasetWarning.value = false
    forceLoadLargeDataset.value = false

    if (!windows) {
      await loadTimelineRange(startDate, endDate)
      return
    }

    const [firstStart, firstEnd] = getWindowRangeUtc(windows[0])
    await loadTimelineRange(firstStart, firstEnd)
    progressiveLoad.value = { rangeKey, windows, nextIndex: 1, loading: false }
  })
}

// Loads the next window of a long range, or every remaining one.
const loadMoreTimelineWindows = async ({ all = false } = {}) => {
  const progress = progressiveLoad.value
  if (!progress || progress.loading || isFetching.value || progress.rangeKey !== lastFetchedRange.value) {
    return
  }

  const first = progress.windows[progress.nextIndex]
  const last = all ? progress.windows[progress.windows.length - 1] : first
  const nextIndex = all ? progress.windows.length : progress.nextIndex + 1
  const [windowStart, windowEnd] = getWindowRangeUtc(first, last)

  progress.loading = true
  await runExclusiveFetch(progress.rangeKey, async () => {
    await loadTimelineRange(windowStart, windowEnd, { append: true })
  })

  if (progressiveLoad.value !== progress) {
    return
  }
  progress.loading = false
  progress.nextIndex = nextIndex
  if (nextIndex >= progress.windows.length) {
    progressiveLoad.value = null
  }
}

const progressiveLoadLabels = computed(() => {
  const progress = progressiveLoad.value
  if (!progress) {
    return null
  }

  const { windows, nextIndex } = progress
  const rangeLabel = (startDay, endDay) => `${timezone.formatDateShort(startDay)} – ${timezone.formatDateWithYear(endDay)}`
  return {
    loaded: rangeLabel(windows[0].startDay, windows[nextIndex - 1].endDay),
    total: rangeLabel(windows[0].startDay, windows[windows.length - 1].endDay),
    nextDays: windows[nextIndex]?.days || 0
  }
})

const handleTimelineRetry = () => reloadCurrentRange()

const handleTimelineKeydown = (event) => {
  if (!isTimelineNavigationKeyEvent(event)) return
  event.preventDefault()
  navigateTimelineRange(event.key === 'ArrowLeft' ? -1 : 1)
}

// The page stays cached while another route shows, so the shortcut listens only while it is on screen.
const listenForKeyboardNavigation = () => window.addEventListener('keydown', handleTimelineKeydown)
const stopKeyboardNavigation = () => window.removeEventListener('keydown', handleTimelineKeydown)
onMounted(listenForKeyboardNavigation)
onActivated(listenForKeyboardNavigation)
onDeactivated(stopKeyboardNavigation)
onBeforeUnmount(stopKeyboardNavigation)

// Lifecycle
onMounted(async () => {
  await loadTimelineDisplaySettings()
  await refreshCurrentLocation()
  await favoritesStore.fetchFavoritePlaces()
  tripsStore.fetchTrips().catch(() => {
    // Best-effort fetch for trip plan quick navigation banner
  })
})

// Watchers
watch([mapDataLoading, mapNoData], ([newLoading, newNoData], [oldLoading, oldNoData]) => {
  if (!newLoading && !newNoData) {
    // Check if map was previously hidden and is now being shown
    const wasHidden = oldNoData || oldLoading
    const isNowVisible = !newNoData && !newLoading

    if (wasHidden && isNowVisible) {
      // Map is now visible after being hidden - force reinitialization
      nextTick(() => {
        setTimeout(() => {
          // Force map container to reinitialize by invalidating size
          if (typeof mapViewRef.value?.invalidateSize === 'function') {
            mapViewRef.value.invalidateSize()
            return
          }

          const rawMap = mapViewRef.value?.map?.value || mapViewRef.value?.map
          if (typeof rawMap?.invalidateSize === 'function') {
            rawMap.invalidateSize()
            return
          }

          if (typeof rawMap?.resize === 'function') {
            rawMap.resize()
          }
        }, 300)
      })
    } else {
      triggerMapResize()
    }
  }
})

// Computed properties
const matchingTripWorkspace = computed(() => {
  if (!dateRange.value || !Array.isArray(dateRange.value) || dateRange.value.length !== 2) {
    return null
  }

  const [rangeStart, rangeEnd] = dateRange.value
  if (!rangeStart || !rangeEnd) {
    return null
  }

  const selectedStart = timezone.formatUrlDate(rangeStart)
  const selectedEnd = timezone.formatUrlDate(rangeEnd)
  const trips = Array.isArray(tripsStore.trips) ? tripsStore.trips : []

  return trips.find((trip) => {
    if (!trip?.startTime || !trip?.endTime) return false
    return timezone.formatUrlDate(trip.startTime) === selectedStart &&
      timezone.formatUrlDate(trip.endTime) === selectedEnd
  }) || null
})

const timeframeIncludesToday = computed(() => {
  if (!dateRange.value || !Array.isArray(dateRange.value) || dateRange.value.length !== 2) {
    return false
  }
  
  const [startDate, endDate] = dateRange.value
  if (!startDate || !endDate) return false
  
  const todayStart = timezone.now().startOf('day')
  const todayEnd = timezone.now().endOf('day')
  
  const start = timezone.fromUtc(startDate)
  const end = timezone.fromUtc(endDate)
  
  return start.isSameOrBefore(todayEnd) && end.isSameOrAfter(todayStart)
})

const telemetryPathPoints = computed(() => {
  const points = Array.isArray(pathData.value?.points) ? pathData.value.points : []
  return points
    .filter(point => (
      point?.timestamp &&
      Array.isArray(point?.telemetryCurrentPopup) &&
      point.telemetryCurrentPopup.length > 0
    ))
    .map(point => ({
      timestampMs: new Date(point.timestamp).getTime(),
      telemetryCurrentPopup: point.telemetryCurrentPopup
    }))
    .filter(point => Number.isFinite(point.timestampMs))
    .sort((a, b) => a.timestampMs - b.timestampMs)
})

const getStayTelemetrySnapshot = (stayItem, telemetryPoints) => {
  if (!stayItem?.timestamp || telemetryPoints.length === 0) {
    return []
  }

  const startMs = new Date(stayItem.timestamp).getTime()
  if (!Number.isFinite(startMs)) {
    return []
  }

  const durationSeconds = Number(stayItem.stayDuration) || 0
  const endMs = startMs + Math.max(0, durationSeconds * 1000)

  // Prefer latest telemetry point inside this stay window.
  for (let index = telemetryPoints.length - 1; index >= 0; index -= 1) {
    const point = telemetryPoints[index]
    if (point.timestampMs > endMs) {
      continue
    }
    if (point.timestampMs >= startMs) {
      return point.telemetryCurrentPopup || []
    }
    break
  }

  // Fall back to nearest telemetry sample to stay start if close enough.
  let nearestPoint = null
  let nearestDiffMs = Number.POSITIVE_INFINITY
  for (const point of telemetryPoints) {
    const diff = Math.abs(point.timestampMs - startMs)
    if (diff < nearestDiffMs) {
      nearestDiffMs = diff
      nearestPoint = point
    }
  }

  return nearestPoint && nearestDiffMs <= 5 * 60 * 1000
    ? (nearestPoint.telemetryCurrentPopup || [])
    : []
}

const timelineDataWithStayTelemetry = computed(() => {
  const items = Array.isArray(timelineData.value) ? timelineData.value : []

  if (!showCurrentLocationTelemetry.value) {
    return items.map(item => (
      item?.type === 'stay'
        ? { ...item, telemetryCurrentPopup: [] }
        : item
    ))
  }

  const telemetryPoints = telemetryPathPoints.value

  if (items.length === 0 || telemetryPoints.length === 0) {
    return items
  }

  return items.map(item => {
    if (item?.type !== 'stay') {
      return item
    }

    const telemetryCurrentPopup = getStayTelemetrySnapshot(item, telemetryPoints)
    return {
      ...item,
      telemetryCurrentPopup
    }
  })
})

const getFirstQueryValue = (value) => {
  if (Array.isArray(value)) {
    return value[0] || ''
  }
  return value || ''
}

const timestampsMatch = (left, right) => {
  if (!left || !right) {
    return false
  }
  if (left === right) {
    return true
  }

  const leftMs = new Date(left).getTime()
  const rightMs = new Date(right).getTime()
  return Number.isFinite(leftMs) && Number.isFinite(rightMs) && leftMs === rightMs
}

// A link can open the timeline on one event: `focusStay`, `focusTrip` or `focusGap` with its id, and
// `focusTime` with the event's start for a stay whose id changed after a timeline rebuild.
const FOCUS_QUERY_KEYS = { stay: 'focusStay', trip: 'focusTrip', dataGap: 'focusGap' }

const findFocusedItem = () => {
  const focusTime = getFirstQueryValue(route.query.focusTime)
  const items = timelineDataWithStayTelemetry.value || []

  for (const [type, queryKey] of Object.entries(FOCUS_QUERY_KEYS)) {
    const focusId = getFirstQueryValue(route.query[queryKey])
    if (!focusId) continue
    const byId = items.find(item => item?.type === type && String(item.id) === String(focusId))
    if (byId) return byId
  }

  if (focusTime) {
    return items.find(item => item?.type === 'stay' && timestampsMatch(item.timestamp, focusTime)) || null
  }

  return null
}

const FOCUS_PARAMS = ['focusTime', ...Object.values(FOCUS_QUERY_KEYS)]
const focusQueryKey = (query = route.query) => FOCUS_PARAMS.map(key => getFirstQueryValue(query[key])).join(':')

const applyTimelineFocusFromQuery = async () => {
  if (timelineDataLoading.value) {
    return
  }

  const focusedItem = findFocusedItem()
  if (!focusedItem) {
    return
  }

  const focusKey = `${focusQueryKey()}:${focusedItem.type}:${focusedItem.id || focusedItem.timestamp || ''}`
  if (lastAppliedFocusKey.value === focusKey) {
    return
  }

  lastAppliedFocusKey.value = focusKey
  highlightStore.setHighlightedItem(focusedItem)
  await nextTick()
  timelineContainerRef.value?.scrollToTimelineItem?.(focusedItem)
}

// The selected event is kept in the URL (replaced, not pushed, so Back leaves the timeline rather than
// stepping through selections), and a reload or a shared link opens on it again.
const selectedTimelineItem = computed(() => (
  highlightStore.highlightedTrip || highlightStore.highlightedStayPoint || highlightStore.highlightedDataGap || null
))

watch(selectedTimelineItem, (item) => {
  if (route.path !== '/app/timeline' || timelineDataLoading.value) return

  const query = { ...route.query }
  FOCUS_PARAMS.forEach(key => delete query[key])
  const queryKey = item?.id != null ? FOCUS_QUERY_KEYS[item.type] : null
  if (queryKey) {
    query[queryKey] = String(item.id)
  }
  if (focusQueryKey(query) === focusQueryKey()) return

  // The focus this writes is already applied; reading it back must not re-select and scroll.
  lastAppliedFocusKey.value = queryKey ? `${focusQueryKey(query)}:${item.type}:${item.id}` : null
  router.replace({ query })
})

watch(dateRange, async (newValue) => {
  if (!newValue || !timezone.isValidDataRange(newValue)) return

  const [startDate, endDate] = newValue

  // Normalize dates to ensure consistent comparison
  const normalizedStart = new Date(startDate).toISOString()
  const normalizedEnd = new Date(endDate).toISOString()
  const rangeKey = `${normalizedStart}-${normalizedEnd}`

  // Skip if we've already fetched this range
  if (lastFetchedRange.value === rangeKey && !forceLoadLargeDataset.value) {
    console.log('Skipping fetch - range already fetched:', rangeKey)
    return
  }

  // Skip if the same fetch is already in progress
  if (isFetching.value && pendingFetchKey.value === rangeKey) {
    console.warn('Fetch already in progress for range:', rangeKey)
    return
  }

  await executeFetchForRange(startDate, endDate, rangeKey)
}, { immediate: true })

watch(
  [
    timelineDataWithStayTelemetry,
    timelineDataLoading,
    () => route.query.focusStay,
    () => route.query.focusTrip,
    () => route.query.focusGap,
    () => route.query.focusTime
  ],
  () => {
    void applyTimelineFocusFromQuery()
  },
  { immediate: true }
)

// Watch for date ranges that include today and get current location
watch(timeframeIncludesToday, () => {
  refreshCurrentLocation()
}, { immediate: true })

watch(showCurrentLocationTelemetry, () => {
  refreshCurrentLocation()
})

watch(() => timelineReconstructionRequestToken.value, () => {
  openTimelineReconstructionDialog()
})
</script>

<style scoped>
.timeline-page {
  /* The app shell is a full-height column on this route, so the page fills what the navbar leaves. */
  flex: 1 1 auto;
  display: flex;
  flex-direction: column;
  min-height: 0;
  overflow: hidden;
  overscroll-behavior: contain;
}

.trip-workspace-banner {
  margin: 0.5rem 0.5rem 0 0.5rem;
}

.trip-workspace-banner-content {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--gp-spacing-sm);
  flex-wrap: wrap;
}

/* Center the warning when shown */
.timeline-page:has(.large-dataset-warning) {
  justify-content: center;
  align-items: center;
}

.loading-messages {
  color: var(--gp-text-secondary);
  background: var(--gp-surface-muted);
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-medium);
  font-size: 0.875rem;
  font-weight: 500;
  padding: var(--gp-spacing-lg);
  margin-top: 1rem;
  display: flex;
  flex-direction: column;
  justify-content: center;
  align-items: center;
  min-height: 200px;
  text-align: center;
}

.loading-messages .p-progressspinner {
  margin-bottom: 1rem;
}


.load-error-detail {
  margin: var(--gp-spacing-xs) 0 var(--gp-spacing-sm);
  font-weight: 400;
}

/* The actions menu is the phone's; on desktop Share and Reconstruct sit in the navbar. */
.timeline-actions-menu-button {
  display: none;
}

@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .timeline-actions-menu-button {
    display: inline-flex;
    width: 2.5rem;
    height: 2.5rem;
  }
}
</style>

<style>

/* Override padding on the timeline container */
.p-timeline-left .p-timeline-event-opposite {
  display: none; /* optional: remove opposite content space */
}

.p-timeline-left .p-timeline-event {
  margin-left: 0; /* remove extra margin */
}

/* Adjust the content container */
.p-timeline-left .p-timeline-event-content {
  padding-left: 0.5rem; /* or 0 if you want no space */
}
</style>
