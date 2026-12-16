<template>
  <Dialog :visible="internalVisible"
          @update:visible="onDialogHide"
          v-model:header="internalHeader"
          modal
          :class="isAreaFavorite ? 'gp-dialog-lg' : 'gp-dialog-sm'">
    <div v-if="favoriteLocation" class="edit-favorite-content">
      <!-- Which visits the change applies to -->
      <fieldset v-if="scopeOptions.length > 1 && !favoriteLocation.tempId" class="scope-section">
        <legend class="field-label">{{ t(visit ? 'favoritesGeocodingDialogs.editFavorite.scopeLabel' : 'favoriteHistory.ux.question') }}</legend>
        <div v-for="option in scopeOptions" :key="option.value" class="scope-option">
          <RadioButton v-model="scope" :inputId="`edit-scope-${option.value}`" name="edit-scope" :value="option.value"
                       :disabled="option.disabled"/>
          <label :for="`edit-scope-${option.value}`">
            <span>{{ option.label }}</span>
            <small v-if="option.hint" class="scope-hint">{{ option.hint }}</small>
          </label>
        </div>
        <label v-if="scope === 'from'" for="edit-scope-date">{{ t('favoriteHistory.ux.changedFrom') }}</label>
        <FavoriteDateTimeInput v-if="scope === 'from'"
                               id="edit-scope-date"
                               v-model="effectiveFrom"
                               :allowNow="insideVersion(new Date().toISOString())"
                               :min="favoriteLocation.validFrom"
                               :max="favoriteLocation.validUntil"/>
        <small v-if="visit && !changing" class="scope-summary">{{ scopeSummary }}</small>
        <small v-if="scope === 'from' && !insideVersion(effectiveFrom)" class="scope-hint" role="alert">{{ t('favoriteHistory.ux.chooseDate', { from: favoriteLocation.validFrom ? formatBound(favoriteLocation.validFrom) : t('favoriteHistory.fields.noStart'), until: favoriteLocation.validUntil ? formatBound(favoriteLocation.validUntil) : t('favoriteHistory.fields.noEnd') }) }}</small>
        <small v-if="structuralPending" class="scope-hint">{{ t('favoriteHistory.ux.structuralPending') }}</small>
      </fieldset>

      <!-- A change from a date: the saved details stay before it, the fields below hold the new ones -->
      <div v-if="changing" class="before-change">
        <span class="field-label">{{ changeFrom ? t('favoriteHistory.ux.beforeChange', { date: formatBound(changeFrom) }) : t('favoriteHistory.ux.beforeChangeAny') }}</span>
        <span>{{ beforeText }}</span>
      </div>

      <div v-if="hasHistoryInfo && !changing" class="version-info">
        <i class="pi pi-history" aria-hidden="true"></i>
        <span>{{ t('favoritesGeocodingDialogs.editFavorite.appliesLabel', { period: periodText(favoriteLocation) }) }}</span>
        <Button :label="t('favoritesGeocodingDialogs.editFavorite.historyButton')"
                size="small"
                text
                @click="openHistory"/>
      </div>

      <div class="details" :class="{ 'new-details': changing }">
        <span v-if="changing" class="new-details-title">{{ changeFrom ? t('favoriteHistory.ux.newDetails', { date: formatBound(changeFrom) }) : t('favoriteHistory.ux.newDetailsAny') }}</span>
        <div class="form-field">
          <label for="name" class="field-label">{{ t(changing ? 'favoriteHistory.fields.newName' : 'favoritesGeocodingDialogs.editFavorite.nameLabel') }}</label>
          <InputText
            id="name"
            v-model="favoriteLocation.name"
            :placeholder="changing ? originalName : t('favoritesGeocodingDialogs.editFavorite.namePlaceholder')"
            class="w-full"
          />
          <small v-if="favoriteLocation.fieldErrors?.name" role="alert">{{ favoriteLocation.fieldErrors.name }}</small>
          <template v-if="changing">
            <small class="scope-summary">{{ changeSummary }}</small>
            <small v-if="detailsUnchanged" class="scope-hint" role="alert">{{ t('favoriteHistory.ux.nothingChanged', { name: originalName }) }}</small>
            <Button v-if="favoriteLocation.name !== originalName" :label="t('favoriteHistory.ux.keepName', { name: originalName })"
                    link size="small" class="keep-name" @click="keepName"/>
          </template>
        </div>

        <div v-if="scope !== 'visit' && (!favoriteLocation.tempId || favoriteLocation.id)" class="form-field">
          <label for="city" class="field-label">{{ t('favoritesGeocodingDialogs.editFavorite.cityLabel') }}</label>
          <InputText
            id="city"
            v-model="favoriteLocation.city"
            :placeholder="t('favoritesGeocodingDialogs.editFavorite.cityPlaceholder')"
            class="w-full"
          />
        </div>

        <div v-if="scope !== 'visit' && (!favoriteLocation.tempId || favoriteLocation.id)" class="form-field">
          <label for="country" class="field-label">{{ t('favoritesGeocodingDialogs.editFavorite.countryLabel') }}</label>
          <InputText
            id="country"
            v-model="favoriteLocation.country"
            :placeholder="t('favoritesGeocodingDialogs.editFavorite.countryPlaceholder')"
            class="w-full"
          />
        </div>

        <!-- Position of a point favorite -->
        <div v-if="!isAreaFavorite && scope !== 'visit'" class="position-section">
          <span class="field-label">{{ t('favoritesGeocodingDialogs.editFavorite.positionLabel') }}</span>
          <div class="position-fields">
            <InputNumber inputId="edit-favorite-latitude" v-model="position.latitude" :min="-90" :max="90"
                         :minFractionDigits="0" :maxFractionDigits="7"
                         :aria-label="t('favoritesGeocodingDialogs.editFavorite.latitudeLabel')"
                         :placeholder="t('favoritesGeocodingDialogs.editFavorite.latitudeLabel')"/>
            <InputNumber inputId="edit-favorite-longitude" v-model="position.longitude" :min="-180" :max="180"
                         :minFractionDigits="0" :maxFractionDigits="7"
                         :aria-label="t('favoritesGeocodingDialogs.editFavorite.longitudeLabel')"
                         :placeholder="t('favoritesGeocodingDialogs.editFavorite.longitudeLabel')"/>
          </div>
        </div>

        <fieldset v-if="favoriteLocation.tempId && !favoriteLocation.pendingGeometry" class="scope-section">
          <legend class="field-label">{{ t('favoritesGeocodingDialogs.addFavorite.appliesLabel') }}</legend>
          <label for="pending-definition-from">{{ t('favoritesGeocodingDialogs.addFavorite.fromLabel') }}</label>
          <div v-if="!favoriteLocation.pendingSplit" class="scope-option">
            <Checkbox inputId="pending-no-start" v-model="pendingFromOpen" binary/>
            <label for="pending-no-start">{{ t('favoriteHistory.fields.noStart') }}</label>
          </div>
          <FavoriteDateTimeInput v-if="!pendingFromOpen" id="pending-definition-from" v-model="pendingFrom"
            @update:invalid="pendingFromInvalid = $event"
            :allowNow="!favoriteLocation.pendingSplit || insideVersion(new Date().toISOString(), original)"
            :min="favoriteLocation.pendingSplit ? original?.validFrom : null" :max="favoriteLocation.pendingSplit ? original?.validUntil : null"/>
          <small v-if="favoriteLocation.pendingSplit && !insideVersion(pendingFrom, original)" role="alert">{{ t('favoriteHistory.ux.chooseDate', { from: original?.validFrom ? formatBound(original.validFrom) : t('favoriteHistory.fields.noStart'), until: original?.validUntil ? formatBound(original.validUntil) : t('favoriteHistory.fields.noEnd') }) }}</small>
          <template v-if="!favoriteLocation.pendingSplit">
            <label for="pending-definition-until">{{ t('favoritesGeocodingDialogs.addFavorite.untilLabel') }}</label>
            <div class="scope-option">
              <Checkbox inputId="pending-no-end" v-model="pendingUntilOpen" binary/>
              <label for="pending-no-end">{{ t('favoriteHistory.fields.noEnd') }}</label>
            </div>
            <FavoriteDateTimeInput v-if="!pendingUntilOpen" id="pending-definition-until" v-model="pendingUntil" end allowNow
              @update:invalid="pendingUntilInvalid = $event"/>
          </template>
        </fieldset>

        <!-- Area Bounds Section (only for AREA favorites) -->
        <div v-if="isAreaFavorite && scope !== 'visit'" class="bounds-section">
          <div class="bounds-header">
            <div class="bounds-title-group">
              <i class="pi pi-th-large"></i>
              <span class="bounds-title">{{ t('favoritesGeocodingDialogs.editFavorite.areaBoundariesTitle') }}</span>
            </div>
            <Button
              v-if="!isDrawing()"
              :label="t('favoritesGeocodingDialogs.areaDrawing.adjust')"
              icon="pi pi-arrows-alt"
              size="small"
              @click="handleAdjustVertices"
            />
            <Button
              v-if="!isDrawing()"
              :label="t('favoritesGeocodingDialogs.editFavorite.redrawArea')"
              icon="pi pi-pencil"
              size="small"
              @click="handleRedrawArea"
            />
          </div>

          <AreaDrawingControls inline :state="drawingState" @shape="startDrawing" @preview-pause="clearPointerPreview" @finish="finishPolygon" @undo="undoPoint" @cancel="stopDrawing" />

          <!-- Map for drawing area -->
          <div class="map-container">
            <BaseMap
              mapId="edit-area-map"
              :center="mapCenter"
              height="100%"
              width="100%"
              @map-ready="handleMapReady"
              ref="baseMapRef"
            />

          </div>

          <!-- Coordinates Display (read-only) -->
          <div class="bounds-info">
            <span class="bounds-info-label">{{ t('favoritesGeocodingDialogs.editFavorite.currentBoundsLabel') }}</span>
            <span class="bounds-info-text">
              {{ t('favoritesGeocodingDialogs.editFavorite.neLabel') }} {{ favoriteLocation.northEastLat?.toFixed(6) }}, {{ favoriteLocation.northEastLon?.toFixed(6) }}
              | {{ t('favoritesGeocodingDialogs.editFavorite.swLabel') }} {{ favoriteLocation.southWestLat?.toFixed(6) }}, {{ favoriteLocation.southWestLon?.toFixed(6) }}
            </span>
          </div>
        </div>
      </div>
      <FavoriteChangePreview v-if="!favoriteLocation.tempId || favoriteLocation.pendingSplit || favoriteLocation.pendingGeometry" :rows="previewRows" :message="previewMessage"/>
      <small v-if="favoriteLocation.editorError" role="alert">{{ favoriteLocation.editorError }}</small>
      <small v-if="favoriteLocation.invalid" role="alert">{{ t('favoriteHistory.ux.invalidTarget') }}</small>
    </div>
    <template #footer>
      <Button
        :label="t(queueMode ? 'favoriteHistory.ux.cancelEdit' : 'common.cancel')"
        severity="secondary"
        outlined
        @click="onDialogHide"
      />
      <Button
        :label="saveLabel"
        @click="onEditButton"
        :disabled="isDrawing() || !canSave"
      />
    </template>
  </Dialog>
