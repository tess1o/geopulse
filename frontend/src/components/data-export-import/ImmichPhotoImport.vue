<template>
  <div class="immich-photo-import">
    <div class="timeline-info">
      <i class="pi pi-info-circle"></i>
      <span>{{ t('data.immichImport.intro') }}</span>
    </div>

    <div v-if="configLoading" class="immich-loading">
      <i class="pi pi-spin pi-spinner"></i>
    </div>

    <div v-else-if="!isConfigured" class="form-section">
      <p class="option-description">{{ t('data.immichImport.notConfigured') }}</p>
      <div>
        <Button
            :label="t('data.immichImport.openImmichSettings')"
            icon="pi pi-cog"
            outlined
            size="small"
            @click="router.push({ path: '/app/profile', query: { tab: 'connectedApps', app: 'immich' } })"
        />
      </div>
    </div>

    <template v-else>
      <div class="form-section">
        <h3 class="form-section-title">{{ t('data.immichImport.photosTitle') }}</h3>
        <div class="option-group">
          <label for="immichImportAlbums" class="option-label">{{ t('data.immichImport.albumsLabel') }}</label>
          <MultiSelect
              inputId="immichImportAlbums"
              v-model="selectedAlbumIds"
              :options="albums"
              optionLabel="albumName"
              optionValue="id"
              filter
              :loading="albumsLoading"
              :placeholder="t('data.immichImport.albumsPlaceholder')"
              :disabled="locked"
              display="chip"
              class="immich-album-select"
          />
          <small class="option-description">{{ t('data.immichImport.albumsHint') }}</small>
        </div>

        <div class="option-group">
          <div class="checkbox-option">
            <Checkbox
                v-model="limitToRange"
                inputId="immichImportRange"
                :binary="true"
                :disabled="locked"
            />
            <label for="immichImportRange" class="option-label">{{ t('data.immichImport.limitToRange') }}</label>
          </div>
          <div v-if="limitToRange" class="date-range-controls">
            <div class="date-control">
              <label for="immichImportStart" class="date-label">{{ t('data.importTab.startDateLabel') }}</label>
              <DatePicker
                  id="immichImportStart"
                  v-model="startDate"
                  :dateFormat="timezone.getPrimeVueDatePickerFormat()"
                  :placeholder="t('data.importTab.startDatePlaceholder')"
                  showIcon
                  :disabled="locked"
                  class="date-picker"
              />
            </div>
            <div class="date-control">
              <label for="immichImportEnd" class="date-label">{{ t('data.importTab.endDateLabel') }}</label>
              <DatePicker
                  id="immichImportEnd"
                  v-model="endDate"
                  :dateFormat="timezone.getPrimeVueDatePickerFormat()"
                  :placeholder="t('data.importTab.endDatePlaceholder')"
                  showIcon
                  :disabled="locked"
                  class="date-picker"
              />
            </div>
          </div>
        </div>
      </div>

      <div class="form-actions">
        <Button
            :label="t('data.immichImport.preview')"
            icon="pi pi-eye"
            :loading="previewLoading"
            :disabled="!canPreview"
            @click="loadPreview"
            class="import-button"
        />
        <div class="import-info">
          <small class="import-note">{{ t('data.immichImport.previewHint') }}</small>
        </div>
      </div>

      <div v-if="preview" class="form-section immich-preview">
        <h3 class="form-section-title">{{ t('data.immichImport.previewTitle') }}</h3>

        <div class="immich-preview-stats">
          <div class="immich-stat">
            <span class="detail-label">{{ t('data.immichImport.photosFound') }}</span>
            <span class="immich-stat-value">{{ preview.photosFound.toLocaleString() }}</span>
          </div>
          <div class="immich-stat">
            <span class="detail-label">{{ t('data.immichImport.photosUsed') }}</span>
            <span class="immich-stat-value">{{ preview.photosUsed.toLocaleString() }}</span>
          </div>
          <div class="immich-stat">
            <span class="detail-label">{{ t('data.immichImport.staysToAdd') }}</span>
            <span class="immich-stat-value">{{ preview.stayCount.toLocaleString() }}</span>
          </div>
          <div class="immich-stat">
            <span class="detail-label">{{ t('data.immichImport.daysFilled') }}</span>
            <span class="immich-stat-value">{{ preview.daysFilled.toLocaleString() }}</span>
          </div>
        </div>

        <p v-if="preview.firstDay" class="option-description">
          {{ t('data.immichImport.period', { first: formatDay(preview.firstDay), last: formatDay(preview.lastDay) }) }}
        </p>

        <div v-if="skippedReasons.length" class="option-group">
          <span class="option-label">{{ t('data.immichImport.skippedTitle') }}</span>
          <ul class="immich-skipped-list">
            <li v-for="reason in skippedReasons" :key="reason.key">
              {{ reason.label }}: <strong>{{ reason.count.toLocaleString() }}</strong>
            </li>
          </ul>
        </div>

        <div v-if="preview.stayCount === 0" class="job-error-box">
          <div class="job-error-message">{{ t('data.immichImport.nothingToImport') }}</div>
        </div>

        <div v-else class="option-group">
          <span class="option-label">{{ t('data.immichImport.plannedStaysTitle') }}</span>
          <ul class="immich-stay-list">
            <li v-for="stay in preview.stays" :key="stay.startTime" class="immich-stay">
              <span class="immich-stay-date">{{ timezone.formatDateDisplay(stay.startTime) }}</span>
              <span class="immich-stay-time">
                {{ timezone.formatTime(stay.startTime) }} – {{ timezone.formatTime(stay.endTime) }}
              </span>
              <span class="immich-stay-photos">{{ t('data.immichImport.photoCount', { count: stay.photoCount }) }}</span>
              <a
                  :href="mapLink(stay)"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="immich-stay-location"
              >{{ stay.latitude.toFixed(5) }}, {{ stay.longitude.toFixed(5) }}</a>
            </li>
          </ul>
          <small v-if="preview.stayCount > preview.stays.length" class="option-description">
            {{ t('data.immichImport.moreStays', { count: (preview.stayCount - preview.stays.length).toLocaleString() }) }}
          </small>
        </div>

        <div v-if="preview.stayCount > 0" class="form-actions">
          <Button
              :label="t('data.immichImport.importButton', { count: preview.stayCount.toLocaleString() })"
              icon="pi pi-upload"
              :loading="importing"
              :disabled="locked"
              @click="startImport"
              class="import-button"
          />
          <div class="import-info">
            <small class="import-note">{{ t('data.immichImport.replaceNote') }}</small>
          </div>
        </div>
      </div>

      <div class="form-section">
        <h3 class="form-section-title">{{ t('data.immichImport.removeTitle') }}</h3>
        <p class="option-description">{{ t('data.immichImport.removeDescription') }}</p>
        <div>
          <Button
              :label="t('data.immichImport.removeButton')"
              icon="pi pi-trash"
              severity="danger"
              outlined
              size="small"
              :loading="removing"
              :disabled="locked"
              @click="confirmRemove"
          />
        </div>
      </div>
    </template>
    <ConfirmDialog group="immich-import"/>
  </div>
