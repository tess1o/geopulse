<template>
  <AppLayout variant="default">
    <ConfirmDialog />
    <PageContainer
        :title="t('analytics.coverageExplorer.title')"
        :subtitle="t('analytics.coverageExplorer.subtitle')"
        maxWidth="none"
        padding="large"
    >
      <div class="coverage-toolbar" :aria-label="t('analytics.coverageExplorer.controlsAriaLabel')">
        <div class="grid-control">
          <label for="coverage-detail" class="control-label">{{ t('analytics.coverageExplorer.detailLabel') }}</label>
          <Dropdown
              input-id="coverage-detail"
              v-model="selectedDetail"
              :options="detailOptions"
              optionLabel="label"
              optionValue="value"
              class="grid-dropdown"
              :aria-label="t('analytics.coverageExplorer.detailAriaLabel')"
          />
        </div>
        <div class="coverage-actions">
          <div class="coverage-toggle">
            <label for="coverage-toggle" class="control-label">{{ t('analytics.coverageExplorer.coverageLabel') }}</label>
            <div class="toggle-row">
              <InputSwitch
                inputId="coverage-toggle"
                v-model="userCoverageEnabled"
                :disabled="!canToggleCoverage"
                v-tooltip.bottom="coverageToggleTooltip"
                @change="onCoverageSwitchChange"
                :aria-label="t('analytics.coverageExplorer.toggleAriaLabel')"
              />
              <span class="toggle-text">{{ coverageToggleLabel }}</span>
            </div>
          </div>
          <Button
            v-if="userEnabled"
            :label="t('analytics.coverageExplorer.recalculate')"
            icon="pi pi-refresh"
            severity="secondary"
            outlined
            class="coverage-recalculate"
            :disabled="!canRecalculateCoverage"
            :loading="settingsUpdating && !statusLoading"
            v-tooltip.bottom="demoReadOnly ? t('analytics.coverageExplorer.recalculateTooltipDemoDisabled') : t('analytics.coverageExplorer.recalculateTooltip')"
            @click="confirmCoverageRecalculation"
          />
        </div>
        <div class="seen-area-summary" aria-live="polite">
          <i class="pi pi-map" aria-hidden="true"></i>
          <div>
            <span class="control-label">{{ t('analytics.coverageExplorer.seenArea') }}</span>
            <strong>{{ summaryLoading ? t('analytics.coverageExplorer.loadingEllipsis') : formattedArea }}</strong>
          </div>
        </div>
      </div>

      <Message v-if="demoReadOnly" severity="error" :closable="false" class="demo-read-only-message">
        {{ t('analytics.coverageExplorer.demoReadOnlyMessage') }}
      </Message>

      <Message v-if="coverageActionError" severity="error" :closable="false" class="coverage-action-error">
        {{ coverageActionError }}
      </Message>

      <Message v-if="showFailure || showPaused" :severity="showFailure ? 'error' : 'info'" :closable="false"
               class="coverage-resume-message">
        <div class="coverage-resume">
          <div>
            <strong>{{ showFailure ? failureTitle : pausedTitle }}</strong>
            <p>{{ showFailure ? failureHint : t('analytics.coverageExplorer.pausedHint') }}</p>
          </div>
          <Button
            :label="showFailure ? t('analytics.coverageExplorer.retryNow') : t('analytics.coverageExplorer.continueNow')"
            icon="pi pi-refresh"
            size="small"
            :severity="showFailure ? 'danger' : 'secondary'"
            outlined
            class="coverage-resume-button"
            :disabled="!canResumeCoverage"
            :loading="settingsUpdating && !statusLoading"
            v-tooltip.bottom="demoReadOnly ? t('analytics.coverageExplorer.toggleTooltipDemoDisabled') : ''"
            @click="resumeCoverage"
          />
        </div>
      </Message>

      <div class="coverage-page">
        <div class="coverage-map-card">
        <div class="map-header">
          <div class="map-title">{{ t('analytics.coverageExplorer.coverageMap') }}</div>
          <div class="map-meta">
            <span v-if="statusLoading">{{ t('analytics.coverageExplorer.checkingStatus') }}</span>
            <span v-else-if="statusErrorMessage">{{ statusErrorMessage }}</span>
            <span v-else-if="statusStale">{{ t('analytics.coverageExplorer.statusStale') }}</span>
            <span v-else-if="stopping">{{ t('analytics.coverageExplorer.stopping') }}</span>
            <span v-else-if="!userEnabled">{{ t('analytics.coverageExplorer.coverageNotEnabled') }}</span>
            <span v-else-if="processing">{{ processingMetaText }}</span>
            <span v-else-if="showFailure">{{ t('analytics.coverageExplorer.failedMeta') }}</span>
            <span v-else-if="pausedMetaText">{{ pausedMetaText }}</span>
            <span v-else-if="cellsErrorMessage">{{ cellsErrorMessage }}</span>
            <span v-else-if="showCoverageUpdatingMeta">{{ t('analytics.coverageExplorer.updatingMeta') }}</span>
            <span v-else-if="showNoCoverageDataYet">{{ t('analytics.coverageExplorer.noCoverageDataYet') }}</span>
            <span v-else-if="showNoCoverageInView">{{ t('analytics.coverageExplorer.noCoverageInView') }}</span>
            <span v-else>{{ cellSizeText }}</span>
          </div>
        </div>
        <div class="map-container">
          <MapContainer
              ref="mapContainerRef"
              map-id="coverage-map"
              :center="mapCenter"
              :zoom="mapZoom"
              :show-controls="false"
              @map-ready="handleMapReady"
          >
            <template #overlays="{ map, isReady }">
              <CoverageLayer
                  v-if="map && isReady"
                  :map="map"
                  :load-tile="coverageStore.fetchCoverageTile"
                  :detail="selectedDetail"
                  :refresh-key="mapRefreshKey"
                  :visible="coverageAllowed"
                  @state="onTilesState"
              />
            </template>
          </MapContainer>

          <div v-if="statusLoading" class="map-overlay">
            <div class="map-overlay-content">
              <ProgressSpinner style="width: 40px; height: 40px" strokeWidth="4"/>
              <span>{{ t('analytics.coverageExplorer.checkingCoverageStatus') }}</span>
            </div>
          </div>

          <div v-else-if="!statusReady && statusError" class="map-overlay map-empty coverage-status-error">
            <div class="map-overlay-content">
              <i class="pi pi-exclamation-triangle empty-icon"></i>
              <div>
                <strong>{{ t('analytics.coverageExplorer.statusLoadFailed') }}</strong>
                <p>{{ t('analytics.coverageExplorer.statusLoadFailedHint') }}</p>
              </div>
              <Button
                :label="t('analytics.coverageExplorer.retryNow')"
                icon="pi pi-refresh"
                class="coverage-status-retry"
                @click="loadStatus()"
              />
            </div>
          </div>

          <div v-else-if="stopping" class="map-overlay coverage-stopping">
            <div class="map-overlay-content">
              <ProgressSpinner style="width: 40px; height: 40px" strokeWidth="4"/>
              <div>
                <strong>{{ t('analytics.coverageExplorer.stoppingCoverage') }}</strong>
                <p>{{ t('analytics.coverageExplorer.stoppingCoverageHint') }}</p>
              </div>
            </div>
          </div>

          <div v-else-if="!userEnabled" class="map-overlay map-empty">
            <div class="map-overlay-content">
              <i class="pi pi-power-off empty-icon"></i>
              <div>
                <strong>{{ t('analytics.coverageExplorer.coverageIsOff') }}</strong>
                <p>{{ coverageOffHint }}</p>
                <p v-if="!hasCoverageHistory && !coverageProgress" class="coverage-cost-hint">
                  {{ t('analytics.coverageExplorer.enableCoverageCostHint') }}
                </p>
              </div>
              <Button
                :label="t('analytics.coverageExplorer.enableCoverage')"
                icon="pi pi-power-off"
                class="overlay-enable-button"
                :disabled="!canToggleCoverage || settingsUpdating"
                v-tooltip.bottom="demoReadOnly ? t('analytics.coverageExplorer.enableTooltipDemoDisabled') : t('analytics.coverageExplorer.enableTooltip')"
                @click="enableCoverageFromOverlay"
              />
            </div>
          </div>

          <div v-else-if="processing" class="map-overlay coverage-calculating">
            <div class="map-overlay-content">
              <ProgressSpinner style="width: 40px; height: 40px" strokeWidth="4"/>
              <div>
                <strong>{{ calculatingTitle }}</strong>
                <p v-if="calculatingPhaseHint">{{ calculatingPhaseHint }}</p>
              </div>
              <span v-if="monthsRemainingText" class="coverage-progress-counts">{{ monthsRemainingText }}</span>
              <span v-if="runningForText" class="coverage-progress-detail">
                {{ t(waiting ? 'analytics.coverageExplorer.waitingFor' : 'analytics.coverageExplorer.runningFor',
                     { duration: runningForText }) }}
              </span>
              <p v-if="!waiting">{{ rebuilding ? t('analytics.coverageExplorer.rebuildingHint') : t('analytics.coverageExplorer.calculatingCoverageHint') }}</p>
              <Button
                :label="t('analytics.coverageExplorer.stopCalculation')"
                icon="pi pi-stop-circle"
                severity="secondary"
                outlined
                class="coverage-stop-button"
                :disabled="!canToggleCoverage"
                v-tooltip.bottom="demoReadOnly ? t('analytics.coverageExplorer.toggleTooltipDemoDisabled') : t('analytics.coverageExplorer.stopCalculationTooltip')"
                @click="confirmStopCalculation"
              />
            </div>
          </div>

          <div v-else-if="showCoverageLoadingOverlay" class="map-overlay">
            <div class="map-overlay-content">
              <ProgressSpinner style="width: 40px; height: 40px" strokeWidth="4"/>
              <span>{{ t('analytics.coverageExplorer.loadingCoverage') }}</span>
            </div>
          </div>

          <div v-else-if="showNoCoverageDataYet" class="map-overlay map-empty">
            <div class="map-overlay-content">
              <i class="pi pi-map empty-icon"></i>
              <div>
                <strong>{{ t('analytics.coverageExplorer.noCoverageDataYet') }}</strong>
                <p>{{ t('analytics.coverageExplorer.noCoverageDataYetHint') }}</p>
              </div>
            </div>
          </div>

          <div v-else-if="showNoCoverageInView" class="map-overlay map-empty">
            <div class="map-overlay-content">
              <i class="pi pi-map empty-icon"></i>
              <div>
                <strong>{{ t('analytics.coverageExplorer.noCoverageInView') }}</strong>
                <p>{{ t('analytics.coverageExplorer.noCoverageInViewHint') }}</p>
              </div>
            </div>
          </div>
        </div>
        <div class="map-legend">
          <span class="legend-chip"></span>
          <span>{{ t('analytics.coverageExplorer.legendText') }}</span>
        </div>
      </div>
      </div>
    </PageContainer>
  </AppLayout>