</template>

<script setup>
import {ref, computed, watch, nextTick, onUnmounted} from 'vue'
import Checkbox from 'primevue/checkbox'
import { useConfirm } from 'primevue/useconfirm'
import { useFavoritesStore } from '@/stores/favorites'
import FavoriteChangePreview from '@/components/favorites/FavoriteChangePreview.vue'
import { areaGeometryKey } from '@/maps/favoritesManagement/shared/favoritesManagementGeometry'
import { useI18n } from 'vue-i18n'
import Button from "primevue/button"
import Dialog from "primevue/dialog"
import InputNumber from "primevue/inputnumber"
import InputText from "primevue/inputtext"
import RadioButton from "primevue/radiobutton"
import FavoriteDateTimeInput from "@/components/favorites/FavoriteDateTimeInput.vue"
import { useFavoriteHistoryFormat } from "@/composables/useFavoriteHistoryFormat"
import BaseMap from '@/components/maps/BaseMap.vue'
import AreaDrawingControls from '@/components/maps/AreaDrawingControls.vue'
import { useAreaDrawingRuntime } from '@/composables/useAreaDrawingRuntime'
import { createFavoriteAreaOverlayAdapter } from '@/maps/favoritesEdit/runtime/createFavoriteAreaOverlayAdapter'
import {
  getAreaPolygonLngLat,
  getAreaCenterLatLng,
  toLeafletBounds
} from '@/maps/favoritesManagement/shared/favoritesManagementGeometry'

