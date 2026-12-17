<template>
  <AppLayout variant="default">
    <PageContainer
        :title="t('sharing.favorites.managementPage.title')"
        :subtitle="t('sharing.favorites.managementPage.subtitle')"
        :loading="isLoading"
        variant="fullwidth"
    >
      <template #actions>
        <div class="header-actions">
          <span class="header-info">{{ t('sharing.favorites.managementPage.headerInfo') }}</span>
          <Button
            :label="bulkAddMode ? t('sharing.favorites.managementPage.bulkModeOn') : t('sharing.favorites.managementPage.bulkModeOff')"
            :icon="bulkAddMode ? 'pi pi-check-square' : 'pi pi-square'"
            :severity="bulkAddMode ? 'success' : 'secondary'"
            size="small"
            :disabled="isBulkSaving || hasPendingFavorites"
            @click="toggleBulkMode"
            v-tooltip.bottom="t('sharing.favorites.managementPage.bulkModeTooltip')"
          />
          <Button
            v-if="hasPendingFavorites"
            :label="t('sharing.favorites.managementPage.savePending', { count: pendingCount })"
            icon="pi pi-save"
            severity="success"
            size="small"
            :disabled="isBulkSaving || favoritesStore.pendingNeedsReview || favoritesStore.getAllPending.some(item => item.invalid)"
            @click="handleBulkSaveClick"
            class="save-pending-button"
            v-tooltip.bottom="t('sharing.favorites.managementPage.savePendingTooltip')"
          />
          <Button
            :label="t('sharing.favorites.managementPage.reconcileAll', { count: totalRecords })"
            icon="pi pi-refresh"
            severity="secondary"
            size="small"
            @click="reconcileAll"
            :disabled="totalRecords === 0 || isBulkSaving"
          />
          <Button
            v-if="selectedRows.length > 0"
            :label="t('sharing.favorites.managementPage.bulkEdit', { count: selectedRows.length })"
            icon="pi pi-pencil"
            severity="secondary"
            size="small"
            :disabled="isBulkSaving"
            @click="bulkEditSelected"
            class="bulk-action-button"
          />
          <Button
            v-if="selectedRows.length > 0"
            :label="t('sharing.favorites.managementPage.reconcileSelected', { count: selectedRows.length })"
            icon="pi pi-refresh"
            severity="info"
            size="small"
            @click="reconcileSelected"
            :disabled="isBulkSaving"
            class="bulk-action-button"
          />
        </div>
      </template>

      <!-- Map Section -->
      <BaseCard class="map-section">
        <div class="map-header">
          <div class="map-heading">
            <h3 class="map-title">{{ t('sharing.favorites.managementPage.mapTitle') }}</h3>
            <span class="map-subtitle">{{ t('sharing.favorites.managementPage.mapSubtitle', { count: totalRecords }, totalRecords) }}</span>
          </div>
          <div class="place-search-control">
            <TripPlanLocationSearchInput
                v-model="placeSearchQuery"
                :suggestions="placeSearchSuggestions"
                :placeholder="t('sharing.favorites.managementPage.searchPlacePlaceholder')"
                :loading="isPlaceSearchLoading"
                :error="placeSearchError"
                :show-loading-text="false"
                class="place-search-input"
                panelClass="trip-plan-location-search-panel favorite-place-search-panel"
                @complete="handlePlaceSearchComplete"
                @select="handlePlaceSearchSelect"
            />
          </div>
        </div>
        <div class="map-container" :inert="isBulkSaving">
          <AreaDrawingControls :state="drawingState" @shape="startDrawing" @preview-pause="clearPointerPreview" @finish="finishPolygon" @undo="undoPoint" @cancel="stopDrawing" />
          <BaseMap
              v-if="isMapBootstrapReady"
              mapId="favorites-map"
              :center="mapCenter"
              :zoom="mapZoom"
              height="100%"
              width="100%"
              @map-ready="handleMapReady"
              @map-contextmenu="handleMapContextMenu"
              ref="baseMapRef"
          />
          <div v-else class="map-loading-state">
            <i class="pi pi-spin pi-spinner"></i>
            <span>{{ t('sharing.favorites.managementPage.preparingMap') }}</span>
          </div>
        </div>
      </BaseCard>

      <!-- Pending Favorites Panel -->
      <PendingFavoritesPanel
          :disabled="isBulkSaving"
          @clear-all="handleClearPending"
          @save-all="handleBulkSaveClick"
          @remove="handleRemovePending"
          @edit="editPendingDefinition"
          @review="reviewPendingChanges"
      />

      <!-- Filters -->
      <BaseCard class="filter-section">
        <div class="filter-controls">
          <div class="filter-group">
            <label class="filter-label" for="favorites-status-filter">{{ t('favoriteHistory.filter.label') }}</label>
            <Select
                inputId="favorites-status-filter"
                v-model="statusFilter"
                :options="statusOptions"
                optionLabel="label"
                optionValue="value"
                class="type-select"
                @change="handleFilterChange"
            />
          </div>
          <div class="filter-group">
            <label class="filter-label" for="favorites-type-filter">{{ t('sharing.favorites.managementPage.typeLabel') }}</label>
            <Select
                inputId="favorites-type-filter"
                v-model="selectedType"
                :options="typeOptions"
                optionLabel="label"
                optionValue="value"
                :placeholder="t('sharing.favorites.managementPage.allTypes')"
                class="type-select"
                @change="handleFilterChange"
            />
          </div>
          <div class="filter-group">
            <label class="filter-label">{{ t('sharing.favorites.managementPage.searchLabel') }}</label>
            <InputText
                v-model="searchText"
                :placeholder="t('sharing.favorites.managementPage.searchPlaceholder')"
                class="search-input"
                @input="handleSearchChange"
            />
          </div>
          <Button
              :label="t('sharing.favorites.managementPage.clearFilters')"
              severity="secondary"
              size="small"
              @click="clearFilters"
              :disabled="!hasActiveFilters"
          />
        </div>
      </BaseCard>

      <!-- Favorites Table -->
      <BaseCard class="table-section">
        <DataTable
            :value="displayedFavorites"
            :loading="tableLoading"
            paginator
            :rows="pageSize"
            data-key="id"
            responsive-layout="scroll"
            class="favorites-table"
            v-model:selection="selectedRows"
            v-model:expandedRows="expandedRows"
            selection-mode="multiple"
        >
          <template #header>
            <div class="table-header">
              <span class="table-title">{{ t('sharing.favorites.managementPage.tableTitle') }}</span>
              <span class="table-counts">{{ t('favoriteHistory.filter.counts', { places: displayedFavorites.length, versions: displayedVersionCount }) }}</span>
            </div>
          </template>

          <template #empty>
            <div class="gp-empty-state">
              <i class="pi pi-map-marker gp-empty-state-icon"></i>
              <h3 class="gp-empty-state-title">{{ t('sharing.favorites.managementPage.empty.title') }}</h3>
              <p class="gp-empty-state-message">{{ t('sharing.favorites.managementPage.empty.message') }}</p>
            </div>
          </template>

          <!-- Selection Column -->
          <Column selectionMode="multiple" headerStyle="width: 3rem" class="selection-col"></Column>
          <Column expander headerStyle="width: 3rem" class="expander-col"></Column>

          <Column field="name" :header="t('sharing.favorites.managementPage.columns.name')" sortable class="name-col">
            <template #body="slotProps">
              <div class="name-cell">
                <i :class="getFavoriteIcon(slotProps.data.type)" class="type-icon"></i>
                <span>{{ slotProps.data.name }}</span>
                <Tag v-if="slotProps.data.status && slotProps.data.status !== 'ACTIVE'"
                     :value="t(`favoriteHistory.statusName.${slotProps.data.status}`)"
                     :severity="statusSeverity(slotProps.data.status)"
                     class="validity-tag"/>
                <Tag v-if="slotProps.data._versions.length > 1"
                     :value="t('favoriteHistory.table.versions', { count: slotProps.data._versions.length })"
                     severity="secondary"
                     class="validity-tag"/>
              </div>
              <div v-if="slotProps.data.validFrom || slotProps.data.validUntil" class="name-period">
                {{ statusText(slotProps.data, slotProps.data._versions) || periodText(slotProps.data) }}
              </div>
            </template>
          </Column>

          <Column field="type" :header="t('sharing.favorites.managementPage.columns.type')" sortable class="type-col" v-if="!isMobile">
            <template #body="slotProps">
              <Tag
                  :value="slotProps.data.type"
                  :severity="getTypeSeverity(slotProps.data.type)"
                  class="type-tag"
              />
            </template>
          </Column>

          <Column :header="t('sharing.favorites.managementPage.columns.location')" class="location-col" v-if="!isMobile">
            <template #body="slotProps">
              <div class="location-cell">
              <span v-if="slotProps.data.type === 'POINT'">
                {{ formatCoordinates(slotProps.data) }}
              </span>
                <span v-else>
                {{ t('sharing.favorites.managementPage.areaLocationCell', { bounds: formatAreaBounds(slotProps.data) }) }}
              </span>
              </div>
            </template>
          </Column>

          <Column field="city" :header="t('sharing.favorites.managementPage.columns.city')" sortable class="city-col" v-if="!isMobile && !isTablet">
            <template #body="slotProps">
              <span v-if="slotProps.data.city">{{ slotProps.data.city }}</span>
              <span v-else class="null-value">-</span>
            </template>
          </Column>

          <Column field="country" :header="t('sharing.favorites.managementPage.columns.country')" sortable class="country-col" v-if="!isMobile && !isTablet">
            <template #body="slotProps">
              <span v-if="slotProps.data.country">{{ slotProps.data.country }}</span>
              <span v-else class="null-value">-</span>
            </template>
          </Column>

          <Column :header="t('sharing.favorites.managementPage.columns.actions')" class="actions-col">
            <template #body="slotProps">
              <div class="actions-buttons">
                <Button
                    icon="pi pi-eye"
                    severity="primary"
                    size="small"
                    text
                    @click="viewDetails(slotProps.data)"
                    v-tooltip.top="t('sharing.favorites.managementPage.viewDetailsTooltip')"
                    class="action-button view-button"
                />
                <Button
                    icon="pi pi-pencil"
                    severity="secondary"
                    size="small"
                    text
                    @click="editFavorite(slotProps.data)"
                    v-tooltip.top="t('sharing.favorites.managementPage.editTooltip')"
                    class="action-button edit-button"
                />
                <Button
                    icon="pi pi-history"
                    severity="secondary"
                    size="small"
                    text
                    :aria-label="t('favoriteHistory.table.historyTooltip')"
                    @click="openHistory(slotProps.data)"
                    v-tooltip.top="t('favoriteHistory.table.historyTooltip')"
                    class="action-button history-button"
                />
                <Button
                    icon="pi pi-trash"
                    severity="danger"
                    size="small"
                    text
                    @click="deleteFavorite(slotProps.data)"
                    v-tooltip.top="t('sharing.favorites.managementPage.deleteTooltip')"
                    class="action-button delete-button"
                />
                <Button
                    icon="pi pi-map"
                    severity="info"
                    size="small"
                    text
                    @click="focusOnMap(slotProps.data)"
                    v-tooltip.top="t('sharing.favorites.managementPage.showOnMapTooltip')"
                    class="action-button map-button"
                />
              </div>
            </template>
          </Column>
          <template #expansion="slotProps">
            <ol class="version-rows" :aria-label="t('favoriteHistory.table.versionsLabel', { name: slotProps.data.name })">
              <li v-for="version in slotProps.data._versions" :key="version.id" class="version-row">
                <i :class="getFavoriteIcon(version.type)" class="type-icon" aria-hidden="true"></i>
                <span class="version-row-name">{{ version.name }}</span>
                <Tag :value="t(`favoriteHistory.statusName.${version.status}`)" :severity="statusSeverity(version.status)"/>
                <span class="version-row-period">
                  {{ periodText(version) }}<template v-if="statusText(version, slotProps.data._versions, statusNow)"> · {{ statusText(version, slotProps.data._versions, statusNow) }}</template>
                </span>
                <div class="version-row-actions">
                  <Button icon="pi pi-eye" size="small" text severity="secondary"
                          :aria-label="t('sharing.favorites.managementPage.viewDetailsTooltip')"
                          v-tooltip.top="t('sharing.favorites.managementPage.viewDetailsTooltip')"
                          @click="viewDetails(version)"/>
                  <Button icon="pi pi-history" size="small" text severity="secondary"
                          :aria-label="t('favoriteHistory.table.historyTooltip')"
                          v-tooltip.top="t('favoriteHistory.table.historyTooltip')"
                          @click="openHistory(version)"/>
                  <Button icon="pi pi-map" size="small" text severity="info"
                          :aria-label="t('sharing.favorites.managementPage.showOnMapTooltip')"
                          v-tooltip.top="t('sharing.favorites.managementPage.showOnMapTooltip')"
                          @click="focusOnMap(version)"/>
                </div>
              </li>
            </ol>
          </template>
        </DataTable>
      </BaseCard>

      <!-- Edit Dialog -->
      <EditFavoriteDialog
          :inert="isBulkSaving"
          v-if="selectedFavorite"
          :visible="showEditDialog"
          :header="t('place.detailsPage.editFavoriteDialogHeader')"
          :favorite-location="selectedFavorite"
          :queue-mode="bulkAddMode"
          @edit-favorite="(data) => handleEditSave(data, { onSuccess: loadFavorites })"
          @open-history="openHistory"
          @close="handleCloseEditDialog"
      />

      <!-- History of a place: its versions over time -->
      <FavoriteHistoryDialog
          :visible="showHistoryDialog"
          :history-id="historyTarget?.historyId"
          :focus-version-id="historyTarget?.id"
          :initial-action="historyTarget?.action || null"
          :queue-mode="bulkAddMode"
          @edit="editVersionFromHistory"
          @edit-pending="(id) => { showHistoryDialog = false; editPendingDefinition(id) }"
          @changed="loadFavorites"
          @close="showHistoryDialog = false"
      />

      <!-- Edit Timeline Regeneration Modal -->
      <TimelineRegenerationModal
          v-model:visible="editTimelineVisible"
          :type="editTimelineType"
          :job-id="editJobId"
          :job-progress="editJobProgress"
      />

      <!-- Reconcile Dialog -->
      <FavoriteReconcileDialog
          :visible="showReconcileDialog"
          :selected-results="selectedReconcileResults"
          :enabled-providers="enabledProviders"
          :reconcile-mode="reconcileMode"
          :total-records="totalRecords"
          :current-filters="{ type: selectedType, searchText: searchText }"
          :job-progress="reconciliationJobProgress"
          @close="showReconcileDialog = false"
          @reconcile="handleReconcile"
          @reconcile-complete="handleReconcileComplete"
      />

      <!-- Add Favorite Dialog -->
      <AddFavoriteDialog
          :visible="showAddDialog"
          :queue-mode="bulkAddMode"
          :header="addDialogHeader"
          :initial-name="addDialogInitialName"
          @add-to-favorites="handleAddFavorite"
          @close="handleCloseAddDialog"
      />

      <!-- Bulk Edit Dialog -->
      <BulkEditDialog
          :visible="showBulkEditDialog"
          :selected-items="selectedRows"
          :item-type-name="t('sharing.favorites.managementPage.itemTypeName')"
          :store="favoritesStore"
          :bulk-update-method="bulkAddMode ? 'queueBulkUpdate' : 'bulkUpdateFavorites'"
          distinct-values-method="fetchDistinctValues"
          @close="showBulkEditDialog = false"
          @save="handleBulkEditSave"
      />

      <!-- Bulk Save Confirm Dialog -->
      <BulkSaveConfirmDialog
          :visible="showBulkSaveDialog"
          :points-count="pendingPointsCount"
          :areas-count="pendingAreasCount"
          :updates-count="Object.keys(favoritesStore.pendingUpdates).filter(id => !favoritesStore.pendingDeletes[id]).length + favoritesStore.pendingOperations.length"
          :deletes-count="Object.keys(favoritesStore.pendingDeletes).length"
          :loading="isBulkSaving"
          @close="showBulkSaveDialog = false"
          @confirm="handleBulkSaveConfirm"
      />

      <!-- Confirm Dialog -->
      <ConfirmDialog></ConfirmDialog>

      <!-- Timeline Regeneration Modal -->
      <TimelineRegenerationModal
          v-model:visible="timelineRegenerationVisible"
          :type="timelineRegenerationType"
          :job-id="currentJobId"
          :job-progress="jobProgress"
      />

      <!-- Context Menus -->
      <ContextMenu
          ref="mapContextMenuRef"
          :model="mapMenuItems"
          :popup="true"
      />

      <ContextMenu
          ref="favoriteContextMenuRef"
          :model="favoriteMenuItems"
          :popup="true"
      />

      <ContextMenu
          ref="pendingFavoriteContextMenuRef"
          :model="pendingFavoriteMenuItems"
          :popup="true"
      />
    </PageContainer>
  </AppLayout>