</template>

<script setup>
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {useI18n} from 'vue-i18n'
import {storeToRefs} from 'pinia'
import Button from 'primevue/button'
import ConfirmDialog from 'primevue/confirmdialog'
import Dropdown from 'primevue/dropdown'
import InputSwitch from 'primevue/inputswitch'
import Message from 'primevue/message'
import ProgressSpinner from 'primevue/progressspinner'
import {useConfirm} from 'primevue/useconfirm'
import {useToast} from 'primevue/usetoast'
import {MapContainer, CoverageLayer} from '@/components/maps'
import {useAuthStore} from '@/stores/auth'
import {useCoverageStore} from '@/stores/coverage'
import {useLocationStore} from '@/stores/location'
import {showDemoModeToast} from '@/utils/demoMode'
import {formatApiErrorDetail} from '@/utils/apiErrorDetail'
import {isVectorMapInstance} from '@/maps/contracts/mapContracts'
import {coverageGridForZoom} from '@/maps/shared/coverageTiles'
import {intlLocale} from '@/locales'

import AppLayout from '@/components/ui/layout/AppLayout.vue'
import PageContainer from '@/components/ui/layout/PageContainer.vue'

const {t} = useI18n()
const coverageStore = useCoverageStore()
const authStore = useAuthStore()
const locationStore = useLocationStore()
const confirm = useConfirm()
const toast = useToast()