const { t } = useI18n()
const confirm = useConfirm()
const store = useFavoritesStore()
const original = ref(null)
const initialDraft = ref('')
const structuralPending = computed(() => {
  const pending = props.queueMode && store.structuralPending(props.favoriteLocation?.historyId)
  return pending?.tempId === props.favoriteLocation?.tempId ? null : pending
})

const props = defineProps({
  visible: Boolean,
  queueMode: Boolean,
  header: String,
  favoriteLocation: Object,
  /**
   * The visit the edit started from, { start } as an ISO instant: offers to rename only this visit, or this visit
   * and the later ones.
   */
  visit: { type: Object, default: null }
})

const emit = defineEmits(['edit-favorite', 'close', 'open-history'])
const { periodText, formatBound } = useFavoriteHistoryFormat()

// The position of a point favorite, editable
const position = ref({
  latitude: props.favoriteLocation?.latitude ?? null,
  longitude: props.favoriteLocation?.longitude ?? null
})

const hasHistoryInfo = computed(() => Boolean(props.favoriteLocation?.historyId))

/** Strictly inside the version's period, so both sides of a change keep a period. */
const insideVersion = (instant, period = props.favoriteLocation) => {
  if (!instant) return false
  const at = new Date(instant).getTime()
  const from = period?.validFrom ? new Date(period.validFrom).getTime() : null
  const until = period?.validUntil ? new Date(period.validUntil).getTime() : null
  return (from === null || at > from) && (until === null || at < until)
}

