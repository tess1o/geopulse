<template>
  <Dialog
    v-model:visible="internalVisible"
    :header="t('tripDialogs.staySplit.header')"
    :modal="true"
    class="trip-stay-split-dialog"
    :closable="!saving" :close-on-escape="!saving"
  >
    <div v-if="trip" class="split-content">
      <div class="trip-meta">
        <Tag :value="t('trips.reconstruction.segmentsPanel.tripOption')" severity="success" />
        <span>{{ formatTripRange }}</span>
      </div>

      <Message v-if="pathError" severity="error" :closable="false">{{ pathError }}</Message>
      <Message v-else-if="pathLoading" severity="info" :closable="false">{{ t('tripDialogs.staySplit.loadingPath') }}</Message>

      <div class="split-workspace">
        <div class="split-details">
          <Message v-if="!selectedPoint && !selectionError" severity="info" :closable="false">
            {{ t('tripDialogs.staySplit.clickToSetStay') }}
          </Message>
          <Message v-if="selectionError" severity="warn" :closable="false">{{ selectionError }}</Message>

          <template v-if="selectedPoint">
            <div v-if="selectedDistanceMeters !== null" class="selection-row">
              <span>{{ t('tripDialogs.staySplit.selectedOnRoute') }}</span>
              <span>{{ formatDistance(selectedDistanceMeters) }}</span>
            </div>

            <div class="time-grid">
              <div class="field">
                <label for="split-stay-start">{{ t('tripDialogs.staySplit.stayStartLabel') }}</label>
                <DatePicker
                  inputId="split-stay-start"
                  v-model="stayStart"
                  @input="onTimeInput('stayStart', $event)" @update:model-value="typedTimeInvalid.stayStart = false"
                  showTime
                  showSeconds
                  :dateFormat="timezone.getPrimeVueDatePickerFormat()"
                  :hourFormat="timezone.getTimeFormat() === '12h' ? '12' : '24'"
                  :disabled="saving"
                />
              </div>
              <div class="field">
                <label for="split-stay-end">{{ t('tripDialogs.staySplit.stayEndLabel') }}</label>
                <DatePicker
                  inputId="split-stay-end"
                  v-model="stayEnd"
                  @input="onTimeInput('stayEnd', $event)" @update:model-value="typedTimeInvalid.stayEnd = false"
                  showTime
                  showSeconds
                  :dateFormat="timezone.getPrimeVueDatePickerFormat()"
                  :hourFormat="timezone.getTimeFormat() === '12h' ? '12' : '24'"
                  :disabled="saving"
                />
              </div>
            </div>

            <div class="field">
              <span class="field-label">{{ t('tripDialogs.staySplit.placeLabel') }}</span>
              <TimelinePlacePicker
                v-model="place"
                :visit-at="timelinePickerToUtc(stayStart, timezone)"
                @preview="placePreview = $event"
                :point="selectedPoint"
                :allow-map="false"
                :allow-search="false"
                external-map
                @request-map="mapRef?.$el?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })"
              />
            </div>

            <Message v-if="validationError" severity="error" :closable="false">{{ validationError }}</Message>
            <Message v-else-if="previewError" severity="error" :closable="false">{{ previewError }}</Message>
            <Message v-else-if="previewing" severity="info" :closable="false">{{ t('tripDialogs.staySplit.updatingPreview') }}</Message>

            <Transition name="preview">
              <section v-if="preview" class="split-preview" aria-live="polite">
                <div class="preview-original">
                  <span class="preview-icon preview-icon--original">
                    <i class="pi pi-clock" aria-hidden="true"></i>
                  </span>
                  <div class="preview-copy">
                    <span class="preview-label">{{ t('tripDialogs.staySplit.preview.originalTrip') }}</span>
                    <strong>{{ formatDuration(originalTripDurationSeconds) }}</strong>
                  </div>
                </div>

                <div class="preview-section-title">{{ t('tripDialogs.staySplit.preview.splitResult') }}</div>

                <ol class="preview-steps">
                  <li class="preview-step">
                    <span class="preview-icon preview-icon--trip">
                      <i class="pi pi-arrow-right" aria-hidden="true"></i>
                    </span>
                    <div class="preview-copy">
                      <strong>{{ t('tripDialogs.staySplit.preview.tripFor', { duration: formatDuration(previewEventSeconds(previewEvents.firstTrip)) }) }}</strong>
                      <span>{{ t('tripDialogs.staySplit.preview.to', { name: previewLocationName }) }}</span>
                    </div>
                  </li>
                  <li class="preview-step">
                    <span class="preview-icon preview-icon--stay">
                      <i class="pi pi-map-marker" aria-hidden="true"></i>
                    </span>
                    <div class="preview-copy">
                      <strong>{{ t('tripDialogs.staySplit.preview.stayAt', { name: previewLocationName }) }}</strong>
                      <span>{{ t('tripDialogs.staySplit.preview.forDuration', { duration: formatDuration(previewStayDurationSeconds) }) }}</span>
                    </div>
                  </li>
                  <li class="preview-step">
                    <span class="preview-icon preview-icon--trip">
                      <i class="pi pi-arrow-right" aria-hidden="true"></i>
                    </span>
                    <div class="preview-copy">
                      <strong>{{ t('tripDialogs.staySplit.preview.tripFor', { duration: formatDuration(previewEventSeconds(previewEvents.secondTrip)) }) }}</strong>
                      <span>{{ t('tripDialogs.staySplit.preview.from', { name: previewLocationName }) }}</span>
                    </div>
                  </li>
                </ol>
              </section>
            </Transition>
          </template>
        </div>

        <div class="split-map">
          <MapContainer
            ref="mapRef"
            :map-id="mapId"
            :center="mapCenter"
            :zoom="13"
            :show-controls="false"
            :enable-fullscreen="false"
            height="100%"
            width="100%"
            @map-ready="handleMapReady"
            @map-click="handleMapClick"
          >
            <template #overlays="{ map }">
              <PathLayer
                v-if="map && pathSegments.length"
                :map="map"
                :path-data="pathSegments"
                :path-options="pathOptions"
                :inspection-enabled="false"
                :show-highlighted-trip-popup="false"
              />
              <TripReconstructionMapOverlay
                v-if="map && selectedPoint"
                :map="map"
                :active-segment="activeStaySegment"
                :context-points="placePreview ? [{ ...placePreview, label: '◇' }] : []"
                :active-segment-index="0"
                :id-prefix="mapId"
                @stay-dragged="handleStayDragged"
              />
            </template>
          </MapContainer>
        </div>
      </div>
    </div>

    <template #footer>
      <Button :label="t('common.cancel')" severity="secondary" outlined :disabled="saving" @click="internalVisible = false" />
      <Button :label="t('tripDialogs.staySplit.saveSplit')" icon="pi pi-check" :disabled="!canSubmit" :loading="saving" @click="saveSplit" />
    </template>
  </Dialog>