const mapContainerRef = ref(null)
const mapInstance = ref(null)
const mapCenter = ref([51.505, -0.09])
const mapZoom = ref(10)

const detailOptions = computed(() => [
  {label: t('analytics.coverageExplorer.detailLess'), value: 'less'},
  {label: t('analytics.coverageExplorer.detailAuto'), value: 'auto'},
  {label: t('analytics.coverageExplorer.detailMore'), value: 'more'}
])
const selectedDetail = ref('auto')
// The map layer reloads its tiles when this changes.
const mapRefreshKey = ref(0)
// What the coverage tiles in view say, from the map layer.
const tilesState = ref({loading: false, error: false, empty: false})
const tilesLoadedOnce = ref(false)

const {
  status,
  statusLoading,
  statusError,
  statusStale,
  settingsUpdating
} = storeToRefs(coverageStore)
const coverageStatus = computed(() => status.value)
const userEnabled = computed(() => coverageStatus.value?.userEnabled ?? false)
const processing = computed(() => coverageStatus.value?.processing ?? false)
// Coverage was turned off while calculating; the run stops once the month or batch in progress is saved.
const stopping = computed(() => !userEnabled.value && processing.value)
// The lifetime map is being rebuilt as a whole; the previous map stays and the area total is unavailable.
const rebuilding = computed(() => coverageStatus.value?.rebuilding ?? false)
// What is left to do, kept while processing is stopped so the next run continues from the same months.
const coverageProgress = computed(() => coverageStatus.value?.progress ?? null)
const monthsRemaining = computed(() => coverageProgress.value?.monthsRemaining ?? 0)
const monthsRemainingText = computed(() => monthsRemaining.value > 0
  ? t('analytics.coverageExplorer.monthsRemaining', {count: monthsRemaining.value.toLocaleString(intlLocale())},
    monthsRemaining.value)
  : '')
// Months are UTC calendar months, sent as their first day.
const formatMonth = (month) => month
  ? new Intl.DateTimeFormat(intlLocale(), {month: 'long', year: 'numeric', timeZone: 'UTC'})
    .format(new Date(`${month}T00:00:00Z`))
  : ''