</template>

<script setup>
import {ref, computed, onMounted, onUnmounted, watch, nextTick} from 'vue'
import {useI18n} from 'vue-i18n'
import {useRouter, onBeforeRouteLeave} from 'vue-router'
import {useToast} from 'primevue/usetoast'
import {useConfirm} from 'primevue/useconfirm'
import {useFavoritesStore} from '@/stores/favorites'
import {useGeocodingStore} from '@/stores/geocoding'
import AreaDrawingControls from '@/components/maps/AreaDrawingControls.vue'
import {useAreaDrawingRuntime} from '@/composables/useAreaDrawingRuntime'
import {useFavoriteReconciliationProgress} from '@/composables/useFavoriteReconciliationProgress'
import {getFriendlyErrorMessage} from '@/utils/errorHandler'
import {
  getTripPlanSuggestionCoordinates,
  useTripPlanLocationSearch
} from '@/composables/useTripPlanLocationSearch'
import BaseMap from '@/components/maps/BaseMap.vue'
import {createFavoritesManagementMapAdapter} from '@/maps/favoritesManagement/runtime/createFavoritesManagementMapAdapter'
import {
  extractLatLng,
  getAreaCenterLatLng,
  getAreaPolygonLngLat,
  getFavoritePointLatLng
} from '@/maps/favoritesManagement/shared/favoritesManagementGeometry'