</template>

<script setup>
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import DatePicker from 'primevue/datepicker'
import Message from 'primevue/message'
import Tag from 'primevue/tag'
import { useToast } from 'primevue/usetoast'
import MapContainer from '@/components/maps/MapContainer.vue'
import PathLayer from '@/components/maps/layers/PathLayer.vue'
import TripReconstructionMapOverlay from '@/components/trips/reconstruction/TripReconstructionMapOverlay.vue'
import { parseTimelinePickerInput, timelinePickerToUtc } from '@/utils/timelineEditTime'
import TimelinePlacePicker from '@/components/timeline/TimelinePlacePicker.vue'
import { formatDuration } from '@/utils/calculationsHelpers'
import { useTimelineStore } from '@/stores/timeline'
import { useTimelinePreferencesStore } from '@/stores/timelinePreferences'
import { useTimezone } from '@/composables/useTimezone'
import { normalizeLatLngPoint } from '@/maps/shared/coordinateUtils'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'
import { placePayload } from '@/utils/timelineEditPlace'
import {
  normalizeTripPathPoints,
  normalizeTripPathSegments,
  resolveSplitSelectionRadiusMeters,
  resolveStayWindowFromSelection,
  validateStayWindowSelection
} from '@/utils/tripStaySplitSelection'
import '@/maps/shared/styles/tripReconstructionMarkers.css'