</template>

<script setup>
import {computed, onMounted, ref, watch} from 'vue'
import {useI18n} from 'vue-i18n'
import {useRouter} from 'vue-router'
import {storeToRefs} from 'pinia'
import {useToast} from 'primevue/usetoast'
import {useConfirm} from 'primevue/useconfirm'
import {useTimezone} from '@/composables/useTimezone'
import {useImmichStore} from '@/stores/immich'
import {useExportImportStore} from '@/stores/exportImport'
import {formatApiErrorDetail} from '@/utils/apiErrorDetail'
import {showDemoModeToast} from '@/utils/demoMode'

const props = defineProps({
  readOnly: {
    type: Boolean,
    default: false
  },
  locked: {
    type: Boolean,
    default: false
  }
})

const emit = defineEmits(['started'])

const {t} = useI18n()
const router = useRouter()
const toast = useToast()
const confirm = useConfirm()
const timezone = useTimezone()
const immichStore = useImmichStore()
const exportImportStore = useExportImportStore()
const {isConfigured, configLoading} = storeToRefs(immichStore)

const albums = ref([])
const albumsLoading = ref(false)
const selectedAlbumIds = ref([])
const limitToRange = ref(false)
const startDate = ref(null)
const endDate = ref(null)
const preview = ref(null)
const previewLoading = ref(false)
const importing = ref(false)
const removing = ref(false)

const SKIP_REASONS = ['dayHasTracking', 'noLocation', 'noTime', 'notOwned', 'archivedOrHidden', 'notAnImage']

const canPreview = computed(() => !props.locked
    && (!limitToRange.value || (startDate.value && endDate.value)))

const skippedReasons = computed(() => SKIP_REASONS
    .map(key => ({key, count: preview.value?.skipped?.[key] || 0, label: t(`data.immichImport.skipped.${key}`)}))
    .filter(reason => reason.count > 0))

// The preview no longer matches once the selection changes
watch([selectedAlbumIds, limitToRange, startDate, endDate], () => {
  preview.value = null
})

const buildRequest = () => ({
  albumIds: selectedAlbumIds.value,
  startTime: limitToRange.value ? timezone.startOfDayUtc(timezone.createFromCalendar(startDate.value)) : null,
  endTime: limitToRange.value ? timezone.endOfDayUtc(timezone.createFromCalendar(endDate.value)) : null
})

const formatDay = (day) => timezone.formatDateDisplay(timezone.createFromCalendar(new Date(`${day}T12:00:00`)))