import AppLayout from '@/components/ui/layout/AppLayout.vue'
import PageContainer from '@/components/ui/layout/PageContainer.vue'
import BaseCard from '@/components/ui/base/BaseCard.vue'
import EditFavoriteDialog from '@/components/dialogs/EditFavoriteDialog.vue'
import FavoriteHistoryDialog from '@/components/favorites/FavoriteHistoryDialog.vue'
import AddFavoriteDialog from '@/components/dialogs/AddFavoriteDialog.vue'
import FavoriteReconcileDialog from '@/components/dialogs/FavoriteReconcileDialog.vue'
import TimelineRegenerationModal from '@/components/dialogs/TimelineRegenerationModal.vue'
import PendingFavoritesPanel from '@/components/favorites/PendingFavoritesPanel.vue'
import BulkSaveConfirmDialog from '@/components/dialogs/BulkSaveConfirmDialog.vue'
import BulkEditDialog from '@/components/dialogs/BulkEditDialog.vue'
import TripPlanLocationSearchInput from '@/components/trips/TripPlanLocationSearchInput.vue'

// PrimeVue
import DataTable from 'primevue/datatable'
import Column from 'primevue/column'
import Button from 'primevue/button'
import Tag from 'primevue/tag'
import Select from 'primevue/select'
import InputText from 'primevue/inputtext'
import ContextMenu from 'primevue/contextmenu'
import ConfirmDialog from 'primevue/confirmdialog'

import {useTimelineRegeneration} from '@/composables/useTimelineRegeneration'
import {useFavoriteEditor} from '@/composables/useFavoriteEditor'
import {useFavoriteHistoryFormat} from '@/composables/useFavoriteHistoryFormat'
import {groupHistories, representativeOf, matchesName, matchesStatusFilter, statusAt, STATUS, statusSeverity, hasOtherHistoryPeriods} from '@/utils/favoriteHistory'

// Store and utils
const {t} = useI18n()
const favoritesStore = useFavoritesStore()
const geocodingStore = useGeocodingStore()
const toast = useToast()
const router = useRouter()
const confirm = useConfirm()

// Timeline regeneration composable (for delete operations)
const {
  timelineRegenerationVisible,
  timelineRegenerationType,
  currentJobId,
  jobProgress,
  withTimelineRegeneration
} = useTimelineRegeneration()

// Favorite editor composable (for edit operations)
const {
  showDialog: showEditDialog,
  selectedFavorite,
  openEditor: openFavoriteEditor,
  closeEditor: handleCloseEditDialog,
  handleSave: saveFavoriteImmediately,
  timelineRegenerationVisible: editTimelineVisible,
  timelineRegenerationType: editTimelineType,
  currentJobId: editJobId,
  jobProgress: editJobProgress
} = useFavoriteEditor()

// Reconciliation progress tracking
const {
  jobProgress: reconciliationJobProgress,
  startPolling,
  reset: resetReconciliationProgress
} = useFavoriteReconciliationProgress()

// Reactive state
const isMobile = ref(false)
const isTablet = ref(false)
const selectedType = ref(null)
const searchText = ref('')
const pageSize = ref(50)

// Loading states
const isLoading = ref(false)
const tableLoading = ref(false)

// Dialog states
const showBulkEditDialog = ref(false)
const selectedRows = ref([])
const showAddDialog = ref(false)
const showReconcileDialog = ref(false)
const showBulkSaveDialog = ref(false)
const reconcileMode = ref('selected') // 'selected' | 'all'
const enabledProviders = ref([])
const addDialogHeader = ref(t('sharing.favorites.managementPage.addPointHeader'))
const addDialogInitialName = ref('')
const pendingAddCoordinates = ref(null)
const pendingAddBounds = ref(null)

const {
  query: placeSearchQuery,
  suggestions: placeSearchSuggestions,
  isLoading: isPlaceSearchLoading,
  error: placeSearchError,
  search: handlePlaceSearchComplete,
  reset: resetPlaceSearch
} = useTripPlanLocationSearch({
  getBias: () => getMapSearchBias(),
  excludeSavedFavorites: true,
  fallbackLabel: t('place.map.defaultLocationName'),
  geocodingGroupLabel: t('sharing.favorites.managementPage.placeFallbackLabel'),
  providerGroupPrefix: ''
})

// Bulk add mode states
const bulkAddMode = ref(false)
const isBulkSaving = ref(false)



// Context menu refs
const mapContextMenuRef = ref(null)
const favoriteContextMenuRef = ref(null)
const pendingFavoriteContextMenuRef = ref(null)
const favoriteContextMenuActive = ref(false)
const contextMenuLatLng = ref(null)
const selectedPendingFavorite = ref(null)

// Map state
const baseMapRef = ref(null)
const mapInstance = ref(null)
const mapAdapter = ref(null)
const mapCenter = ref([51.505, -0.09])
const mapZoom = ref(13)
const shouldAutoFitMap = ref(false)
const isMapBootstrapReady = ref(false)

// Rectangle drawing composable
const {
  drawingState,
  clearPointerPreview,
  undoPoint,
  finishPolygon,
  isDrawing,
  initialize: initializeDrawing,
  startDrawing,
  stopDrawing,
  cleanupTempLayer
} = useAreaDrawingRuntime({
  onRectangleCreated: (data) => {
    // Store bounds for area favorite
    const bounds = data.bounds
    const southWest = bounds.getSouthWest()
    const northEast = bounds.getNorthEast()

    pendingAddBounds.value = {
      geometry: data.geometry,
      southWestLat: southWest.lat,
      southWestLon: southWest.lng,
      northEastLat: northEast.lat,
      northEastLon: northEast.lng
    }
    pendingAddCoordinates.value = null
    addDialogInitialName.value = ''

    // Show add dialog for area
    addDialogHeader.value = t('sharing.favorites.managementPage.addAreaHeader')
    showAddDialog.value = true
  }
})

// Helper function to extract error message
const getErrorMessage = (error, fallbackMessage) => {
  return getFriendlyErrorMessage(error, fallbackMessage)
}

// Computed properties
const allFavorites = computed(() => favoritesStore.previewFavorites)