const progressMonthText = computed(() => formatMonth(coverageProgress.value?.month))
// The run holds the flag but waits until runs for other accounts free a slot.
const waiting = computed(() => processing.value && coverageProgress.value?.phase === 'WAITING')
const phaseLabel = computed(() => {
  const phase = coverageProgress.value?.phase
  if (phase === 'WAITING') return t('analytics.coverageExplorer.waitingToStart')
  if (phase === 'PLANNING') return t('analytics.coverageExplorer.planningCoverage')
  if (phase === 'REBUILDING') {
    return progressMonthText.value
      ? t('analytics.coverageExplorer.buildingMonth', {month: progressMonthText.value})
      : t('analytics.coverageExplorer.buildingMonths')
  }
  if (phase === 'UPDATING_MAP') return t('analytics.coverageExplorer.updatingMap')
  if (phase === 'APPENDING') return t('analytics.coverageExplorer.addingPoints')
  return t('analytics.coverageExplorer.calculatingCoverage')
})
const processingMetaText = computed(() =>
  [phaseLabel.value, monthsRemainingText.value].filter(Boolean).join(' · ')
)
// The last run ended with an error. What it saved is kept and what is left stays to do; the scheduler tries again
// later, or the user does now.
const lastFailure = computed(() => coverageStatus.value?.lastFailure ?? null)
const showFailure = computed(() => userEnabled.value && !processing.value && lastFailure.value !== null)
const failureTitle = computed(() => {
  const failure = lastFailure.value
  if (failure?.phase === 'REBUILDING' && failure.month) {
    return t('analytics.coverageExplorer.failedBuildingMonth', {month: formatMonth(failure.month)})
  }
  if (failure?.phase === 'APPENDING') return t('analytics.coverageExplorer.failedAddingPoints')
  if (failure?.phase === 'UPDATING_MAP') return t('analytics.coverageExplorer.failedUpdatingMap')
  return t('analytics.coverageExplorer.failedGeneric')
})
const failureHint = computed(() => {
  const failedAt = lastFailure.value?.failedAt
  const time = failedAt
    ? new Intl.DateTimeFormat(intlLocale(), {dateStyle: 'medium', timeStyle: 'short'}).format(new Date(failedAt))
    : ''
  const left = monthsRemaining.value > 0
    ? t('analytics.coverageExplorer.failedMonthsLeft', {count: monthsRemaining.value.toLocaleString(intlLocale())},
      monthsRemaining.value)
    : ''
  return [t('analytics.coverageExplorer.failedHint', {time}), left].filter(Boolean).join(' ')
})
// Work left while nothing runs, e.g. after a restart; the scheduler continues it.
const showPaused = computed(() =>
  userEnabled.value && !processing.value && coverageProgress.value !== null && !showFailure.value
)
const pausedTitle = computed(() => monthsRemaining.value > 0
  ? t('analytics.coverageExplorer.pausedMonths', {count: monthsRemaining.value.toLocaleString(intlLocale())},
    monthsRemaining.value)
  : t('analytics.coverageExplorer.pausedPending'))
const pausedMetaText = computed(() => showPaused.value ? pausedTitle.value : '')
// Recomputed on every status poll, which replaces the status object.
const runningForText = computed(() => {
  const startedAt = coverageStatus.value?.processingStartedAt
  if (!startedAt) return ''
  const minutes = Math.max(0, Math.floor((Date.now() - new Date(startedAt).getTime()) / 60000))
  const hours = Math.floor(minutes / 60)
  return hours > 0
    ? t('analytics.coverageExplorer.durationHoursMinutes', {hours, minutes: minutes % 60})
    : t('analytics.coverageExplorer.durationMinutes', {minutes})
})
const calculatingTitle = computed(() => phaseLabel.value)
const calculatingPhaseHint = computed(() => {
  const phase = coverageProgress.value?.phase
  if (phase === 'WAITING') return t('analytics.coverageExplorer.waitingToStartHint')
  if (phase === 'PLANNING') return t('analytics.coverageExplorer.planningCoverageHint')
  if (phase === 'UPDATING_MAP') return t('analytics.coverageExplorer.updatingMapHint')
  return ''
})
const coverageOffHint = computed(() => {
  if (monthsRemaining.value > 0) {
    return t('analytics.coverageExplorer.stoppedMonthsHint',
      {count: monthsRemaining.value.toLocaleString(intlLocale())}, monthsRemaining.value)
  }
  return hasCoverageHistory.value
    ? t('analytics.coverageExplorer.enableCoverageResumeHint')
    : t('analytics.coverageExplorer.enableCoverageHint')
})
const hasCoverageHistory = computed(() => coverageStatus.value?.hasCells ?? false)
const statusReady = computed(() => status.value !== null)
const coverageAllowed = computed(() => userEnabled.value)
const statusErrorMessage = computed(() => statusError.value ? t('analytics.coverageExplorer.statusUnavailable') : '')
const cellsErrorMessage = computed(() => tilesState.value.error ? t('analytics.coverageExplorer.refreshFailed') : '')
const demoReadOnly = computed(() => authStore.demoReadOnly)

const userCoverageEnabled = ref(false)
const coverageActionError = ref('')