// Which visits the change applies to: all visits of this version (the default), from a date on, or, from a visit,
// only that visit or that visit and the later ones
const scope = ref(props.favoriteLocation?.initialScope || 'version')
const effectiveFrom = ref(null)
const originalName = ref(props.favoriteLocation?.name || '')
const pendingFrom = ref(props.favoriteLocation?.validFrom || null)
const pendingUntil = ref(props.favoriteLocation?.validUntil || null)
const pendingFromOpen = ref(false), pendingUntilOpen = ref(false)
const pendingFromInvalid = ref(false), pendingUntilInvalid = ref(false)
/** Which visits a correction of the version changes, as a sentence for each kind of period. */
const correctHint = ({ validFrom, validUntil }, name) => {
  if (validFrom && validUntil) return t('favoriteHistory.ux.correctHintBetween', { name, from: formatBound(validFrom), until: formatBound(validUntil) })
  if (validFrom) return t('favoriteHistory.ux.correctHintFrom', { name, date: formatBound(validFrom) })
  if (validUntil) return t('favoriteHistory.ux.correctHintUntil', { name, date: formatBound(validUntil) })
  return t('favoriteHistory.ux.correctHintAll', { name })
}
const scopeOptions = computed(() => {
  if (props.favoriteLocation?.tempId || !props.favoriteLocation?.id) return []
  const name = originalName.value
  if (props.visit?.start) {
    const inside = insideVersion(props.visit.start)
    const atStart = props.favoriteLocation.validFrom && Date.parse(props.visit.start) === Date.parse(props.favoriteLocation.validFrom)
    return [
      { value: 'visit', label: t('favoritesGeocodingDialogs.editFavorite.scopeVisit'), hint: t('favoritesGeocodingDialogs.editFavorite.scopeVisitHint') },
      { value: 'fromVisit', disabled: !inside || Boolean(structuralPending.value),
        label: t('favoritesGeocodingDialogs.editFavorite.scopeFromVisit', { date: formatBound(props.visit.start) }),
        hint: inside ? null : t(atStart ? 'favoriteHistory.ux.visitAtStart' : 'favoriteHistory.ux.visitOutside') },
      { value: 'version', label: t('favoriteHistory.ux.allVisits', { name }) }
    ]
  }
  return [
    { value: 'version', label: t('favoriteHistory.ux.correct'), hint: correctHint(props.favoriteLocation, name) },
    { value: 'from', label: t('favoriteHistory.ux.changed'), hint: t('favoriteHistory.ux.changedHint', { name }), disabled: Boolean(structuralPending.value) }
  ]
})

/** When the changed version starts, for the scopes that change the place from a date on. */
const changeFrom = computed(() => {
  if (scope.value === 'from') return effectiveFrom.value
  if (scope.value === 'fromVisit') return props.visit?.start
  return null
})

// A change from a date on: the saved details keep applying before it, the fields hold the new details
const CHANGE_SCOPES = ['from', 'fromVisit']
const changing = computed(() => CHANGE_SCOPES.includes(scope.value))
const trimmed = value => (value || '').trim()
const beforeText = computed(() => {
  const place = [original.value?.city, original.value?.country].filter(Boolean).join(', ')
  return place ? `${originalName.value} · ${place}` : originalName.value
})
/** Nothing would differ from the saved details, so a change from a date would only repeat them. */
const detailsUnchanged = computed(() => changing.value && Boolean(original.value)
  && trimmed(props.favoriteLocation?.name) === trimmed(originalName.value)
  && trimmed(props.favoriteLocation?.city) === trimmed(original.value.city)
  && trimmed(props.favoriteLocation?.country) === trimmed(original.value.country)
  && !geometryChanged.value)