const props = defineProps({
  visible: {
    type: Boolean,
    default: false
  },
  trip: {
    type: Object,
    default: null
  },
  readOnly: {
    type: Boolean,
    default: false
  }
})

const emit = defineEmits(['close', 'split'])

const { t } = useI18n()
const toast = useToast()
const timelineStore = useTimelineStore()
const timelinePreferencesStore = useTimelinePreferencesStore()
const timezone = useTimezone()

const typedTimeInvalid = ref({ stayStart: false, stayEnd: false })
function onTimeInput(field, event) {
  const parsed = parseTimelinePickerInput(event, timezone, true)
  typedTimeInvalid.value[field] = !parsed
  if (parsed) { if (field === 'stayStart') stayStart.value = parsed; else stayEnd.value = parsed }
}
const stayStart = ref(null)
const stayEnd = ref(null)
const place = ref(null)
const placePreview = ref(null)
const pathPoints = ref([])
const pathSegments = ref([])
const selectedPoint = ref(null)
const selectedDistanceMeters = ref(null)
const preview = ref(null)
const pathLoading = ref(false)
const previewing = ref(false)
const saving = ref(false)
const pathError = ref('')
const selectionError = ref('')
const previewError = ref('')
const mapRef = ref(null)
let previewRequestToken = 0
let previewTimer = null

const internalVisible = computed({
  get: () => props.visible,
  set: (value) => {
    if (!value && !saving.value && (!selectedPoint.value || window.confirm(t('timeline.edit.discardChanges')))) emit('close')
  }
})

const mapId = computed(() => `trip-stay-split-map-${props.trip?.id || 'new'}`)

const tripStart = computed(() => props.trip?.timestamp || null)
const tripEnd = computed(() => {
  if (!props.trip?.timestamp || !props.trip?.tripDuration) return null
  return timezone.fromUtc(props.trip.timestamp).add(props.trip.tripDuration, 'second').utc().toISOString()
})

const splitRadiusMeters = computed(() => (
  resolveSplitSelectionRadiusMeters(timelinePreferencesStore.timelinePreferences)
))

const formatTripRange = computed(() => {
  if (!tripStart.value || !tripEnd.value) return t('tripDialogs.staySplit.unknownTimeRange')
  return `${formatDateTime(tripStart.value)} - ${formatDateTime(tripEnd.value)}`
})

const mapCenter = computed(() => {
  if (selectedPoint.value) return [selectedPoint.value.latitude, selectedPoint.value.longitude]
  if (pathPoints.value.length > 0) {
    const point = pathPoints.value[Math.floor(pathPoints.value.length / 2)]
    return [point.latitude, point.longitude]
  }
  return [51.505, -0.09]
})

const pathOptions = {
  color: '#f59e0b',
  weight: 5,
  opacity: 0.9,
  smoothFactor: 1
}

const activeStaySegment = computed(() => selectedPoint.value
  ? {
      id: 'split-stay',
      segmentType: 'STAY',
      latitude: selectedPoint.value.latitude,
      longitude: selectedPoint.value.longitude,
      locationName: place.value?.locationName || t('tripDialogs.staySplit.selectedStayFallback')
    }
  : null)

const validationError = computed(() => {
  if (typedTimeInvalid.value.stayStart || typedTimeInvalid.value.stayEnd) return t('tripDialogs.staySplit.validation.selectValidTimes')
  if (!props.trip?.id) return t('tripDialogs.staySplit.validation.tripMissing')
  if (props.readOnly) return t('tripDialogs.staySplit.validation.readOnly')
  if (!selectedPoint.value) return t('tripDialogs.staySplit.validation.selectStayLocation')
  const range = selectedRange()
  if (!range.start || !range.end) return t(stayStart.value && stayEnd.value ? 'timeline.edit.uncertainTime' : 'tripDialogs.staySplit.validation.selectValidTimes')
  if (new Date(range.end) <= new Date(range.start)) return t('tripDialogs.staySplit.validation.endAfterStart')
  if (new Date(range.end).getTime() - new Date(range.start).getTime() < 60_000) return t('tripDialogs.staySplit.validation.minDuration')
  if (tripStart.value && new Date(range.start) <= new Date(tripStart.value)) return t('tripDialogs.staySplit.validation.startAfterTripStart')
  if (tripEnd.value && new Date(range.end) >= new Date(tripEnd.value)) return t('tripDialogs.staySplit.validation.endBeforeTripEnd')
  const selectionValidation = validateStayWindowSelection(pathPoints.value, selectedPoint.value, range, {
    radiusMeters: splitRadiusMeters.value,
    tripStart: tripStart.value,
    tripEnd: tripEnd.value
  })
  if (selectionValidation.error) return selectionValidation.error
  if (!place.value) return t('tripDialogs.staySplit.validation.selectPlace')
  return ''
})