// Status of the places listed: those that apply now by default; past and scheduled ones on request
const statusFilter = ref('active')
const statusNow = ref(Date.now())
watch(statusFilter, () => { statusNow.value = Date.now() }, { flush: 'sync' })
const expandedRows = ref({})
const statusOptions = computed(() => ['active', 'scheduled', 'past', 'all'].map(value => ({
  value, label: t(`favoriteHistory.filter.${value}`)
})))

// One row per place: the version that stands for its history, with all its versions
const displayedGroups = computed(() => {
  const searchLower = (searchText.value || '').trim().toLowerCase()
  const versions = allFavorites.value.map(version => ({ ...version, status: statusAt(version, statusNow.value) }))
  return groupHistories(versions, statusNow.value).filter(group => {
    if (!matchesStatusFilter(group, statusFilter.value)) return false
    if (selectedType.value && !group.versions.some(version => version.type === selectedType.value)) return false
    // A place is found by any of its names, or its city and country
    return !searchLower || matchesName(group, searchLower) || group.versions.some(version =>
        version.city?.toLowerCase().includes(searchLower) || version.country?.toLowerCase().includes(searchLower))
  })
})

const displayedFavorites = computed(() => displayedGroups.value.flatMap(group => {
  const representative = representativeOf(group.versions.filter(version => statusFilter.value === 'all'
    || version.status === STATUS[statusFilter.value.toUpperCase()]), statusNow.value)
  return representative ? [{ ...representative, _versions: group.versions }] : []
}))

const displayedVersionCount = computed(() =>
    displayedGroups.value.reduce((count, group) => count + group.versions.length, 0))

/** The versions shown on the map: those of the listed places that match the status filter, worded for popups. */
const mapFavorites = computed(() => displayedGroups.value.flatMap(group => group.versions
    .filter(version => statusFilter.value === 'all'
        || version.status === STATUS[statusFilter.value.toUpperCase()])
    .map(version => ({
      ...version,
      periodText: periodText(version),
      statusText: statusText(version, group.versions, statusNow.value) || t(`favoriteHistory.statusName.${version.status}`)
    }))))

const totalRecords = computed(() => displayedFavorites.value.length)

const typeOptions = computed(() => [
  {label: t('sharing.favorites.managementPage.allTypes'), value: null},
  {label: t('sharing.favorites.managementPage.typePoint'), value: 'POINT'},
  {label: t('sharing.favorites.managementPage.typeArea'), value: 'AREA'}
])

const hasActiveFilters = computed(() =>
    selectedType.value !== null || statusFilter.value !== 'active' || (searchText.value && searchText.value.trim() !== '')
)

const selectedReconcileResults = computed(() => {
  return selectedRows.value.length > 0 ? selectedRows.value : []
})

// Pending favorites computed properties
const hasPendingFavorites = computed(() => favoritesStore.hasPendingFavorites)
const pendingCount = computed(() => favoritesStore.pendingCount)
const pendingPointsCount = computed(() => favoritesStore.getPendingPoints.length)
const pendingAreasCount = computed(() => favoritesStore.getPendingAreas.length)
const pendingPoints = computed(() => favoritesStore.getPendingPoints)
const pendingAreas = computed(() => favoritesStore.getPendingAreas)

// Context menu items
const mapMenuItems = computed(() => [
  {
    label: t('sharing.favorites.managementPage.contextMenu.addToFavorites'),
    icon: 'pi pi-star',
    command: () => {
      handleAddPointFromContextMenu()
    }
  },
  {
    label: t('sharing.favorites.managementPage.contextMenu.addAreaToFavorites'),
    icon: 'pi pi-th-large',
    command: () => {
      handleAddAreaFromContextMenu()
    }
  }
])

const favoriteMenuItems = computed(() => [
  {
    label: t('sharing.favorites.managementPage.contextMenu.viewAllVisits'),
    icon: 'pi pi-chart-line',
    command: () => {
      if (selectedFavorite.value) {
        viewDetails(selectedFavorite.value)
      }
    }
  },
  {
    separator: true
  },
  {
    label: t('sharing.favorites.managementPage.editTooltip'),
    icon: 'pi pi-pencil',
    command: () => {
      if (selectedFavorite.value) {
        editFavorite(selectedFavorite.value)
      }
    }
  },
  {
    label: t('favoriteHistory.table.historyTooltip'),
    icon: 'pi pi-history',
    command: () => {
      if (selectedFavorite.value) {
        openHistory(selectedFavorite.value)
      }
    }
  },
  {
    label: t('sharing.favorites.managementPage.deleteTooltip'),
    icon: 'pi pi-trash',
    command: () => {
      if (selectedFavorite.value) {
        deleteFavorite(selectedFavorite.value)
      }
    }
  }
])

const pendingFavoriteMenuItems = computed(() => [
  { label: t('favoriteHistory.actions.edit'), icon: 'pi pi-pencil',
    command: () => editPendingDefinition(selectedPendingFavorite.value) },
  {
    label: t('sharing.favorites.managementPage.contextMenu.removeFromPending'),
    icon: 'pi pi-trash',
    command: () => {
      if (selectedPendingFavorite.value) {
        handleRemovePending(selectedPendingFavorite.value)
      }
    }
  }
])

// Methods
const handleResize = () => {
  isMobile.value = window.innerWidth < 768
  isTablet.value = window.innerWidth >= 768 && window.innerWidth < 1024
  pageSize.value = isMobile.value ? 25 : 50
}

let searchTimeout = null
const handleSearchChange = () => {
  clearTimeout(searchTimeout)
  searchTimeout = setTimeout(() => {
    // Search is reactive through computed property
  }, 500)
}

const handleFilterChange = () => {
  // Filter is reactive through computed property
}

const clearFilters = () => {
  selectedType.value = null
  statusFilter.value = 'active'
  searchText.value = ''
}

const getMapSearchBias = () => {
  if (mapInstance.value?.getCenter) {
    const center = mapInstance.value.getCenter()
    const lat = Number(center?.lat)
    const lon = Number(center?.lng ?? center?.lon)
    if (Number.isFinite(lat) && Number.isFinite(lon)) {
      return {lat, lon}
    }
  }

  const fallbackLat = Number(mapCenter.value?.[0])
  const fallbackLon = Number(mapCenter.value?.[1])
  if (Number.isFinite(fallbackLat) && Number.isFinite(fallbackLon)) {
    return {lat: fallbackLat, lon: fallbackLon}
  }

  return null
}

const handlePlaceSearchSelect = (suggestion) => {
  const coordinates = getTripPlanSuggestionCoordinates(suggestion)

  if (!coordinates) {
    toast.add({
      severity: 'warn',
      summary: t('sharing.favorites.managementPage.toasts.placeUnavailableSummary'),
      detail: t('sharing.favorites.managementPage.toasts.placeUnavailableDetail'),
      life: 4000
    })
    return
  }

  const point = {lat: coordinates.latitude, lng: coordinates.longitude}
  pendingAddCoordinates.value = point
  pendingAddBounds.value = null
  addDialogHeader.value = t('sharing.favorites.managementPage.addPointHeader')
  addDialogInitialName.value = suggestion?.title?.trim() || suggestion?.displayName?.trim() || ''

  mapAdapter.value?.setTempPoint?.(point)
  mapAdapter.value?.focusOnPoint?.(point, {zoom: 16})

  resetPlaceSearch()
  showAddDialog.value = true
}

const getFavoriteIcon = (type) => {
  return type === 'POINT' ? 'pi pi-map-marker' : 'pi pi-th-large'
}

const getTypeSeverity = (type) => {
  return type === 'POINT' ? 'success' : 'info'
}

const formatCoordinates = (favorite) => {
  if (favorite.latitude && favorite.longitude) {
    return `${favorite.latitude.toFixed(6)}, ${favorite.longitude.toFixed(6)}`
  }
  return '-'
}

const formatAreaBounds = (favorite) => {
  if (favorite.northEastLat && favorite.northEastLon && favorite.southWestLat && favorite.southWestLon) {
    return `${favorite.southWestLat.toFixed(4)}, ${favorite.southWestLon.toFixed(4)} to ${favorite.northEastLat.toFixed(4)}, ${favorite.northEastLon.toFixed(4)}`
  }
  return '-'
}

const viewDetails = (favorite) => {
  router.push(`/app/place-details/favorite/${favorite.id}`)
}