const changeSummary = computed(() => {
  if (!changeFrom.value) return t('favoritesGeocodingDialogs.editFavorite.summaryPickDate')
  const date = formatBound(changeFrom.value), newName = trimmed(props.favoriteLocation?.name)
  return newName ? t('favoriteHistory.summary.split', { name: originalName.value, newName, date })
    : t('favoriteHistory.ux.enterNewName', { date })
})
const saveLabel = computed(() => {
  if (props.queueMode) return t('favoriteHistory.dialog.queue')
  if (!changeFrom.value) return t('favoritesGeocodingDialogs.editFavorite.save')
  const date = formatBound(changeFrom.value), name = trimmed(props.favoriteLocation?.name)
  return name ? t('favoriteHistory.ux.saveNamedFrom', { name, date }) : t('favoriteHistory.ux.saveFrom', { date })
})

/**
 * A change from a date asks for the new name, so its field starts empty unless a name was already typed; going back
 * to a correction restores the saved name if the field was left empty.
 */
const syncNameWithScope = (next, previous) => {
  const favorite = props.favoriteLocation
  if (!favorite || favorite.tempId) return
  const nowChanging = CHANGE_SCOPES.includes(next), wasChanging = CHANGE_SCOPES.includes(previous)
  if (nowChanging && !wasChanging && favorite.name === originalName.value) favorite.name = ''
  else if (wasChanging && !nowChanging && !trimmed(favorite.name)) favorite.name = originalName.value
}
watch(scope, (next, previous) => {
  syncNameWithScope(next, previous)
  if (CHANGE_SCOPES.includes(next)) nextTick(() => document.getElementById('name')?.focus())
})
/** For a change of the location or the city only. */
const keepName = () => { props.favoriteLocation.name = originalName.value }

const scopeSummary = computed(() => {
  const name = originalName.value
  switch (scope.value) {
    case 'visit': return t('favoritesGeocodingDialogs.editFavorite.summaryVisit')
    case 'from':
    case 'fromVisit':
      return changeFrom.value
        ? t('favoritesGeocodingDialogs.editFavorite.summaryFrom', { name, date: formatBound(changeFrom.value) })
        : t('favoritesGeocodingDialogs.editFavorite.summaryPickDate')
    default: return t('favoriteHistory.ux.detailsPreview', { name })
  }
})

const canSave = computed(() => {
  if (!props.favoriteLocation?.name?.trim() || props.favoriteLocation?.invalid) return false
  if (props.queueMode && !props.favoriteLocation.tempId && store.removalPending(props.favoriteLocation.id)) return false
  if (structuralPending.value && (geometryChanged.value || changing.value)) return false
  if (props.favoriteLocation.tempId) {
    if (!props.favoriteLocation.pendingGeometry && ((!pendingFromOpen.value && (!pendingFrom.value || pendingFromInvalid.value))
      || (!props.favoriteLocation.pendingSplit && !pendingUntilOpen.value && (!pendingUntil.value || pendingUntilInvalid.value)))) return false
    if (props.favoriteLocation.pendingSplit && !insideVersion(pendingFrom.value, original.value)) return false
    if (!pendingFromOpen.value && !pendingUntilOpen.value && pendingFrom.value && pendingUntil.value && new Date(pendingFrom.value) >= new Date(pendingUntil.value)) return false
  }
  if (!isAreaFavorite.value && scope.value !== 'visit'
      && (!Number.isFinite(position.value.latitude) || !Number.isFinite(position.value.longitude))) return false
  if (changing.value) return insideVersion(changeFrom.value) && !detailsUnchanged.value
  return true
})


// Dialog state
const internalVisible = ref(props.visible)
const internalHeader = ref(props.header)

// Map state
const baseMapRef = ref(null)
const mapInstance = ref(null)
const areaOverlayAdapter = ref(null)
const initialCenter = getAreaCenterLatLng(props.favoriteLocation)
const mapCenter = initialCenter ? [initialCenter.lat, initialCenter.lng] : [51.505, -0.09]

// Computed
const isAreaFavorite = computed(() => props.favoriteLocation?.type === 'AREA')