const canSubmit = computed(() => !validationError.value && !!preview.value && !saving.value && !previewing.value)

const originalTripDurationSeconds = computed(() => {
  const duration = Number(props.trip?.tripDuration)
  return Number.isFinite(duration) && duration >= 0 ? duration : 0
})

// The edit preview lists the events of the trip's interval; the split turns it into trip, stay, trip.
const previewEvents = computed(() => {
  const events = preview.value?.events || []
  const stayIndex = events.findIndex(event => event.type === 'STAY')
  const stay = stayIndex >= 0 ? events[stayIndex] : null
  return {
    stay,
    firstTrip: stay ? events.slice(0, stayIndex).reverse().find(event => event.type === 'TRIP') : null,
    secondTrip: stay ? events.slice(stayIndex + 1).find(event => event.type === 'TRIP') : null
  }
})

const previewLocationName = computed(() => (
  previewEvents.value.stay?.locationName || previewEvents.value.stay?.label || place.value?.locationName || t('tripDialogs.staySplit.selectedPlaceFallback')
))

const previewStayDurationSeconds = computed(() => previewEventSeconds(previewEvents.value.stay))

const previewEventSeconds = (event) => {
  const start = Date.parse(event?.start)
  const end = Date.parse(event?.end)
  if (!Number.isFinite(start) || !Number.isFinite(end) || end <= start) return 0
  return Math.round((end - start) / 1000)
}

watch(
  () => [props.visible, props.trip?.id],
  async ([visible]) => {
    if (!visible || !props.trip?.id) return
    resetForm()
    await loadPath()
  },
  { immediate: true }
)

watch([selectedPoint, stayStart, stayEnd, place, typedTimeInvalid], () => {
  schedulePreview()
}, { deep: true, flush: 'sync' })

const resetForm = () => {
  placePreview.value = null
  typedTimeInvalid.value = { stayStart: false, stayEnd: false }
  if (previewTimer) clearTimeout(previewTimer)
  previewTimer = null
  previewRequestToken++
  pathPoints.value = []
  pathSegments.value = []
  selectedPoint.value = null
  selectedDistanceMeters.value = null
  preview.value = null
  pathError.value = ''
  selectionError.value = ''
  previewError.value = ''
  previewing.value = false
  place.value = null
  stayStart.value = null
  stayEnd.value = null
}

const loadPath = async () => {
  if (!tripStart.value || !tripEnd.value) return
  pathLoading.value = true
  try {
    if (!timelinePreferencesStore.hasPreferences) {
      try {
        await timelinePreferencesStore.fetchTimelinePreferences()
      } catch {
        // Fall back to the default 150m snap radius.
      }
    }

    const path = await timelineStore.fetchTripPath(tripStart.value, tripEnd.value, { simplify: false })
    pathPoints.value = normalizeTripPathPoints(path?.points || [])
    pathSegments.value = normalizeTripPathSegments(path?.segments || [], path?.points || [])
    if (pathPoints.value.length === 0) {
      pathError.value = t('tripDialogs.staySplit.pathErrors.noPoints')
    }
    await nextTick()
    fitTripPath()
  } catch (error) {
    pathError.value = error.response?.data?.message || error.message || t('tripDialogs.staySplit.pathErrors.loadFailed')
  } finally {
    pathLoading.value = false
  }
}