const summary = ref(null)
const summaryLoading = ref(false)
const summaryGrid = 20

const coverageToggleLabel = computed(() => {
  if (statusLoading.value) return t('analytics.coverageExplorer.toggleLoading')
  if (settingsUpdating.value) return t('analytics.coverageExplorer.toggleUpdating')
  if (demoReadOnly.value) return userEnabled.value ? t('analytics.coverageExplorer.toggleEnabledReadOnly') : t('analytics.coverageExplorer.toggleDisabledReadOnly')
  if (stopping.value) return t('analytics.coverageExplorer.stopping')
  if (processing.value) return t('analytics.coverageExplorer.toggleCalculating')
  return userEnabled.value ? t('analytics.coverageExplorer.toggleEnabled') : t('analytics.coverageExplorer.toggleDisabled')
})
const coverageToggleTooltip = computed(() => {
  if (demoReadOnly.value) return t('analytics.coverageExplorer.toggleTooltipDemoDisabled')
  if (stopping.value) return t('analytics.coverageExplorer.toggleTooltipStopping')
  if (processing.value) return t('analytics.coverageExplorer.stopCalculationTooltip')
  return t('analytics.coverageExplorer.toggleTooltip')
})
const canToggleCoverage = computed(() =>
  statusReady.value && !settingsUpdating.value && !stopping.value && !demoReadOnly.value
)
// Turning coverage on again starts a run for whatever is left.
const canResumeCoverage = computed(() =>
  statusReady.value && userEnabled.value && !processing.value && !settingsUpdating.value && !demoReadOnly.value
)
const canRecalculateCoverage = computed(() =>
  statusReady.value
  && userEnabled.value
  && !settingsUpdating.value
  && !processing.value
  && !statusLoading.value
  && !demoReadOnly.value
)

const showDemoCoverageReadOnlyToast = () => {
  showDemoModeToast(toast, t('analytics.coverageExplorer.demoReadOnlyToast'))
}

const adjustedZoom = computed(() => mapZoom.value + (isVectorMapInstance(mapInstance.value) ? 1 : 0))

// Tiles are 256 px, so their zoom is the raster map's.
const shownGrid = computed(() => coverageGridForZoom(Math.round(adjustedZoom.value), selectedDetail.value))
const cellSizeText = computed(() => shownGrid.value >= 1000
  ? t('analytics.coverageExplorer.cellSizeKilometers', {size: (shownGrid.value / 1000).toLocaleString(intlLocale())})
  : t('analytics.coverageExplorer.cellSizeMeters', {size: shownGrid.value.toLocaleString(intlLocale())}))

const onTilesState = (state) => {
  tilesState.value = state
  if (!state.loading) {
    tilesLoadedOnce.value = true
  }
}

let mapMoveHandler = null
let coverageOverlayTimer = null
let coverageMetaTimer = null
const showCoverageLoadingOverlay = ref(false)
const showCoverageUpdatingMeta = ref(false)

const showNoCoverageDataYet = computed(() =>
  coverageAllowed.value
  && !processing.value
  && !hasCoverageHistory.value
)

const showNoCoverageInView = computed(() =>
  coverageAllowed.value
  && !processing.value
  && !tilesState.value.loading
  && tilesState.value.empty
  && hasCoverageHistory.value
)

const formatNumber = (value, digits = 1) => {
  if (!Number.isFinite(value)) return '0'
  return value.toLocaleString(undefined, {maximumFractionDigits: digits})
}

const formattedArea = computed(() => {
  if (!coverageAllowed.value) return t('analytics.coverageExplorer.areaUnavailable')
  if (rebuilding.value) return t('analytics.coverageExplorer.areaRebuilding')
  if (!summary.value) return t('analytics.coverageExplorer.areaZero')
  return t('analytics.coverageExplorer.areaValue', { value: formatNumber(summary.value.areaSquareKm) })
})

let statusPollTimer = null

const loadStatus = async (options = {}) => {
  const data = await coverageStore.fetchCoverageStatus(options)
  // Without a status, keep asking, so a backend that was briefly unreachable does not leave the page unusable.
  if (!data || data.userEnabled || data.processing) {
    startStatusPolling()
  }
  return data
}

// Fast while a run is in progress, so its progress moves; sooner than idle while work is left, so a run that starts
// after a pause, a retry or a restart shows up; slow otherwise, to notice new GPS points.
const statusPollInterval = () => {
  if (processing.value) return 5000
  if (!statusReady.value) return 10000
  if (coverageProgress.value) return 15000
  return 60000
}

const startStatusPolling = () => {
  stopStatusPolling()
  statusPollTimer = setInterval(async () => {
    await coverageStore.fetchCoverageStatus({silent: true})
  }, statusPollInterval())
}

const stopStatusPolling = () => {
  if (!statusPollTimer) return
  clearInterval(statusPollTimer)
  statusPollTimer = null
}