// Rectangle drawing composable
const {
  drawingState,
  startEditing,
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
    const bounds = data.bounds
    const southWest = bounds.getSouthWest()
    const northEast = bounds.getNorthEast()

    props.favoriteLocation.geometry = data.geometry
    props.favoriteLocation.latitude = null
    props.favoriteLocation.longitude = null
    // Update the favoriteLocation with new bounds
    props.favoriteLocation.northEastLat = northEast.lat
    props.favoriteLocation.northEastLon = northEast.lng
    props.favoriteLocation.southWestLat = southWest.lat
    props.favoriteLocation.southWestLon = southWest.lng

    // Redraw the rectangle on the map
    drawCurrentArea()
  },
  onDrawingEnd: () => drawCurrentArea()
})

const clearCurrentAreaOverlay = () => {
  areaOverlayAdapter.value?.clear?.()
}

const initializeAreaOverlayAdapter = (map) => {
  areaOverlayAdapter.value?.destroy?.()
  const adapter = createFavoriteAreaOverlayAdapter(map)
  adapter.initialize(map)
  areaOverlayAdapter.value = adapter
}

// Methods
const handleMapReady = (map) => {
  mapInstance.value = map

  // Initialize rectangle drawing
  initializeDrawing(mapInstance.value)
  initializeAreaOverlayAdapter(mapInstance.value)

  if (isAreaFavorite.value && props.favoriteLocation) {
    const bounds = toLeafletBounds(props.favoriteLocation)
    if (bounds) {
      baseMapRef.value.fitBounds(bounds, {padding: [50, 50], animate: false})
    }

    drawCurrentArea()
  }
}

const drawCurrentArea = () => {
  if (!mapInstance.value || !isAreaFavorite.value) return

  areaOverlayAdapter.value?.draw?.(props.favoriteLocation)
}

const handleAdjustVertices = () => {
  if (!mapInstance.value) return
  clearCurrentAreaOverlay()
  startEditing({type: 'Polygon', coordinates: [getAreaPolygonLngLat(props.favoriteLocation)]})
}

const handleRedrawArea = () => {
  if (!mapInstance.value) return

  clearCurrentAreaOverlay()

  // Start drawing mode
  startDrawing()
}

const onEditButton = () => {
  if (!canSave.value) return

  const basicData = {
    id: props.favoriteLocation.id,
    name: props.favoriteLocation.name,
    city: props.favoriteLocation.city,
    country: props.favoriteLocation.country,
    type: props.favoriteLocation.type,
    historyId: props.favoriteLocation.historyId,
    historyRevision: props.favoriteLocation.historyRevision,
    scope: scope.value === 'fromVisit' ? 'from' : scope.value,
    effectiveFrom: changeFrom.value,
    visit: props.visit,
    preview: previewRows.value,
    ...(props.favoriteLocation.tempId ? { tempId: props.favoriteLocation.tempId,
      validFrom: pendingFromOpen.value ? null : pendingFrom.value, validUntil: pendingUntilOpen.value ? null : pendingUntil.value,
      latitude: position.value.latitude, longitude: position.value.longitude } : {})
  }
  // A point moved to a new position
  if (!isAreaFavorite.value && position.value.latitude != null && position.value.longitude != null
      && (position.value.latitude !== props.favoriteLocation.latitude
          || position.value.longitude !== props.favoriteLocation.longitude)) {
    basicData.position = { latitude: position.value.latitude, longitude: position.value.longitude }
  }

  // If it's an area favorite, also include bounds data
  if (isAreaFavorite.value) {
    basicData.geometry = props.favoriteLocation.geometry
    basicData.latitude = props.favoriteLocation.latitude
    basicData.longitude = props.favoriteLocation.longitude
    basicData.northEastLat = props.favoriteLocation.northEastLat
    basicData.northEastLon = props.favoriteLocation.northEastLon
    basicData.southWestLat = props.favoriteLocation.southWestLat
    basicData.southWestLon = props.favoriteLocation.southWestLon
  }

  emit('edit-favorite', basicData)
}

const draftSnapshot = () => JSON.stringify([props.favoriteLocation, position.value, scope.value, effectiveFrom.value, pendingFrom.value, pendingUntil.value, pendingFromOpen.value, pendingUntilOpen.value])
const onDialogHide = () => {
  const close = () => {
    internalVisible.value = false
    if (isDrawing()) stopDrawing()
    cleanupTempLayer()
    clearCurrentAreaOverlay()
  }
  if (draftSnapshot() !== initialDraft.value) confirm.require({ message: t('favoriteHistory.ux.discardEdit'), header: t('favoriteHistory.ux.discardTitle'), accept: close })
  else close()
}