const handleEditSave = (data, options) => {
  if (isBulkSaving.value) return
  if (bulkAddMode.value) {
    try {
    if (data.tempId) {
      const split = favoritesStore.pendingOperations.find(item => item.tempId === data.tempId)
      if (data.tempId.startsWith('update-')) {
        favoritesStore.queueUpdate({ ...data, tempId: undefined })
      } else if (split) {
        Object.assign(split, { name: data.name, city: data.city, country: data.country, at: data.validFrom,
          latitude: data.type === 'POINT' ? data.latitude : null,
          longitude: data.type === 'POINT' ? data.longitude : null, ...(data.geometry ? { geometry: data.geometry } : {}),
          label: t('favoriteHistory.summary.split', { name: split.versionName, newName: data.name, date: formatBound(data.validFrom) }) })
        favoritesStore.refreshPendingPreview(split.tempId)
      } else {
        const pending = [...favoritesStore.pendingFavorites.points, ...favoritesStore.pendingFavorites.areas]
          .find(item => item.tempId === data.tempId)
        if (pending) Object.assign(pending, { name: data.name, validFrom: data.validFrom, validUntil: data.validUntil,
          ...(data.type === 'POINT' ? { lat: data.latitude, lon: data.longitude }
            : { geometry: data.geometry, northEastLat: data.northEastLat, northEastLon: data.northEastLon,
              southWestLat: data.southWestLat, southWestLon: data.southWestLon }) })
      }
    } else if (data.scope === 'from') {
      // A change from a date on is queued as a history change of the saved version
      const original = allFavorites.value.find(item => item.id === data.id)
      const ring = data.type === 'AREA' ? getAreaPolygonLngLat(data) : null
      favoritesStore.queueHistoryOperation({
        type: 'SPLIT', favoriteId: data.id, at: data.effectiveFrom, name: data.name,
        // As edited: an absent city or country keeps the current one, a cleared one clears it
        city: data.city, country: data.country,
        ...(data.position || {}),
        ...(ring ? {geometry: {type: 'Polygon', coordinates: [ring]}} : {}),
        versionName: original?.name || data.name,
        label: t('favoriteHistory.summary.split', {name: original?.name || data.name, newName: data.name,
          date: formatBound(data.effectiveFrom)})
      })
    } else {
      favoritesStore.queueUpdate(data)
    }
    handleCloseEditDialog()
    } catch (error) { toast.add({ severity: 'warn', summary: t('favoriteHistory.dialog.pending'), detail: error.message || errorText(error), life: 5000 }) }
    return
  }
  return saveFavoriteImmediately(data, options)
}

const editFavorite = (favorite) => {
  if (isBulkSaving.value) return
  openFavoriteEditor(favorite)
}

// The history of a place: its versions over time, edited in one dialog from the table, the map and the editor
const showHistoryDialog = ref(false)
const historyTarget = ref(null)
const {periodText, statusText, formatBound, errorText} = useFavoriteHistoryFormat()

/**
 * Opens the history of the favorite's place on that version.
 * @param action a change to start on it, such as 'delete'
 */
const openHistory = (favorite, action = null) => {
  if (isBulkSaving.value || !favorite?.historyId) return
  handleCloseEditDialog()
  historyTarget.value = {historyId: favorite.historyId, id: favorite.id, action}
  showHistoryDialog.value = true
}

/** The full favorite of a version chosen in the history dialog, for the editor and its map. */
const editVersionFromHistory = (version) => {
  const favorite = allFavorites.value.find(item => item.id === version.id) || version
  showHistoryDialog.value = false
  editFavorite({ ...favorite, initialScope: version.initialScope })
}

const deleteFavorite = (favorite) => {
  if (isBulkSaving.value) return
  if (hasOtherHistoryPeriods(favorite, allFavorites.value)) {
    openHistory(favorite, 'delete')
    return
  }
  confirm.require({
    message: t('favoriteHistory.ux.singleDelete', { name: favorite.name }),
    header: t('sharing.favorites.managementPage.toasts.deleteConfirmHeader'),
    icon: 'pi pi-exclamation-triangle',
    accept: () => {
      if (bulkAddMode.value) {
        const queue = () => {
          try { favoritesStore.queueDelete(favorite); selectedRows.value = selectedRows.value.filter(item => item.id !== favorite.id) }
          catch (error) { toast.add({ severity: 'warn', summary: t('favoriteHistory.dialog.pending'), detail: error.message, life: 5000 }) }
        }
        if (favoritesStore.pendingUpdates[favorite.id]) nextTick(() => confirm.require({ message: t('favoriteHistory.ux.dropUpdate'), header: t('favoriteHistory.actions.delete'),
          accept: () => { favoritesStore.removeFromPending('update-' + favorite.id); queue() } }))
        else queue()
        return
      }
      // Capture values to avoid closure issues
      const favoriteId = favorite.id
      const favoriteName = favorite.name

      const action = () => favoritesStore.deleteFavorite(favoriteId, favorite.historyRevision)
      withTimelineRegeneration(action, {
        modalType: 'favorite-delete',
        successMessage: t('sharing.favorites.managementPage.toasts.deleteSuccessMessage', { name: favoriteName }),
        errorMessage: t('sharing.favorites.managementPage.toasts.deleteFailedMessage'),
        onSuccess: () => {
          // Refresh favorites list from the store
          loadFavorites()
        }
      })
    }
  })
}


const bulkEditSelected = () => {
  if (isBulkSaving.value) return
  showBulkEditDialog.value = true
}

const handleBulkEditSave = async () => {
  // Dialog handles the save, we just need to refresh and clear selection
  selectedRows.value = []
  await loadFavorites()
}

const reconcileSelected = () => {
  reconcileMode.value = 'selected'
  showReconcileDialog.value = true
}

const reconcileAll = () => {
  selectedRows.value = []
  reconcileMode.value = 'all'
  showReconcileDialog.value = true
}

const handleReconcile = async (reconcileData) => {
  try {
    // Start bulk reconciliation job
    const result = await favoritesStore.startBulkReconciliation(reconcileData)
    const jobId = result.jobId

    // Start polling for progress
    await startPolling(jobId)

    // Dialog will auto-close when job completes
  } catch (error) {
    console.error('Error starting favorite reconciliation:', error)
    toast.add({
      severity: 'error',
      summary: t('sharing.favorites.managementPage.toasts.reconciliationFailedSummary'),
      detail: getErrorMessage(error, t('sharing.favorites.managementPage.toasts.reconciliationFailedDetail')),
      life: 5000
    })
    showReconcileDialog.value = false
  }
}

const handleReconcileComplete = async () => {
  const progress = reconciliationJobProgress.value

  const successMsg = t('sharing.favorites.managementPage.toasts.reconciliationCompleteDetail', { success: progress.successCount, total: progress.totalItems })
  const severity = progress.failedCount > 0 ? 'warn' : 'success'

  toast.add({
    severity: severity,
    summary: t('sharing.favorites.managementPage.toasts.reconciliationCompleteSummary'),
    detail: successMsg,
    life: 5000
  })

  // Reset state
  selectedRows.value = []
  resetReconciliationProgress()

  // Reload data
  await loadFavorites()

  // Close dialog
  showReconcileDialog.value = false
}

const loadEnabledProviders = async () => {
  try {
    const providers = await geocodingStore.fetchEnabledProviders()
    enabledProviders.value = providers
  } catch (error) {
    console.error('Error loading enabled providers:', error)
  }
}

const applyInitialMapCenterFromData = () => {
  const firstPointFavorite = allFavorites.value.find((favorite) => favorite?.type === 'POINT')
  if (firstPointFavorite) {
    const point = getFavoritePointLatLng(firstPointFavorite)
    if (point) {
      mapCenter.value = [point.lat, point.lng]
      return
    }
  }

  const firstAreaFavorite = allFavorites.value.find((favorite) => favorite?.type === 'AREA')
  if (firstAreaFavorite) {
    const center = getAreaCenterLatLng(firstAreaFavorite)
    if (center) {
      mapCenter.value = [center.lat, center.lng]
    }
  }
}

const markFavoriteContextMenuHandled = () => {
  favoriteContextMenuActive.value = true
  setTimeout(() => {
    favoriteContextMenuActive.value = false
  }, 120)
}