const handleCoverageToggle = async () => {
  if (demoReadOnly.value) {
    userCoverageEnabled.value = userEnabled.value
    showDemoCoverageReadOnlyToast()
    return
  }

  if (!statusReady.value || settingsUpdating.value) {
    userCoverageEnabled.value = userEnabled.value
    return
  }
  const desired = userCoverageEnabled.value
  coverageActionError.value = ''
  try {
    const updated = await coverageStore.updateCoverageSettings(desired)
    if (!updated) {
      userCoverageEnabled.value = userEnabled.value
      return
    }

    if (!desired) {
      if (updated.processing) {
        startStatusPolling()
      } else {
        stopStatusPolling()
      }
      coverageStore.invalidateSummary(summaryGrid)
      summary.value = null
      return
    }

    if (updated.processing) {
      startStatusPolling()
      return
    }

    await loadSummary()
  } catch (error) {
    userCoverageEnabled.value = userEnabled.value
    const detail = formatApiErrorDetail(error, t('analytics.coverageExplorer.updateSettingsFailed'))
    coverageActionError.value = detail
    toast.add({
      severity: 'error',
      summary: t('analytics.coverageExplorer.settingsErrorSummary'),
      detail,
      life: 5000
    })
    console.error('Failed to update coverage settings:', error)
  }
}

const resumeCoverage = async () => {
  if (demoReadOnly.value) {
    showDemoCoverageReadOnlyToast()
    return
  }
  if (!canResumeCoverage.value) return
  userCoverageEnabled.value = true
  await handleCoverageToggle()
}

const onCoverageSwitchChange = () => {
  if (!userCoverageEnabled.value && processing.value && !demoReadOnly.value) {
    // The switch moves only once the user confirms stopping the calculation.
    userCoverageEnabled.value = true
    confirmStopCalculation()
    return
  }
  handleCoverageToggle()
}

const showCoverageStoppedToast = () => {
  toast.add({
    severity: 'info',
    summary: t('analytics.coverageExplorer.stoppedSummary'),
    detail: t('analytics.coverageExplorer.stoppedDetail'),
    life: 8000
  })
}

const stopCalculation = async () => {
  if (!canToggleCoverage.value || !userEnabled.value) return
  userCoverageEnabled.value = false
  await handleCoverageToggle()
  if (!userEnabled.value && !processing.value) {
    showCoverageStoppedToast()
  }
}

const confirmStopCalculation = () => {
  if (demoReadOnly.value) {
    showDemoCoverageReadOnlyToast()
    return
  }

  if (!canToggleCoverage.value) return

  confirm.require({
    message: t('analytics.coverageExplorer.stopConfirmMessage'),
    header: t('analytics.coverageExplorer.stopConfirmHeader'),
    icon: 'pi pi-exclamation-triangle',
    rejectProps: {
      label: t('analytics.coverageExplorer.stopConfirmReject'),
      severity: 'secondary',
      outlined: true
    },
    acceptProps: {
      label: t('analytics.coverageExplorer.stopConfirmAccept'),
      severity: 'danger'
    },
    accept: stopCalculation
  })
}

const enableCoverageFromOverlay = async () => {
  if (demoReadOnly.value) {
    showDemoCoverageReadOnlyToast()
    return
  }

  if (!canToggleCoverage.value || userCoverageEnabled.value) {
    return
  }
  userCoverageEnabled.value = true
  await handleCoverageToggle()
}

const handleCoverageRecalculation = async () => {
  if (demoReadOnly.value) {
    showDemoCoverageReadOnlyToast()
    return
  }

  if (!canRecalculateCoverage.value) {
    return
  }
  coverageActionError.value = ''
  try {
    const updated = await coverageStore.recalculateCoverage()
    if (updated?.processing) {
      startStatusPolling()
      return
    }
    await loadSummary()
    mapRefreshKey.value += 1
  } catch (error) {
    const detail = formatApiErrorDetail(error, t('analytics.coverageExplorer.recalculateFailed'))
    coverageActionError.value = detail
    toast.add({
      severity: 'error',
      summary: t('analytics.coverageExplorer.recalculateErrorSummary'),
      detail,
      life: 5000
    })
    console.error('Failed to recalculate coverage:', error)
  }
}

const confirmCoverageRecalculation = () => {
  if (demoReadOnly.value) {
    showDemoCoverageReadOnlyToast()
    return
  }

  if (!canRecalculateCoverage.value) return

  confirm.require({
    message: t('analytics.coverageExplorer.recalculateConfirmMessage'),
    header: t('analytics.coverageExplorer.recalculateConfirmHeader'),
    icon: 'pi pi-exclamation-triangle',
    rejectProps: {
      label: t('analytics.coverageExplorer.cancel'),
      severity: 'secondary',
      outlined: true
    },
    acceptProps: {
      label: t('analytics.coverageExplorer.recalculateConfirmAccept'),
      severity: 'primary'
    },
    accept: handleCoverageRecalculation
  })
}