const openHistory = () => {
  const open = () => emit('open-history', props.favoriteLocation)
  if (draftSnapshot() !== initialDraft.value) confirm.require({ message: t('favoriteHistory.ux.discardEdit'), header: t('favoriteHistory.ux.discardTitle'), accept: open })
  else open()
}

// Watchers
watch([() => props.visible, () => props.favoriteLocation?.id, () => props.favoriteLocation?.tempId], ([val]) => {
  internalVisible.value = val
  if (val) {
    scope.value = props.favoriteLocation?.initialScope || (props.visit?.start ? 'visit' : 'version')
    const now = new Date().toISOString()
    effectiveFrom.value = insideVersion(now) ? now : null
    original.value = JSON.parse(JSON.stringify(props.favoriteLocation?.originalDefinition || props.favoriteLocation || {}))
    originalName.value = original.value.name || ''
    syncNameWithScope(scope.value, null)
    pendingFrom.value = props.favoriteLocation?.validFrom || null
    pendingUntil.value = props.favoriteLocation?.validUntil || null
    pendingFromOpen.value = !props.favoriteLocation?.pendingSplit && !pendingFrom.value
    pendingUntilOpen.value = !pendingUntil.value
    pendingFromInvalid.value = false
    pendingUntilInvalid.value = false
    position.value = {
      latitude: props.favoriteLocation?.latitude ?? null,
      longitude: props.favoriteLocation?.longitude ?? null
    }
    initialDraft.value = draftSnapshot()
  }
}, { immediate: true })

watch(internalVisible, (val) => {
  if (!val) {
    emit('close')
  }
})

watch(
  () => [
    props.favoriteLocation?.geometry,
    props.favoriteLocation?.northEastLat,
    props.favoriteLocation?.northEastLon,
    props.favoriteLocation?.southWestLat,
    props.favoriteLocation?.southWestLon
  ],
  () => {
    if (isAreaFavorite.value && mapInstance.value) {
      drawCurrentArea()
    }
  }
)

watch(() => props.favoriteLocation?.originalDefinition, fresh => {
  if (!fresh) return
  if (!geometryChanged.value) {
    if (fresh.type === 'AREA') Object.assign(props.favoriteLocation, {
      geometry: fresh.geometry, northEastLat: fresh.northEastLat, northEastLon: fresh.northEastLon,
      southWestLat: fresh.southWestLat, southWestLon: fresh.southWestLon
    })
    else position.value = { latitude: fresh.latitude, longitude: fresh.longitude }
  }
  original.value = JSON.parse(JSON.stringify(fresh))
  originalName.value = fresh.name
})
const geometryChanged = computed(() => original.value && (isAreaFavorite.value
  ? areaGeometryKey(props.favoriteLocation) !== areaGeometryKey(original.value)
  : position.value.latitude !== original.value.latitude || position.value.longitude !== original.value.longitude))
const previewRows = computed(() => {
  if (!original.value || scope.value === 'visit' || (changing.value && !changeFrom.value)) return []
  const after = { ...props.favoriteLocation, ...(isAreaFavorite.value ? {} : position.value) }
  const at = props.favoriteLocation.pendingSplit ? pendingFrom.value : changeFrom.value
  if (at) return [
    { before: original.value, after: { ...original.value, validUntil: at } },
    { before: null, after: { ...after, validFrom: at, validUntil: original.value.validUntil } }
  ]
  return geometryChanged.value ? [{ before: original.value, after }] : []
})
const previewMessage = computed(() => changing.value && !changeFrom.value
  ? t('favoritesGeocodingDialogs.editFavorite.summaryPickDate') : scope.value === 'visit' ? t('favoritesGeocodingDialogs.editFavorite.summaryVisit')
  : changeFrom.value || props.favoriteLocation.pendingSplit ? t('favoriteHistory.ux.changedPreview', { date: formatBound(props.favoriteLocation.pendingSplit ? pendingFrom.value : changeFrom.value) })
    : geometryChanged.value ? t('favoriteHistory.ux.geometryPreview') : t('favoriteHistory.ux.detailsPreview', { name: originalName.value }))

// Cleanup on unmount
onUnmounted(() => {
  if (isDrawing()) {
    stopDrawing()
  }
  cleanupTempLayer()

  try {
    clearCurrentAreaOverlay()
  } catch (error) {
    console.warn('Error clearing area overlay:', error)
  }

  areaOverlayAdapter.value?.destroy?.()
  areaOverlayAdapter.value = null
})
</script>