const showContextMenu = (menuRef, originalEvent) => {
  if (!menuRef?.value || !originalEvent) {
    return
  }

  setTimeout(() => {
    menuRef.value.show(originalEvent)
  }, 0)
}

const renderMapMarkers = () => {
  if (!mapAdapter.value) {
    return
  }

  mapAdapter.value.render({
    favorites: mapFavorites.value,
    pendingPoints: pendingPoints.value,
    pendingAreas: pendingAreas.value,
    autoFit: shouldAutoFitMap.value && !pendingAddCoordinates.value
  })

  shouldAutoFitMap.value = false
}

const handleAddPointFromContextMenu = () => {
  if (!contextMenuLatLng.value) return

  // Store coordinates
  pendingAddCoordinates.value = {
    lat: contextMenuLatLng.value.lat,
    lng: contextMenuLatLng.value.lng
  }
  pendingAddBounds.value = null
  addDialogInitialName.value = ''

  mapAdapter.value?.setTempPoint?.(contextMenuLatLng.value)

  // Show add dialog
  addDialogHeader.value = t('sharing.favorites.managementPage.addPointHeader')
  showAddDialog.value = true
}

const handleAddAreaFromContextMenu = () => {
  if (!mapInstance.value) return

  // Start rectangle drawing
  startDrawing()

  toast.add({
    severity: 'info',
    summary: t('sharing.favorites.managementPage.toasts.drawAreaSummary'),
    detail: t('sharing.favorites.managementPage.toasts.drawAreaDetail'),
    life: 5000
  })
}

const handleAddFavorite = (name, period = {}) => {
  if (isBulkSaving.value) return
  if (!name || !name.trim()) return

  // If bulk mode is enabled, add to pending list instead of immediate save
  if (bulkAddMode.value) {
    if (pendingAddCoordinates.value) {
      favoritesStore.addPointToPending(
        name.trim(),
        pendingAddCoordinates.value.lat,
        pendingAddCoordinates.value.lng,
        period
      )
      toast.add({
        severity: 'info',
        summary: t('sharing.favorites.managementPage.toasts.addedToPendingSummary'),
        detail: t('sharing.favorites.managementPage.toasts.addedToPendingDetail', { name }),
        life: 3000
      })
    } else if (pendingAddBounds.value) {
      favoritesStore.addAreaToPending(
        name.trim(),
        pendingAddBounds.value.northEastLat,
        pendingAddBounds.value.northEastLon,
        pendingAddBounds.value.southWestLat,
        pendingAddBounds.value.southWestLon,
        pendingAddBounds.value.geometry,
        period
      )
      toast.add({
        severity: 'info',
        summary: t('sharing.favorites.managementPage.toasts.addedToPendingSummary'),
        detail: t('sharing.favorites.managementPage.toasts.areaAddedToPendingDetail', { name }),
        life: 3000
      })
    }

    // Close dialog and clean up
    showAddDialog.value = false
    pendingAddCoordinates.value = null
    pendingAddBounds.value = null
    addDialogInitialName.value = ''
    mapAdapter.value?.clearTempPoint?.()
    cleanupTempLayer()

    // Update map to show pending markers WITHOUT auto-fitting
    shouldAutoFitMap.value = false
    renderMapMarkers()
    return
  }

  // EXISTING CODE: immediate save with timeline regeneration
  let action
  let successMessage

  // Capture the values immediately to avoid closure issues
  if (pendingAddCoordinates.value) {
    const lat = pendingAddCoordinates.value.lat
    const lng = pendingAddCoordinates.value.lng
    action = () => favoritesStore.addPointToFavorites(
        name.trim(),
        lat,
        lng,
        period
    )
    successMessage = t('sharing.favorites.managementPage.toasts.favoriteAddedMessage', { name })
  } else if (pendingAddBounds.value) {
    const geometry = pendingAddBounds.value.geometry
    const northEastLat = pendingAddBounds.value.northEastLat
    const northEastLon = pendingAddBounds.value.northEastLon
    const southWestLat = pendingAddBounds.value.southWestLat
    const southWestLon = pendingAddBounds.value.southWestLon
    action = () => favoritesStore.addAreaToFavorites(
        name.trim(),
        northEastLat,
        northEastLon,
        southWestLat,
        southWestLon,
        geometry,
        period
    )
    successMessage = t('sharing.favorites.managementPage.toasts.areaFavoriteAddedMessage', { name })
  } else {
    return // Should not happen
  }

  withTimelineRegeneration(action, {
    modalType: 'favorite',
    successMessage: successMessage,
    errorMessage: t('sharing.favorites.managementPage.toasts.addFavoriteFailedMessage'),
    onSuccess: () => {
      // Keep the draft until the server accepts it.
      showAddDialog.value = false
      pendingAddCoordinates.value = null
      pendingAddBounds.value = null
      addDialogInitialName.value = ''
      mapAdapter.value?.clearTempPoint?.()
      cleanupTempLayer()

      // Refresh data after successful addition
      loadFavorites()
    }
  })
}

const handleCloseAddDialog = () => {
  showAddDialog.value = false
  pendingAddCoordinates.value = null
  pendingAddBounds.value = null
  addDialogInitialName.value = ''

  mapAdapter.value?.clearTempPoint?.()

  // Stop drawing if active and clean up temp layer
  if (isDrawing()) {
    stopDrawing()
  }
  cleanupTempLayer()

  // Reset cursor
  if (mapInstance.value) {
    mapInstance.value.getContainer().style.cursor = ''
  }
}

// Bulk mode methods
const toggleBulkMode = () => {
  if (isBulkSaving.value || hasPendingFavorites.value) return
  bulkAddMode.value = !bulkAddMode.value
  const modeText = bulkAddMode.value
    ? t('sharing.favorites.managementPage.toasts.bulkModeEnabled')
    : t('sharing.favorites.managementPage.toasts.bulkModeDisabled')
  const followUp = bulkAddMode.value
    ? t('sharing.favorites.managementPage.toasts.bulkModeFollowUpEnabled')
    : t('sharing.favorites.managementPage.toasts.bulkModeFollowUpDisabled')
  toast.add({
    severity: bulkAddMode.value ? 'success' : 'info',
    summary: t('sharing.favorites.managementPage.toasts.bulkModeSummary'),
    detail: t('sharing.favorites.managementPage.toasts.bulkModeDetail', { state: modeText, followUp }),
    life: 4000
  })
}

const handleBulkSaveClick = () => {
  showBulkSaveDialog.value = true
}

const handleBulkSaveConfirm = async () => {
  if (isBulkSaving.value || !hasPendingFavorites.value) return
  isBulkSaving.value = true

  try {
    const action = async () => {
      const result = await favoritesStore.applyPendingChanges()
      return result
    }

    await withTimelineRegeneration(action, {
      modalType: 'favorite',
      successMessage: t('sharing.favorites.managementPage.toasts.bulkSaveSuccessMessage', { count: pendingCount.value }),
      // Renames and city or country edits leave the timeline as it is, so no job is started for them
      noJobMessage: t('sharing.favorites.managementPage.toasts.bulkSaveSavedMessage', { count: pendingCount.value }),
      errorMessage: t('sharing.favorites.managementPage.toasts.bulkSaveErrorMessage'),
      errorFormatter: errorText,
      onSuccess: () => {
        loadFavorites()
        selectedRows.value = []
        bulkAddMode.value = false
      }
    })

    if (!hasPendingFavorites.value) showBulkSaveDialog.value = false
  } catch (error) {
    console.error('Error bulk saving favorites:', error)
    toast.add({
      severity: 'error',
      summary: t('sharing.favorites.managementPage.toasts.bulkSaveFailedSummary'),
      detail: getErrorMessage(error, t('sharing.favorites.managementPage.toasts.bulkSaveFailedDetail')),
      life: 5000
    })
  } finally {
    isBulkSaving.value = false
  }
}