const loadSummary = async () => {
  // The summary is unavailable while the lifetime map is rebuilt; the area shows that instead.
  if (!coverageAllowed.value || rebuilding.value) {
    summary.value = null
    summaryLoading.value = false
    return
  }
  summaryLoading.value = true
  summary.value = await coverageStore.fetchCoverageSummary(summaryGrid)
  summaryLoading.value = false
}

const handleMapReady = async (map) => {
  mapInstance.value = map

  mapMoveHandler = () => {
    mapZoom.value = map.getZoom()
  }
  map.on('moveend', mapMoveHandler)
  map.on('zoomend', mapMoveHandler)

  try {
    const lastPosition = await locationStore.getLastKnownPosition()
    if (lastPosition?.lat && lastPosition?.lon) {
      mapContainerRef.value?.setView?.([lastPosition.lat, lastPosition.lon], 12, {animate: false})
    }
  } catch (error) {
    console.warn('Failed to load last known position:', error)
  }

  mapMoveHandler()
}

watch(status, (value) => {
  if (!value) return
  userCoverageEnabled.value = value.userEnabled
})

const refreshCoverage = () => {
  if (!coverageAllowed.value) return
  coverageStore.invalidateSummary(summaryGrid)
  loadSummary()
  // The map is not reloaded while processing; it is when processing ends.
  if (!processing.value) {
    mapRefreshKey.value += 1
  }
}

// The revision changes whenever the map or the area total does; a rebuild of past months may not move the cursor.
watch(() => status.value?.revision, (value, previous) => {
  if (previous === undefined || value === previous) return
  refreshCoverage()
})

// Fetches are suppressed while processing, and the area while rebuilding; catch up when either ends.
watch(() => [processing.value, rebuilding.value], ([isProcessing, isRebuilding], [wasProcessing, wasRebuilding]) => {
  if ((wasProcessing && !isProcessing) || (wasRebuilding && !isRebuilding)) {
    refreshCoverage()
  }
})

watch(coverageAllowed, (allowed) => {
  if (!allowed) {
    if (!processing.value) {
      stopStatusPolling()
    }
    coverageStore.invalidateSummary(summaryGrid)
    summary.value = null
    summaryLoading.value = false
    tilesState.value = {loading: false, error: false, empty: false}
    tilesLoadedOnce.value = false
    return
  }
  loadSummary()
  startStatusPolling()
})

watch([processing, () => coverageProgress.value !== null, statusReady], () => {
  if (coverageAllowed.value || processing.value) {
    startStatusPolling()
  } else {
    stopStatusPolling()
  }
})

watch(stopping, (isStopping, wasStopping) => {
  if (wasStopping && !isStopping && !userEnabled.value) {
    showCoverageStoppedToast()
  }
})

const clearLoadingTimers = () => {
  if (coverageOverlayTimer) {
    clearTimeout(coverageOverlayTimer)
    coverageOverlayTimer = null
  }
  if (coverageMetaTimer) {
    clearTimeout(coverageMetaTimer)
    coverageMetaTimer = null
  }
}

watch(() => tilesState.value.loading, (isLoading) => {
  clearLoadingTimers()
  if (!isLoading) {
    showCoverageLoadingOverlay.value = false
    showCoverageUpdatingMeta.value = false
    return
  }

  // Drawn tiles stay while others load; only a map with nothing drawn yet gets the overlay.
  if (tilesLoadedOnce.value) {
    coverageMetaTimer = setTimeout(() => {
      showCoverageUpdatingMeta.value = tilesState.value.loading
    }, 250)
    return
  }
  coverageOverlayTimer = setTimeout(() => {
    showCoverageLoadingOverlay.value = tilesState.value.loading && !tilesLoadedOnce.value
  }, 300)
})

onMounted(() => {
  loadStatus().then(() => {
    if (coverageAllowed.value && !summary.value && !summaryLoading.value) {
      loadSummary()
    }
  })
})

onBeforeUnmount(() => {
  clearLoadingTimers()
  showCoverageLoadingOverlay.value = false
  showCoverageUpdatingMeta.value = false
  stopStatusPolling()
  if (mapInstance.value && mapMoveHandler) {
    mapInstance.value.off('moveend', mapMoveHandler)
    mapInstance.value.off('zoomend', mapMoveHandler)
  }
})
</script>

<style scoped>
.coverage-page {
  display: flex;
  flex-direction: column;
  gap: 1.5rem;
}

.demo-read-only-message,
.coverage-action-error,
.coverage-resume-message {
  margin-bottom: var(--gp-spacing-md);
}

.coverage-resume {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--gp-spacing-md);
  width: 100%;
}

.coverage-resume p {
  margin: 0.25rem 0 0;
}

.coverage-resume-button {
  flex-shrink: 0;
}

.coverage-toolbar {
  display: flex;
  gap: 1rem;
  align-items: end;
  flex-wrap: wrap;
  margin-bottom: var(--gp-spacing-lg);
  padding: var(--gp-spacing-md);
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-large);
  background: var(--gp-surface-card);
  box-shadow: var(--gp-shadow-subtle);
}

.grid-control {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
}