const handleMapReady = () => {
  nextTick(() => fitTripPath())
}

const handleMapClick = (event) => {
  applyMapSelection(event?.latlng || event?.lngLat || event)
}

const handleStayDragged = ({ latitude, longitude }) => {
  applyMapSelection({ latitude, longitude })
}

const applyMapSelection = (rawCoordinate) => {
  const coordinate = normalizeLatLngPoint(rawCoordinate)
  if (!coordinate) {
    selectionError.value = t('tripDialogs.staySplit.validation.selectValidStayLocation')
    return
  }

  const result = resolveStayWindowFromSelection(pathPoints.value, coordinate, {
    radiusMeters: splitRadiusMeters.value,
    tripStart: tripStart.value,
    tripEnd: tripEnd.value
  })

  if (result.error) {
    if (previewTimer) clearTimeout(previewTimer)
    previewTimer = null
    previewRequestToken++
    selectionError.value = result.error
    selectedPoint.value = null
    selectedDistanceMeters.value = Number.isFinite(result.nearestDistanceMeters) ? result.nearestDistanceMeters : null
    stayStart.value = null
    stayEnd.value = null
    place.value = null
    preview.value = null
    previewError.value = ''
    previewing.value = false
    return
  }

  selectedPoint.value = result.point
  selectedDistanceMeters.value = result.nearestDistanceMeters
  stayStart.value = toPickerDate(result.startTime)
  stayEnd.value = toPickerDate(result.endTime)
  selectionError.value = ''
}

const fitTripPath = () => {
  if (!mapRef.value || pathPoints.value.length === 0) return
  mapRef.value.invalidateSize?.()
  const bounds = pathPoints.value.map((point) => [point.latitude, point.longitude])
  if (bounds.length === 1) {
    mapRef.value.setView?.(bounds[0], 15)
    return
  }
  mapRef.value.fitBounds?.(bounds, { padding: [30, 30], maxZoom: 16 })
}

const schedulePreview = () => {
  if (previewTimer) clearTimeout(previewTimer)
  const token = ++previewRequestToken
  preview.value = null
  previewError.value = ''

  if (!props.visible || !selectedPoint.value || validationError.value) {
    previewing.value = false
    return
  }

  previewing.value = true
  previewTimer = setTimeout(() => loadPreview(token), 250)
}

const loadPreview = async (token) => {
  try {
    const result = await timelineStore.previewCorrections(buildRequest())
    if (token !== previewRequestToken) return
    preview.value = result
  } catch (error) {
    if (token !== previewRequestToken) return
    previewError.value = formatApiErrorDetail(error, t('tripDialogs.staySplit.previewErrorFallback'))
  } finally {
    if (token === previewRequestToken) previewing.value = false
  }
}

const saveSplit = async () => {
  if (!canSubmit.value) return
  saving.value = true
  try {
    const result = await timelineStore.saveCorrections(buildRequest())
    emit('split', result)
    emit('close')
  } catch (error) {
    toast.add({
      severity: 'error',
      summary: t('tripDialogs.staySplit.toasts.splitFailedSummary'),
      detail: formatApiErrorDetail(error, t('tripDialogs.staySplit.toasts.splitFailedFallback')),
      life: 5000
    })
  } finally {
    saving.value = false
  }
}

// The split is a stay correction over the chosen part of the trip, so it is listed, undone and replayed like every
// other timeline correction. The editor marks it as a manual split when it carves the trip.
const buildRequest = () => {
  const range = selectedRange()
  return {
    contextStart: tripStart.value,
    contextEnd: tripEnd.value,
    activities: [{
      segmentType: 'STAY',
      startTime: range.start,
      endTime: range.end,
      ...placePayload(place.value)
    }]
  }
}

const selectedRange = () => {
  return { start: timelinePickerToUtc(stayStart.value, timezone), end: timelinePickerToUtc(stayEnd.value, timezone) }
}

const toPickerDate = (utcValue) => {
  if (!utcValue) return null
  const value = timezone.fromUtc(utcValue)
  return new Date(value.year(), value.month(), value.date(), value.hour(), value.minute(), value.second(), value.millisecond())
}