const handleClearPending = () => {
  if (isBulkSaving.value) return
  confirm.require({
    message: t('sharing.favorites.managementPage.toasts.clearPendingConfirmMessage', { count: pendingCount.value }),
    header: t('sharing.favorites.managementPage.toasts.clearPendingConfirmHeader'),
    icon: 'pi pi-exclamation-triangle',
    accept: () => {
      favoritesStore.clearPending()
      renderMapMarkers()
      toast.add({
        severity: 'info',
        summary: t('sharing.favorites.managementPage.toasts.clearedSummary'),
        detail: t('sharing.favorites.managementPage.toasts.clearedDetail'),
        life: 3000
      })
    }
  })
}

const reviewPendingChanges = async () => {
  try {
    await favoritesStore.reviewPendingChanges()
  } catch (error) {
    toast.add({ severity: 'error', summary: t('common.error'), detail: errorText(error), life: 5000 })
  }
}

const editPendingDefinition = (tempId) => {
  if (isBulkSaving.value) return
  const point = favoritesStore.pendingFavorites.points.find(item => item.tempId === tempId)
  const area = favoritesStore.pendingFavorites.areas.find(item => item.tempId === tempId)
  const split = favoritesStore.pendingOperations.find(item => item.tempId === tempId && item.type === 'SPLIT')
  if (point) openFavoriteEditor({ ...point, type: 'POINT', latitude: point.lat, longitude: point.lon })
  else if (area) openFavoriteEditor({ ...area, type: 'AREA' })
  else if (tempId.startsWith('update-')) {
    const update = favoritesStore.pendingUpdates[tempId.slice(7)]
    const base = favoritesStore.getFavoriteById(update?.id)
    if (base && update) openFavoriteEditor({ ...base, ...update, tempId, pendingGeometry: true, originalDefinition: base,
      latitude: update.position?.latitude ?? base.latitude, longitude: update.position?.longitude ?? base.longitude })
  } else if (split) {
    const base = allFavorites.value.find(item => item.id === split.favoriteId)
    if (base) openFavoriteEditor({ ...base, ...split, type: base.type, historyId: null, originalDefinition: favoritesStore.getFavoriteById(base.id),
      pendingSplit: true, validFrom: split.at, validUntil: base.validUntil,
      latitude: split.latitude ?? base.latitude, longitude: split.longitude ?? base.longitude })
  }
}

const handleRemovePending = (tempId) => {
  if (isBulkSaving.value) return
  favoritesStore.removeFromPending(tempId)
  renderMapMarkers()
  toast.add({
    severity: 'info',
    summary: t('sharing.favorites.managementPage.toasts.removedSummary'),
    detail: t('sharing.favorites.managementPage.toasts.removedDetail'),
    life: 3000
  })
}





const focusOnMap = (favorite) => {
  mapAdapter.value?.focusOnFavorite?.(favorite)
}

const loadFavorites = async () => {
  try {
    isLoading.value = true
    tableLoading.value = true
    await favoritesStore.fetchFavoritePlaces()

    if (!mapInstance.value) {
      applyInitialMapCenterFromData()
    }

    // Update map markers with auto-fit enabled
    if (mapInstance.value && mapAdapter.value) {
      shouldAutoFitMap.value = true
      renderMapMarkers()
    }
  } catch (error) {
    console.error('Error loading favorites:', error)
    toast.add({
      severity: 'error',
      summary: t('common.error'),
      detail: t('sharing.favorites.managementPage.toasts.loadFailedDetail'),
      life: 3000
    })
  } finally {
    isLoading.value = false
    tableLoading.value = false
  }
}

// Map initialization
const handleMapReady = (map) => {
  mapInstance.value = map

  if (mapAdapter.value) {
    mapAdapter.value.cleanup()
  }

  mapAdapter.value = createFavoritesManagementMapAdapter(mapInstance.value, {
    onFavoriteContextMenu: ({ favorite, originalEvent }) => {
      handleFavoriteContextMenu(originalEvent, favorite)
    },
    onPendingFavoriteContextMenu: ({ pendingFavorite, originalEvent }) => {
      handlePendingFavoriteContextMenu(originalEvent, pendingFavorite)
    },
    onContextMenuHandled: () => {
      markFavoriteContextMenuHandled()
    }
  })
  mapAdapter.value.initialize(mapInstance.value)

  // Initialize rectangle drawing
  initializeDrawing(mapInstance.value)

  // Initial update with auto-fit enabled
  shouldAutoFitMap.value = true
  renderMapMarkers()
}

const handleMapContextMenu = (e) => {
  // If drawing is in progress, do nothing
  if (isDrawing()) {
    return
  }

  // Don't show map context menu if favorite context menu is active
  if (favoriteContextMenuActive.value) {
    favoriteContextMenuActive.value = false
    return
  }

  // Store the latlng for context menu actions
  const latlng = extractLatLng(e)
  if (!latlng) {
    return
  }
  contextMenuLatLng.value = latlng

  // Show PrimeVue context menu
  const originalEvent = e.originalEvent || null
  if (!mapContextMenuRef.value || !originalEvent) {
    return
  }

  setTimeout(() => {
    if (favoriteContextMenuActive.value || isDrawing()) {
      return
    }
    mapContextMenuRef.value.show(originalEvent)
  }, 0)
}

const handleFavoriteContextMenu = (originalEvent, favorite) => {
  markFavoriteContextMenuHandled()
  // Store the selected favorite
  selectedFavorite.value = favorite

  // Show favorite context menu
  showContextMenu(favoriteContextMenuRef, originalEvent || null)
}

const handlePendingFavoriteContextMenu = (originalEvent, pendingFavorite) => {
  markFavoriteContextMenuHandled()
  // Store the selected pending favorite (tempId)
  selectedPendingFavorite.value = pendingFavorite.tempId

  // Show pending favorite context menu
  showContextMenu(pendingFavoriteContextMenuRef, originalEvent || null)
}

// Watch for filter changes to update map
watch(
  () => [mapFavorites.value, pendingPoints.value, pendingAreas.value],
  () => {
    renderMapMarkers()
  },
  {deep: true}
)

// Route guard for navigation warning
onBeforeRouteLeave((to, from, next) => {
  if (hasPendingFavorites.value) {
    confirm.require({
      message: t('sharing.favorites.managementPage.toasts.unsavedPendingMessage', { count: pendingCount.value }),
      header: t('sharing.favorites.managementPage.toasts.unsavedPendingHeader'),
      icon: 'pi pi-exclamation-triangle',
      accept: () => {
        favoritesStore.clearPending()
        next()
      },
      reject: () => {
        next(false)
      }
    })
  } else {
    next()
  }
})

// Browser beforeunload handler for page refresh/close
const handleBeforeUnload = (e) => {
  if (hasPendingFavorites.value) {
    e.preventDefault()
    // Chrome requires returnValue to be set
    e.returnValue = ''
    return ''
  }
}

// Lifecycle
onMounted(async () => {
  handleResize()
  window.addEventListener('resize', handleResize)
  window.addEventListener('beforeunload', handleBeforeUnload)

  await Promise.all([
    loadFavorites(),
    loadEnabledProviders()
  ])

  isMapBootstrapReady.value = true
})

onUnmounted(() => {
  window.removeEventListener('resize', handleResize)
  window.removeEventListener('beforeunload', handleBeforeUnload)
  if (searchTimeout) clearTimeout(searchTimeout)

  mapAdapter.value?.clearTempPoint?.()

  // Clean up drawing
  if (isDrawing()) {
    try {
      stopDrawing()
    } catch (error) {
      console.warn('Error stopping drawing:', error)
    }
  }
  try {
    cleanupTempLayer()
  } catch (error) {
    console.warn('Error cleaning up temp layer:', error)
  }

  mapAdapter.value?.cleanup?.()
  mapAdapter.value = null
})
</script>

<style scoped>
/* Map Section */
.map-section {
  margin-bottom: var(--gp-spacing-lg);
}

.map-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: var(--gp-spacing-lg);
  margin-bottom: var(--gp-spacing-md);
  padding: var(--gp-spacing-md);
  border-bottom: 1px solid var(--gp-border);
}

.map-heading {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  min-width: 0;
}

.map-title {
  margin: 0;
  font-size: 1.1rem;
  font-weight: 600;
  color: var(--gp-text-primary);
}

.map-subtitle {
  font-size: 0.875rem;
  color: var(--gp-text-secondary);
}

.place-search-control {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  width: min(420px, 45%);
  min-width: 260px;
}

.place-search-input {
  width: 100%;
}