.coverage-toggle {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
  min-width: 160px;
}

.coverage-actions {
  display: flex;
  align-items: flex-end;
  gap: var(--gp-spacing-md);
}

.seen-area-summary {
  display: flex;
  align-items: center;
  gap: var(--gp-spacing-sm);
  min-height: 2.5rem;
  padding-left: var(--gp-spacing-md);
  border-left: 1px solid var(--gp-border);
  color: var(--gp-primary);
}

.seen-area-summary > i {
  font-size: 1.1rem;
}

.seen-area-summary .control-label {
  display: block;
  margin-bottom: .15rem;
}

.seen-area-summary strong {
  display: block;
  color: var(--gp-text-primary);
  font-size: 1.05rem;
  line-height: 1.1;
}

.toggle-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  min-height: 2rem;
}

.toggle-text {
  font-size: 0.85rem;
  color: var(--gp-text-secondary);
}

.control-label {
  font-size: 0.75rem;
  text-transform: uppercase;
  letter-spacing: 0.08em;
  color: var(--gp-text-muted);
}

.grid-dropdown {
  min-width: 220px;
}

.coverage-map-card {
  background: var(--gp-surface-card);
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-large);
  box-shadow: var(--gp-shadow-card);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.map-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 1rem 1.5rem;
  border-bottom: 1px solid var(--gp-border);
  background: var(--gp-surface-muted);
}

.map-title {
  font-weight: 700;
  text-transform: uppercase;
  letter-spacing: 0.08em;
  font-size: 0.85rem;
  color: var(--gp-text-primary);
}

.map-meta {
  color: var(--gp-text-muted);
  font-size: 0.85rem;
}

.map-container {
  position: relative;
  height: 70vh;
  min-height: 420px;
}

.map-overlay {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
  align-items: center;
  justify-content: center;
  background: color-mix(in srgb, var(--gp-surface-card) 78%, transparent);
  color: var(--gp-text-primary);
  font-weight: 500;
  z-index: 500;
  pointer-events: none;
}

.map-overlay-content {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0.5rem;
  padding: 1rem 1.25rem;
  border-radius: 12px;
  background: color-mix(in srgb, var(--gp-surface-card) 92%, transparent);
  border: 1px solid var(--gp-border);
  box-shadow: 0 8px 20px rgba(15, 23, 42, 0.18);
  max-width: min(92%, 520px);
  pointer-events: auto;
}

.map-overlay.map-empty,
.map-overlay.coverage-calculating,
.map-overlay.coverage-stopping {
  text-align: center;
  padding: 2rem;
}

.map-overlay .empty-icon {
  font-size: 2rem;
  color: var(--gp-text-secondary);
}

.map-overlay p {
  margin: 0.35rem 0 0;
  color: var(--gp-text-secondary);
}

.map-overlay strong {
  color: var(--gp-text-primary);
}

.coverage-progress-counts {
  font-variant-numeric: tabular-nums;
}

.coverage-progress-detail,
.map-overlay p.coverage-cost-hint {
  font-size: 0.85rem;
  font-weight: 400;
  color: var(--gp-text-secondary);
}

.overlay-enable-button,
.coverage-stop-button {
  margin-top: 0.5rem;
  min-width: 190px;
}

.map-legend {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.75rem 1.5rem;
  font-size: 0.85rem;
  color: var(--gp-text-secondary);
  border-top: 1px solid var(--gp-border);
  background: var(--gp-surface-muted);
}

.legend-chip {
  width: 16px;
  height: 16px;
  border-radius: 4px;
  background: #3b82f6;
  opacity: 0.6;
  border: 1px solid rgba(59, 130, 246, 0.4);
}

@media (max-width: 900px) {
  .coverage-toolbar {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 0.75rem;
    align-items: end;
    width: 100%;
  }

  .grid-dropdown {
    min-width: 100%;
  }

  .grid-control,
  .coverage-actions,
  .coverage-toggle {
    width: 100%;
    min-width: 0;
  }

  .seen-area-summary {
    grid-column: 1 / -1;
    padding-left: 0;
    border-left: 0;
  }
}

@media (max-width: 600px) {
  .coverage-page {
    gap: 1rem;
  }

  .coverage-resume {
    flex-direction: column;
    align-items: flex-start;
  }

  .map-header {
    padding: 0.75rem 1rem;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.25rem;
  }

  .map-meta {
    font-size: 0.8rem;
  }

  .map-container {
    height: 52vh;
    min-height: 300px;
  }

  .map-legend {
    padding: 0.65rem 1rem;
    font-size: 0.8rem;
  }
}

@media (max-width: 420px) {
  .coverage-toolbar {
    grid-template-columns: 1fr;
    gap: var(--gp-spacing-sm);
  }

  .coverage-recalculate {
    grid-column: auto;
    width: 100%;
  }

  .coverage-actions {
    flex-direction: column;
    align-items: stretch;
  }

  .toggle-text {
    font-size: 0.8rem;
  }
}
</style>