const formatDateTime = (value) => `${timezone.formatDateDisplay(value)} ${timezone.formatTime(value)}`
const formatDistance = (value) => value < 1000
  ? t('tripDialogs.staySplit.distanceFromClickMeters', { value: Math.round(value) })
  : t('tripDialogs.staySplit.distanceFromClickKm', { value: (value / 1000).toFixed(1) })
</script>

<style scoped>
.split-content {
  display: flex;
  flex-direction: column;
  gap: var(--gp-spacing-md);
}

.trip-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--gp-spacing-xs);
  color: var(--gp-text-secondary);
  font-size: 0.875rem;
}

.split-workspace {
  display: grid;
  grid-template-columns: minmax(0, 4fr) minmax(0, 8fr);
  gap: var(--gp-spacing-md);
  align-items: start;
}

.split-details {
  display: flex;
  flex-direction: column;
  gap: var(--gp-spacing-md);
}

.split-map {
  height: clamp(360px, 48vh, 460px);
  overflow: hidden;
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-small);
}

.split-map :deep(.trip-reconstruction-waypoint-icon--stay),
.split-map :deep(.trip-reconstruction-waypoint-marker--stay) {
  width: 42px;
  height: 42px;
  background: #2563eb;
  border: 3px solid #ffffff;
  box-shadow:
    0 0 0 4px rgba(37, 99, 235, 0.28),
    0 8px 22px rgba(15, 23, 42, 0.35);
  font-size: 1rem;
}

.selection-row {
  min-height: 1.25rem;
  display: flex;
  flex-wrap: wrap;
  gap: var(--gp-spacing-sm);
  color: var(--gp-text-secondary);
  font-size: 0.875rem;
}

.time-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--gp-spacing-md);
}

.field {
  display: flex;
  flex-direction: column;
  gap: var(--gp-spacing-xs);
}

.field label,
.field-label {
  color: var(--gp-text-primary);
  font-weight: 600;
  font-size: 0.875rem;
}

.split-preview {
  display: flex;
  flex-direction: column;
  gap: var(--gp-spacing-sm);
  padding: var(--gp-spacing-md);
  border: 1px solid rgba(34, 197, 94, 0.35);
  border-radius: var(--gp-radius-small);
  background: rgba(34, 197, 94, 0.08);
  color: var(--gp-text-primary);
}

.preview-original,
.preview-step {
  display: flex;
  align-items: flex-start;
  gap: var(--gp-spacing-sm);
}

.preview-original {
  padding-bottom: var(--gp-spacing-sm);
  border-bottom: 1px solid var(--gp-border);
}

.preview-section-title {
  color: var(--gp-text-secondary);
  font-size: 0.8rem;
  font-weight: 700;
  text-transform: uppercase;
}

.preview-steps {
  display: flex;
  flex-direction: column;
  gap: var(--gp-spacing-sm);
  margin: 0;
  padding: 0;
  list-style: none;
}

.preview-icon {
  width: 2rem;
  height: 2rem;
  flex: 0 0 2rem;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 999px;
  color: #ffffff;
}

.preview-icon--original {
  background: #64748b;
}

.preview-icon--trip {
  background: #2563eb;
}

.preview-icon--stay {
  background: #16a34a;
}

.preview-copy {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 0.15rem;
}

.preview-copy strong,
.preview-copy span {
  overflow-wrap: anywhere;
}

.preview-copy span,
.preview-label {
  color: var(--gp-text-secondary);
}

.preview-enter-active,
.preview-leave-active {
  transition: opacity 0.2s ease, transform 0.2s ease;
}

.preview-enter-from,
.preview-leave-to {
  opacity: 0;
  transform: translateY(-0.25rem);
}

:global(.trip-stay-split-dialog) {
  width: 92vw;
  max-width: 1200px;
}

@media (max-width: 767px) {
  .split-workspace {
    grid-template-columns: 1fr;
  }

  .split-map {
    order: -1;
    height: clamp(220px, 40vh, 320px);
  }

  .time-grid {
    grid-template-columns: 1fr;
  }
}
</style>