.map-container {
  width: 100%;
  height: 500px;
  position: relative;
}

.map-loading-state {
  width: 100%;
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 0.5rem;
  color: var(--gp-text-secondary);
  font-weight: 500;
  background: var(--gp-surface-muted);
  border-radius: var(--gp-radius-medium);
}

.map-element {
  width: 100%;
  height: 100%;
  border-radius: var(--gp-radius-medium);
  overflow: hidden;
}

/* Filter Section */
.filter-section {
  margin-bottom: var(--gp-spacing-lg);
}

.filter-controls {
  display: flex;
  align-items: center;
  gap: var(--gp-spacing-lg);
  flex-wrap: wrap;
}

.filter-group {
  display: flex;
  align-items: center;
  gap: var(--gp-spacing-sm);
  flex: 1;
  min-width: 200px;
}

.filter-label {
  font-weight: 500;
  color: var(--gp-text-secondary);
  white-space: nowrap;
}

.type-select {
  flex: 1;
  max-width: 250px;
}

.search-input {
  flex: 1;
  max-width: 400px;
}

/* Table Section */
.table-section {
  overflow: hidden;
}

.table-header {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
}

.table-title {
  font-weight: 600;
  font-size: 1.1rem;
  color: var(--gp-text-primary);
}

/* Table Layout */
.favorites-table :deep(.p-datatable-table) {
  table-layout: fixed;
  width: 100%;
}

/* Table Columns */
.favorites-table :deep(.name-col) {
  width: 20%;
}

.favorites-table :deep(.type-col) {
  width: 10%;
}

.favorites-table :deep(.location-col) {
  width: 20%;
}

.favorites-table :deep(.city-col) {
  width: 15%;
}

.favorites-table :deep(.country-col) {
  width: 15%;
}

.favorites-table :deep(.actions-col) {
  width: 20%;
}

/* Cell Content */
.name-cell {
  display: flex;
  align-items: center;
  gap: var(--gp-spacing-sm);
  font-weight: 500;
  color: var(--gp-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.type-icon {
  font-size: 1rem;
  color: var(--gp-primary);
  flex-shrink: 0;
}

.name-period {
  font-size: 0.8rem;
  color: var(--gp-text-secondary);
  margin-top: 0.15rem;
}

.table-counts {
  margin-left: 0.75rem;
  font-size: 0.85rem;
  color: var(--gp-text-secondary);
}

.version-rows {
  list-style: none;
  margin: 0;
  padding: 0.25rem 0 0.25rem 2.5rem;
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
}

.version-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  flex-wrap: wrap;
}

.version-row-name {
  font-weight: 500;
}

.version-row-period {
  color: var(--gp-text-secondary);
  font-size: 0.85rem;
}

.version-row-actions {
  margin-left: auto;
  display: flex;
}

.validity-tag {
  font-size: 0.7rem;
  font-weight: 500;
  flex-shrink: 0;
}

.location-cell {
  font-family: var(--gp-font-mono);
  font-size: 0.8rem;
  color: var(--gp-text-primary);
}

.null-value {
  color: var(--gp-text-muted);
  font-style: italic;
}

.type-tag {
  font-size: 0.75rem;
}

/* Actions Column */
.actions-buttons {
  display: flex;
  gap: var(--gp-spacing-xs);
  justify-content: center;
  align-items: center;
}

/* `.p-button.` outranks the global phone padding on `.p-button.p-button-sm` (primevue-overrides.css). The hover tint
   is PrimeVue's text-button hover for each button's severity. */
.p-button.action-button {
  min-width: 32px;
  width: 32px;
  height: 32px;
  padding: 0;
  border-radius: var(--gp-radius-small);
  transition: all 0.2s ease;
}

/* Header Actions */
.header-actions {
  display: flex;
  gap: var(--gp-spacing-md);
  align-items: center;
}

.header-info {
  font-size: 0.875rem;
  color: var(--gp-text-secondary);
  font-style: italic;
}

/* Dialog Content */
.dialog-content {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--gp-spacing-md);
  padding: var(--gp-spacing-md) 0;
}

.warning-icon {
  font-size: 3rem;
  color: var(--p-yellow-500);
}

.dialog-message {
  text-align: center;
  color: var(--gp-text-secondary);
  line-height: 1.5;
  margin: 0;
}

/* Responsive Design */
@media (max-width: 768px) {
  .map-header {
    flex-direction: column;
    align-items: stretch;
  }

  .place-search-control {
    width: 100%;
    min-width: unset;
  }

  .filter-controls {
    flex-direction: column;
    align-items: stretch;
  }

  .filter-group {
    flex-direction: column;
    align-items: stretch;
    min-width: unset;
  }

  .type-select,
  .search-input {
    max-width: 100%;
    width: 100%;
  }

  .favorites-table :deep(.name-col) {
    width: 35%;
  }

  .favorites-table :deep(.type-col) {
    width: 20%;
  }

  .favorites-table :deep(.location-col) {
    width: 25%;
  }

  .favorites-table :deep(.actions-col) {
    width: 20%;
  }

  .map-container {
    height: 350px;
  }
}

</style>

<style>
/* Global marker styles */
.temp-favorite-marker,
.favorite-point-marker,
.pending-point-marker,
.favorite-area-marker,
.pending-area-marker {
  background: transparent;
  border: none;
  box-shadow: none;
}

/* Favorite marker icon - teardrop shape */
/* A favorite that applied in the past, or applies later: muted, or outlined; its popup says so in words */
.favorite-status-past .favorite-marker-icon,
.favorite-status-past .favorite-area-icon {
  opacity: 0.45;
  filter: grayscale(1);
}

.favorite-status-scheduled .favorite-marker-icon,
.favorite-status-scheduled .favorite-area-icon {
  opacity: 0.8;
  outline: 2px dashed var(--gp-primary, #3b82f6);
  outline-offset: 2px;
}

.favorite-marker-icon {
  width: 40px;
  height: 40px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #ef4444;
  color: white;
  border-radius: 50% 50% 50% 0;
  transform: rotate(-45deg);
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.3);
}

.favorite-marker-icon i {
  transform: rotate(45deg);
  font-size: 1.5rem;
}

/* Temp marker icon - teardrop shape with different color */
.temp-marker-icon {
  width: 40px;
  height: 40px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #f59e0b;
  color: white;
  border-radius: 50% 50% 50% 0;
  transform: rotate(-45deg);
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.3);
}

.temp-marker-icon i {
  transform: rotate(45deg);
  font-size: 1.5rem;
}

/* Pending marker icon - teardrop shape with orange color and dashed border */
.pending-marker-icon {
  width: 40px;
  height: 40px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #f59e0b;
  color: white;
  border-radius: 50% 50% 50% 0;
  transform: rotate(-45deg);
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.3);
  border: 2px dashed white;
  position: relative;
}

.pending-marker-icon::before {
  content: '';
  position: absolute;
  inset: -3px;
  border-radius: 50% 50% 50% 0;
  border: 2px dashed rgba(255, 255, 255, 0.5);
  animation: pending-pulse 2s ease-in-out infinite;
}

@keyframes pending-pulse {
  0%, 100% {
    opacity: 1;
    transform: scale(1);
  }
  50% {
    opacity: 0.5;
    transform: scale(1.1);
  }
}

.pending-marker-icon i {
  transform: rotate(45deg);
  font-size: 1.5rem;
}

/* Favorite area marker icon - square shape with grid icon */
.favorite-area-icon {
  width: 40px;
  height: 40px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #ef4444;
  color: white;
  border-radius: 8px;
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.3);
  border: 2px solid white;
}

.favorite-area-icon i {
  font-size: 1.5rem;
}

/* Pending area marker icon - square shape with grid icon and dashed border */
.pending-area-icon {
  width: 40px;
  height: 40px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #f59e0b;
  color: white;
  border-radius: 8px;
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.3);
  border: 2px dashed white;
  position: relative;
}

.pending-area-icon::before {
  content: '';
  position: absolute;
  inset: -3px;
  border-radius: 8px;
  border: 2px dashed rgba(255, 255, 255, 0.5);
  animation: pending-pulse 2s ease-in-out infinite;
}

.pending-area-icon i {
  font-size: 1.5rem;
}
</style>