const mapLink = (stay) =>
    `https://www.openstreetmap.org/?mlat=${stay.latitude}&mlon=${stay.longitude}#map=17/${stay.latitude}/${stay.longitude}`

const showError = (summary, error) => {
  toast.add({severity: 'error', summary, detail: formatApiErrorDetail(error), life: 6000})
}

const loadAlbums = async () => {
  albumsLoading.value = true
  try {
    albums.value = await immichStore.listAlbums() || []
  } catch (error) {
    showError(t('data.immichImport.albumsLoadFailed'), error)
  } finally {
    albumsLoading.value = false
  }
}

const loadPreview = async () => {
  previewLoading.value = true
  try {
    preview.value = await immichStore.previewTimelineImport(buildRequest())
  } catch (error) {
    preview.value = null
    showError(t('data.immichImport.previewFailedSummary'), error)
  } finally {
    previewLoading.value = false
  }
}

const startImport = async () => {
  if (props.readOnly) {
    showDemoModeToast(toast, t('data.importTab.demoToast'))
    return
  }
  importing.value = true
  try {
    const job = await immichStore.startTimelineImport(buildRequest())
    exportImportStore.setCurrentImportJob(job)
    exportImportStore.addImportJob(job)
    preview.value = null
    toast.add({
      severity: 'success',
      summary: t('data.importTab.importStartedSummary'),
      detail: t('data.importTab.importStartedDetail'),
      life: 5000
    })
    emit('started', job)
  } catch (error) {
    if (error.code === 'IMPORT_ACTIVE_JOB_CONFLICT') {
      toast.add({severity: 'warn', summary: t('data.importTab.importInProgressSummary'), detail: formatApiErrorDetail(error), life: 5000})
    } else {
      showError(t('data.importTab.importFailedSummary'), error)
    }
  } finally {
    importing.value = false
  }
}

const confirmRemove = () => {
  if (props.readOnly) {
    showDemoModeToast(toast, t('data.importTab.demoToast'))
    return
  }
  confirm.require({
    group: 'immich-import',
    header: t('data.immichImport.removeConfirmHeader'),
    message: t('data.immichImport.removeConfirmMessage'),
    icon: 'pi pi-exclamation-triangle',
    rejectProps: {label: t('common.cancel'), severity: 'secondary', outlined: true},
    acceptProps: {label: t('data.immichImport.removeButton'), severity: 'danger'},
    accept: removeImportedPoints
  })
}

const removeImportedPoints = async () => {
  removing.value = true
  try {
    const result = await immichStore.removeImportedPoints()
    preview.value = null
    toast.add(result?.deletedCount
        ? {
          severity: 'success',
          summary: t('data.immichImport.removedSummary'),
          detail: t('data.immichImport.removedDetail', {count: result.deletedCount.toLocaleString()}),
          life: 6000
        }
        : {severity: 'info', summary: t('data.immichImport.nothingToRemove'), life: 4000})
  } catch (error) {
    showError(t('data.immichImport.removeFailedSummary'), error)
  } finally {
    removing.value = false
  }
}

onMounted(async () => {
  try {
    await immichStore.fetchConfig()
  } catch {
    // isConfigured stays false and the panel points to the Immich settings
  }
  if (isConfigured.value) {
    await loadAlbums()
  }
})
</script>

<style scoped>
.immich-photo-import {
  display: flex;
  flex-direction: column;
  gap: 1.5rem;
}

.immich-loading {
  color: var(--gp-text-secondary);
}

.immich-album-select {
  width: 100%;
  max-width: 36rem;
}

.immich-preview-stats {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  gap: 1rem;
}

.immich-stat {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  padding: 0.75rem 1rem;
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-medium);
  background: var(--gp-surface-muted);
}

.immich-stat-value {
  font-size: 1.25rem;
  font-weight: 600;
  color: var(--gp-text-primary);
}

.immich-skipped-list {
  margin: 0;
  padding-left: 1.25rem;
  color: var(--gp-text-secondary);
}

.immich-stay-list {
  list-style: none;
  margin: 0;
  padding: 0;
  max-height: 20rem;
  overflow-y: auto;
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-medium);
}

.immich-stay {
  display: grid;
  grid-template-columns: minmax(6rem, auto) minmax(7rem, auto) minmax(5rem, auto) 1fr;
  gap: 0.75rem;
  padding: 0.5rem 0.75rem;
  border-bottom: 1px solid var(--gp-border);
  font-size: 0.9rem;
  color: var(--gp-text-primary);
}

.immich-stay:last-child {
  border-bottom: none;
}

.immich-stay-photos,
.immich-stay-time {
  color: var(--gp-text-secondary);
}

.immich-stay-location {
  text-align: right;
  color: var(--gp-primary);
  font-variant-numeric: tabular-nums;
}

@media (max-width: 640px) {
  .immich-stay {
    grid-template-columns: 1fr 1fr;
  }

  .immich-stay-location {
    text-align: left;
  }
}
</style>