<style scoped>
.edit-favorite-content {
  padding: 0.5rem 0;
  display: flex;
  flex-direction: column;
  gap: 0.75rem;
}

.form-field {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
}

.field-label {
  font-weight: 600;
  font-size: 0.85rem;
  color: var(--gp-text-primary);
}

.details {
  display: flex;
  flex-direction: column;
  gap: 0.75rem;
}

/* The details that apply from the change on */
.new-details {
  border: 1px solid var(--gp-primary);
  border-radius: 8px;
  padding: 0.75rem;
}

.new-details-title {
  font-weight: 600;
  color: var(--gp-primary);
}

/* The saved details, which keep applying before the change */
.before-change {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  padding: 0.75rem;
  border-radius: 8px;
  background: var(--gp-surface-ground);
  color: var(--gp-text-secondary);
}

.keep-name {
  align-self: flex-start;
  padding-left: 0;
}

.version-info {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  flex-wrap: wrap;
  color: var(--gp-text-secondary);
  font-size: 0.85rem;
}

.position-section {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
}

.position-fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0.5rem;
}

.position-fields :deep(.p-inputnumber),
.position-fields :deep(.p-inputnumber-input) {
  width: 100%;
  min-width: 0;
}

.scope-section {
  min-width: 0;
  border: 1px solid var(--gp-border);
  border-radius: 8px;
  padding: 0.75rem;
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.scope-option {
  display: flex;
  align-items: flex-start;
  gap: 0.5rem;
}

.scope-option label {
  display: flex;
  flex-direction: column;
}

.scope-hint,
.scope-summary {
  color: var(--gp-text-secondary);
}

/* Bounds Section */
.bounds-section {
  margin-top: 1rem;
  padding-top: 1rem;
  border-top: 1px solid var(--gp-border);
}

.bounds-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 0.75rem;
}

.bounds-title-group {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  color: var(--gp-text-primary);
}

.bounds-title-group i {
  font-size: 1.1rem;
  color: var(--gp-primary);
}

.bounds-title {
  font-weight: 600;
  font-size: 1rem;
}

/* Map Container */
.map-container {
  width: 100%;
  height: 350px;
  border-radius: var(--gp-radius-medium);
  overflow: hidden;
  border: 1px solid var(--gp-border);
  margin-bottom: 0.75rem;
  position: relative;
}

/* Drawing Instruction Overlay */
.drawing-instruction {
  position: absolute;
  top: 10px;
  left: 50%;
  transform: translateX(-50%);
  background: var(--gp-primary);
  color: var(--gp-neutral-white);
  padding: 0.75rem 1.25rem;
  border-radius: var(--gp-radius-medium);
  display: flex;
  align-items: center;
  gap: 0.5rem;
  z-index: 1000;
  box-shadow: var(--gp-shadow-medium);
  font-size: 0.875rem;
  font-weight: 500;
  animation: fadeIn 0.3s ease;
}

.drawing-instruction i {
  font-size: 1rem;
}

@keyframes fadeIn {
  from {
    opacity: 0;
    transform: translateX(-50%) translateY(-10px);
  }
  to {
    opacity: 1;
    transform: translateX(-50%) translateY(0);
  }
}

/* Bounds Info */
.bounds-info {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  padding: 0.75rem;
  background: var(--gp-surface-ground);
  border-radius: var(--gp-radius-medium);
  font-size: 0.875rem;
}

.bounds-info-label {
  font-weight: 600;
  color: var(--gp-text-secondary);
}

.bounds-info-text {
  font-family: var(--gp-font-mono);
  color: var(--gp-text-primary);
  font-size: 0.8rem;
}

@media (max-width: 768px) {
  .map-container {
    height: 250px;
  }
}

/* Input Styling */
:deep(.p-inputtext) {
  border-radius: var(--gp-radius-medium);
  border: 1px solid var(--gp-border-medium);
  padding: 0.5rem 0.75rem;
  font-size: 0.95rem;
  transition: all 0.2s ease;
}

:deep(.p-inputtext:focus) {
  border-color: var(--gp-primary);
  box-shadow: 0 0 0 3px rgba(26, 86, 219, 0.1);
  outline: none;
}

/* Responsive */
@media (max-width: 768px) {
  .bounds-header {
    flex-direction: column;
    align-items: stretch;
    gap: 0.75rem;
  }

  .bounds-header > button {
    align-self: flex-end;
  }
}
</style>
