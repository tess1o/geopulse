<template>
  <div class="tab-section">
    <!-- Upload Progress (shown during file upload) -->
    <Card v-if="isUploading" ref="uploadProgressCard" class="upload-progress-card">
      <template #content>
        <div class="upload-status">
          <div class="upload-header">
            <h3 class="upload-title">{{ t('data.importTab.uploadingFileTitle') }}</h3>
            <Tag :value="t('data.importTab.uploading')" severity="info" icon="pi pi-spin pi-spinner"/>
          </div>

          <div class="upload-details">
            <div class="upload-detail">
              <span class="detail-label">{{ t('data.importTab.fileLabel') }}</span>
              <span class="detail-value">{{ selectedFile?.name || t('data.importTab.unknownFile') }}</span>
            </div>

            <div class="upload-detail" v-if="selectedFile">
              <span class="detail-label">{{ t('data.importTab.sizeLabel') }}</span>
              <span class="detail-value">{{ getFileSizeDisplay(selectedFile.size) }}</span>
            </div>

            <div class="upload-detail">
              <span class="detail-label">{{ t('data.importTab.uploadProgressLabel') }}</span>
              <div class="detail-value">
                <ProgressBar :value="uploadProgress" class="upload-progress-bar"/>
                <div class="progress-info">
                  <span class="progress-text">{{ uploadProgress }}%</span>
                  <span class="progress-phase">{{ getUploadPhaseDescription() }}</span>
                </div>
              </div>
            </div>
          </div>

          <div class="upload-info-message">
            <i class="pi pi-info-circle"></i>
            <span>{{ t('data.importTab.largeFileNote') }}</span>
          </div>
        </div>
      </template>
    </Card>

    <!-- Current Import Job Status -->
    <Card v-if="currentImportJob && !isUploading" ref="jobStatusCard" class="job-status-card">
      <template #content>
        <div class="job-status">
          <div class="job-header">
            <h3 class="job-title">{{ t('data.importTab.currentJobTitle') }}</h3>
            <Tag
                :value="getStatusDisplayInfo(currentImportJob.status).label"
                :severity="getStatusDisplayInfo(currentImportJob.status).severity"
                :icon="getStatusDisplayInfo(currentImportJob.status).icon"
            />
          </div>

          <div class="job-details">
            <div class="job-detail">
              <span class="detail-label">{{ t('data.importTab.fileLabel') }}</span>
              <span class="detail-value">{{ currentImportJob.uploadedFileName }}</span>
            </div>

            <div class="job-detail" v-if="currentImportJob.importedDataTypes">
              <span class="detail-label">{{ t('data.importTab.dataTypesLabel') }}</span>
              <span class="detail-value">
                {{ currentImportJob.importedDataTypes?.map(getDataTypeDisplayName).join(', ') }}
              </span>
            </div>

            <div class="job-detail" v-if="currentImportJob.progress !== undefined">
              <span class="detail-label">{{ t('data.importTab.progressLabel') }}</span>
              <div class="detail-value">
                <ProgressBar :value="currentImportJob.progress" class="job-progress"/>
                <div class="progress-info">
                  <span class="progress-text">{{ currentImportJob.progress }}%</span>
                  <span class="progress-phase">{{ getProgressPhaseDescription(currentImportJob) }}</span>
                </div>
              </div>
            </div>

            <!-- Timeline Generation Progress (Compact Inline Display) -->
            <div v-if="currentImportJob.timelineJobId && currentImportJob.status === 'processing' && currentImportJob.progress >= 70"
                 class="timeline-progress-container">
              <div class="timeline-progress-header">
                <h4 class="timeline-progress-title">{{ t('data.importTab.timelineGenerationTitle') }}</h4>
                <span v-if="showTimelineSubProgress" class="timeline-progress-percentage">
                  {{ timelineJobProgress.progressPercentage }}%
                </span>
              </div>

              <ProgressBar
                  v-if="showTimelineSubProgress"
                  :value="timelineJobProgress.progressPercentage"
                  :showValue="false"
                  class="timeline-progress-bar"
              />

              <div class="timeline-progress-details">
                <div v-if="timelineDisplayStep" class="timeline-current-step">
                  <i
                    :class="isTimelineCompleteForImport ? 'pi pi-check-circle' : 'pi pi-sync pi-spin'"
                    style="font-size: 0.875rem; margin-right: 0.5rem;"
                  ></i>
                  <span>{{ timelineDisplayStep }}</span>
                </div>
                <div v-else class="timeline-current-step">
                  <i class="pi pi-sync pi-spin" style="font-size: 0.875rem; margin-right: 0.5rem;"></i>
                  <span>{{ t('data.importTab.initializingTimeline') }}</span>
                </div>

                <div v-if="timelineKeyMetric" class="timeline-key-metric">
                  <i :class="['pi', timelineKeyMetric.icon]"></i>
                  <span>{{ timelineKeyMetric.text }}</span>
                </div>
              </div>

              <Button
                  :label="t('data.importTab.viewDetailedProgress')"
                  icon="pi pi-external-link"
                  severity="info"
                  outlined
                  size="small"
                  @click="openTimelineJobDetails(currentImportJob.timelineJobId)"
                  class="timeline-details-btn"
              />
            </div>

            <div v-if="currentImportJob.importSummary && currentImportJob.status === 'completed'"
                 class="import-summary">
              <h4 class="summary-title">{{ t('data.importTab.importSummaryTitle') }}</h4>
              <div class="summary-items">
                <div v-if="currentImportJob.importSummary.rawGpsPoints" class="summary-item">
                  <i class="pi pi-map-marker"></i>
                  <span>{{ t('data.importTab.summaryGpsPoints', { count: currentImportJob.importSummary.rawGpsPoints.toLocaleString() }) }}</span>
                </div>
                <div v-if="currentImportJob.importSummary.timelineItems" class="summary-item">
                  <i class="pi pi-clock"></i>
                  <span>{{ t('data.importTab.summaryTimelineItems', { count: currentImportJob.importSummary.timelineItems.toLocaleString() }) }}</span>
                </div>
                <div v-if="currentImportJob.importSummary.favoriteLocations" class="summary-item">
                  <i class="pi pi-heart"></i>
                  <span>{{ t('data.importTab.summaryFavoriteLocations', { count: currentImportJob.importSummary.favoriteLocations.toLocaleString() }) }}</span>
                </div>
                <div v-if="currentImportJob.importSummary.locationSources" class="summary-item">
                  <i class="pi pi-mobile"></i>
                  <span>{{ t('data.importTab.summaryLocationSources', { count: currentImportJob.importSummary.locationSources.toLocaleString() }) }}</span>
                </div>
              </div>
            </div>
          </div>

          <div v-if="coverageUpdateMessage" class="coverage-update-note">
            <i class="pi pi-map" aria-hidden="true"></i>
            <span>{{ coverageUpdateMessage }}</span>
            <router-link to="/app/coverage" class="coverage-update-link">
              {{ t('data.importTab.openCoverage') }}
            </router-link>
          </div>

          <div v-if="currentImportJob.status === 'failed'" class="job-error-box">
            <div class="job-error-header">
              <i class="pi pi-times-circle"></i>
              <span>{{ t('data.importTab.importFailedSummary') }}</span>
            </div>
            <div class="job-error-message">
              {{ formatMessageDescriptor(currentImportJob.error) || t('data.importTab.importFailedUnknown') }}
            </div>
          </div>

          <div v-if="hasActiveImportJob" class="job-running-hint">
            <i class="pi pi-info-circle"></i>
            <span>{{ t('data.importTab.jobRunningHint') }}</span>
          </div>

          <div v-if="currentImportJob.status === 'completed'" class="job-actions">
            <Button
                :label="t('data.importTab.viewTimeline')"
                icon="pi pi-calendar"
                @click="router.push('/app/timeline')"
            />
          </div>
        </div>
      </template>
    </Card>

    <!-- Import Form -->
    <Card class="import-form-card">
      <template #content>
        <div class="import-form">
          <!-- Import Format Selection -->
          <div class="form-section">
            <h3 class="form-section-title">{{ t('data.importTab.formatSectionTitle') }}</h3>
            <div class="format-options">
              <div
                  v-for="format in importFormatOptions"
                  :key="format.value"
                  class="format-option"
                  :class="{ 'selected': importFormat === format.value, 'disabled': isFormLocked }"
              >
                <RadioButton
                    v-model="importFormat"
                    :inputId="`import-${format.value}`"
                    :value="format.value"
                    :disabled="isFormLocked"
                    class="format-radio"
                />
                <label :for="`import-${format.value}`" class="format-info">
                  <div class="format-label">
                    {{ format.label }}
                  </div>
                  <p class="format-description">{{ format.description }}</p>
                </label>
              </div>
            </div>
          </div>

          <ImmichPhotoImport
              v-if="isImmichFormat"
              :read-only="readOnly"
              :locked="isFormLocked"
              @started="onImmichImportStarted"
          />

          <!-- File Upload -->
          <div v-else class="form-section">
            <h3 class="form-section-title">{{ t('data.importTab.selectFileTitle') }}</h3>
            <FileDropZone
                v-model="selectedFile"
                :accept="getCurrentFormatConfig().acceptedFormats"
                :disabled="isFormLocked"
                :prompt-text="t('data.importTab.dropZonePrompt')"
                :hint-text="readOnly ? t('data.importTab.uploadDisabledDemo') : getUploadNote()"
                :remove-label="t('data.importTab.removeFile')"
                @invalid="onInvalidFile"
            />
          </div>

          <!-- CSV Format Documentation (shown when CSV is selected, before file upload) -->
          <div v-if="importFormat === 'csv'" class="csv-format-docs">
            <h4 class="csv-docs-title">{{ t('data.importTab.csvSpecTitle') }}</h4>

            <div class="csv-download-template">
              <Button
                :label="t('data.importTab.downloadCsvTemplate')"
                icon="pi pi-download"
                size="small"
                outlined
                :disabled="readOnly"
                @click="downloadCsvTemplate"
                class="template-button"
              />
            </div>

            <div class="csv-docs-section">
              <h5 class="csv-docs-subtitle">{{ t('data.importTab.requiredFieldsTitle') }}</h5>
              <ul class="csv-field-list">
                <li><strong>timestamp</strong>: {{ t('data.importTab.requiredFields.timestamp') }}</li>
                <li><strong>latitude</strong>: {{ t('data.importTab.requiredFields.latitude') }}</li>
                <li><strong>longitude</strong>: {{ t('data.importTab.requiredFields.longitude') }}</li>
              </ul>
            </div>

            <div class="csv-docs-section">
              <h5 class="csv-docs-subtitle">{{ t('data.importTab.optionalFieldsTitle') }}</h5>
              <ul class="csv-field-list">
                <li><strong>accuracy</strong>: {{ t('data.importTab.optionalFields.accuracy') }}</li>
                <li><strong>velocity</strong>: {{ t('data.importTab.optionalFields.velocity') }}</li>
                <li><strong>altitude</strong>: {{ t('data.importTab.optionalFields.altitude') }}</li>
                <li><strong>battery</strong>: {{ t('data.importTab.optionalFields.battery') }}</li>
                <li><strong>device_id</strong>: {{ t('data.importTab.optionalFields.deviceId') }}</li>
                <li><strong>source_type</strong>: {{ t('data.importTab.optionalFields.sourceType') }}</li>
              </ul>
            </div>

            <div class="csv-docs-section">
              <h5 class="csv-docs-subtitle">{{ t('data.importTab.exampleCsvTitle') }}</h5>
              <pre class="csv-example-code">timestamp,latitude,longitude,accuracy,velocity,altitude,battery,device_id,source_type
2024-01-15T10:30:00Z,37.7749,-122.4194,10.5,5.2,100.0,85.0,device123,CSV
2024-01-15T10:35:00Z,37.7750,-122.4195,8.3,12.8,105.2,84.8,,CSV
2024-01-15T10:40:00Z,37.7751,-122.4196,,15.5,,,device789,GPX</pre>
            </div>

            <div class="csv-docs-section">
              <h5 class="csv-docs-subtitle">{{ t('data.importTab.formatRulesTitle') }}</h5>
              <ul class="csv-field-list">
                <li>{{ t('data.importTab.formatRules.utf8') }}</li>
                <li>{{ t('data.importTab.formatRules.header') }}</li>
                <li>{{ t('data.importTab.formatRules.emptyOptional') }}</li>
                <li>{{ t('data.importTab.formatRules.decimalSeparator') }}</li>
                <li>{{ t('data.importTab.formatRules.timestampsUtc') }}</li>
              </ul>
            </div>
          </div>

          <!-- Import Options -->
          <div v-if="selectedFile" class="form-section">
            <h3 class="form-section-title">{{ t('data.importTab.importOptionsTitle') }}</h3>

            <div class="import-options">
              <div v-if="getCurrentFormatConfig().supportsDataTypeSelection" class="option-group">
                <div class="option-group-header">
                  <label class="option-label">{{ t('data.importTab.dataTypesToImport') }}</label>
                  <Button
                      :label="importOptions.dataTypes.length === availableDataTypes.length ? t('data.importTab.deselectAll') : t('data.importTab.selectAll')"
                      outlined
                      size="small"
                      :disabled="isFormLocked"
                      @click="toggleAllImportDataTypes"
                      class="select-all-button"
                  />
                </div>
                <div class="timeline-info">
                  <i class="pi pi-info-circle"></i>
                  <span><strong>{{ t('data.importTab.timelineDataLabel') }}</strong> {{ t('data.importTab.timelineDataNote') }}</span>
                </div>
                <div class="import-data-types">
                  <div
                      v-for="dataType in availableDataTypes"
                      :key="dataType.key"
                      class="import-data-type"
                      :class="{ 'disabled': isFormLocked }"
                  >
                    <Checkbox
                        v-model="importOptions.dataTypes"
                        :inputId="`import-${dataType.key}`"
                        :value="dataType.key"
                        :disabled="isFormLocked"
                    />
                    <div class="import-type-info">
                      <label :for="`import-${dataType.key}`" class="import-type-label">
                        <i :class="dataType.icon" class="import-type-icon"></i>
                        {{ dataType.label }}
                      </label>
                      <p class="import-type-description">{{ dataType.description }}</p>
                    </div>
                  </div>
                </div>
              </div>

              <div v-if="!getCurrentFormatConfig().supportsDataTypeSelection" class="option-group">
                <div class="format-info">
                  <i class="pi pi-info-circle" style="margin-right: 0.5rem;"></i>
                  <span> {{ getFormatInfoMessage() }}</span>
                </div>
              </div>

              <div class="option-group">
                <div class="checkbox-option">
                  <Checkbox
                      v-model="enableDateFilter"
                      inputId="dateFilter"
                      :binary="true"
                      :disabled="isFormLocked"
                  />
                  <label for="dateFilter" class="option-label">
                    {{ t('data.importTab.importOnlyWithinRange') }}
                  </label>
                </div>
              </div>

              <div class="option-group">
                <div class="checkbox-option">
                  <Checkbox
                      v-model="clearDataBeforeImport"
                      inputId="clearDataBeforeImport"
                      :binary="true"
                      :disabled="isFormLocked"
                  />
                  <label for="clearDataBeforeImport" class="option-label">
                    {{ t('data.importTab.replaceExistingData') }}
                  </label>
                </div>
                <div class="option-description">
                  <i class="pi pi-info-circle" style="margin-right: 0.5rem; color: var(--p-primary-500);"></i>
                  {{ t('data.importTab.replaceExistingDataDescription') }}
                </div>
                <div v-if="clearDataBeforeImport" class="warning-message">
                  <i class="pi pi-exclamation-triangle" style="margin-right: 0.5rem;"></i>
                  <strong>{{ t('data.importTab.replaceWarningLabel') }}</strong> {{ t('data.importTab.replaceWarningText') }}
                </div>
              </div>

              <div v-if="enableDateFilter" class="date-filter-controls">
                <div class="date-control">
                  <label for="importStartDate" class="date-label">{{ t('data.importTab.startDateLabel') }}</label>
                  <DatePicker
                      id="importStartDate"
                      v-model="importStartDate"
                      :dateFormat="timezone.getPrimeVueDatePickerFormat()"
                      :placeholder="t('data.importTab.startDatePlaceholder')"
                      showIcon
                      :disabled="isFormLocked"
                      class="date-picker"
                  />
                </div>
                <div class="date-control">
                  <label for="importEndDate" class="date-label">{{ t('data.importTab.endDateLabel') }}</label>
                  <DatePicker
                      id="importEndDate"
                      v-model="importEndDate"
                      :dateFormat="timezone.getPrimeVueDatePickerFormat()"
                      :placeholder="t('data.importTab.endDatePlaceholder')"
                      showIcon
                      :disabled="isFormLocked"
                      class="date-picker"
                  />
                </div>
              </div>
            </div>
          </div>

          <!-- Import Actions -->
          <div v-if="!isImmichFormat" class="form-actions">
            <Button
                :label="t('data.importTab.startImport')"
                icon="pi pi-upload"
                @click="startImport"
                :loading="isImporting || hasActiveImportJob"
                :disabled="!canStartImport"
                class="import-button"
            />
            <div class="import-info">
              <small v-if="readOnly" class="demo-disabled-note">
                {{ t('data.importTab.demoDisabledNote') }}
              </small>
              <small class="import-note">
                {{ t('data.importTab.importDurationNote') }}
              </small>
            </div>
          </div>
        </div>
      </template>
    </Card>

    <!-- Import History (hidden for now) -->
    <Card class="import-history-card" style="display: none;">
      <template #content>
        <div class="import-history">
          <div class="history-header">
            <h3 class="history-title">{{ t('data.importTab.importHistoryTitle') }}</h3>
            <Button
                :label="t('data.importTab.refresh')"
                icon="pi pi-refresh"
                outlined
                size="small"
                @click="refreshImportJobs"
            />
          </div>

          <div v-if="importJobs.length === 0" class="empty-state">
            <i class="pi pi-file-import empty-icon"></i>
            <p class="empty-text">{{ t('data.importTab.noImportJobs') }}</p>
          </div>

          <div v-else class="import-list">
            <div
                v-for="job in importJobs"
                :key="job.importJobId"
                class="import-item"
            >
              <div class="import-item-info">
                <div class="import-item-header">
                  <span class="import-item-date">
                    {{ formatDate(job.createdAt) }}
                  </span>
                  <Tag
                      :value="getStatusDisplayInfo(job.status).label"
                      :severity="getStatusDisplayInfo(job.status).severity"
                      size="small"
                  />
                </div>
                <div class="import-item-details">
                  <span class="import-detail">{{ job.uploadedFileName }}</span>
                  <span v-if="job.fileSizeBytes" class="import-size">
                    {{ getFileSizeDisplay(job.fileSizeBytes) }}
                  </span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </template>
    </Card>
  </div>

  <!-- Toast -->
  <Toast/>
</template>

<script setup>
import {ref, computed, nextTick, watch, onMounted, onUnmounted} from 'vue'
import {useI18n} from 'vue-i18n'
import {storeToRefs} from 'pinia'
import {useRouter} from 'vue-router'
import {useToast} from 'primevue/usetoast'
import {useTimezone} from '@/composables/useTimezone'
import {useExportImportStore} from '@/stores/exportImport'
import {useTimelineJobProgress} from '@/composables/useTimelineJobProgress'
import {showDemoModeToast} from '@/utils/demoMode'
import {formatApiErrorDetail, normalizeApiError} from '@/utils/apiErrorDetail'
import {formatMessageDescriptor} from '@/utils/messageDescriptor'
import FileDropZone from '@/components/ui/forms/FileDropZone.vue'
import ImmichPhotoImport from '@/components/data-export-import/ImmichPhotoImport.vue'

const { t } = useI18n()
const router = useRouter()
const timezone = useTimezone()
const toast = useToast()
const exportImportStore = useExportImportStore()

const props = defineProps({
  readOnly: {
    type: Boolean,
    default: false
  }
})

// Timeline job progress tracking
const {jobProgress: timelineJobProgress, startPolling: startTimelinePolling, stopPolling: stopTimelinePolling} = useTimelineJobProgress()

// Import polling canceller
let importPollCanceller = null

const startImportStatusPolling = (importJobId) => {
  if (!importJobId) {
    return
  }

  if (importPollCanceller) {
    importPollCanceller.cancel()
  }
  importPollCanceller = exportImportStore.pollJobStatus(importJobId, false)
}

// Store refs
const {
  importJobs,
  currentImportJob,
  isImporting,
  hasActiveImportJob,
  uploadProgress,
  isUploading
} = storeToRefs(exportImportStore)

const uploadProgressCard = ref(null)
const jobStatusCard = ref(null)

const scrollToCard = async (cardRef) => {
  await nextTick()
  cardRef.value?.$el?.scrollIntoView?.({behavior: 'smooth', block: 'start'})
}

// State
const importFormat = ref('geopulse')
const selectedFile = ref(null)
const enableDateFilter = ref(false)
const clearDataBeforeImport = ref(false)
const importStartDate = ref(null)
const importEndDate = ref(null)
const importOptions = ref({
  dataTypes: [
    'rawgps',
    'favorites',
    'reversegeocodinglocation',
    'locationsources',
    'userinfo',
    'timelinelabels',
    'timelineedits',
    'tripworkspace',
    'notificationtemplates',
    'geofencing',
    'notes',
    'weathersamples',
    'mapmatching'
  ]
})

// Data types configuration
const availableDataTypes = computed(() => [
  { key: 'rawgps', label: t('data.dataTypes.rawgps.label'), description: t('data.dataTypes.rawgps.description'), icon: 'pi pi-map-marker' },
  { key: 'favorites', label: t('data.dataTypes.favorites.label'), description: t('data.dataTypes.favorites.description'), icon: 'pi pi-heart' },
  { key: 'reversegeocodinglocation', label: t('data.dataTypes.reversegeocodinglocation.label'), description: t('data.dataTypes.reversegeocodinglocation.description'), icon: 'pi pi-map' },
  { key: 'locationsources', label: t('data.dataTypes.locationsources.label'), description: t('data.dataTypes.locationsources.description'), icon: 'pi pi-mobile' },
  { key: 'userinfo', label: t('data.dataTypes.userinfo.label'), description: t('data.dataTypes.userinfo.description'), icon: 'pi pi-user' },
  { key: 'timelinelabels', label: t('data.dataTypes.timelinelabels.label'), description: t('data.dataTypes.timelinelabels.description'), icon: 'pi pi-tags' },
  { key: 'timelineedits', label: t('data.dataTypes.timelineedits.label'), description: t('data.dataTypes.timelineedits.description'), icon: 'pi pi-pencil' },
  { key: 'tripworkspace', label: t('data.dataTypes.tripworkspace.label'), description: t('data.dataTypes.tripworkspace.description'), icon: 'pi pi-briefcase' },
  { key: 'notificationtemplates', label: t('data.dataTypes.notificationtemplates.label'), description: t('data.dataTypes.notificationtemplates.description'), icon: 'pi pi-bell' },
  { key: 'geofencing', label: t('data.dataTypes.geofencing.label'), description: t('data.dataTypes.geofencing.description'), icon: 'pi pi-map-marker' },
  { key: 'notes', label: t('data.dataTypes.notes.label'), description: t('data.dataTypes.notes.description'), icon: 'pi pi-file-edit' },
  { key: 'weathersamples', label: t('data.dataTypes.weathersamples.label'), description: t('data.dataTypes.weathersamples.description'), icon: 'pi pi-cloud' },
  { key: 'mapmatching', label: t('data.dataTypes.mapmatching.label'), description: t('data.dataTypes.mapmatchingImportDescription'), icon: 'pi pi-directions' }
])

// Import format options - extensible for future formats
const importFormatOptions = computed(() => [
  {
    label: t('data.importTab.formats.geopulse.label'),
    value: 'geopulse',
    description: t('data.importTab.formats.geopulse.description'),
    fileExtensions: ['.zip'],
    acceptedFormats: '.zip',
    uploadFunction: 'uploadImportFile',
    supportsDataTypeSelection: true
  },
  {
    label: t('data.importTab.formats.owntracks.label'),
    value: 'owntracks',
    description: t('data.importTab.formats.owntracks.description'),
    fileExtensions: ['.json'],
    acceptedFormats: '.json',
    uploadFunction: 'uploadOwnTracksImportFile',
    supportsDataTypeSelection: false
  },
  {
    label: t('data.importTab.formats.googleTimeline.label'),
    value: 'google-timeline',
    description: t('data.importTab.formats.googleTimeline.description'),
    fileExtensions: ['.json'],
    acceptedFormats: '.json',
    uploadFunction: 'uploadGoogleTimelineImportFile',
    supportsDataTypeSelection: false
  },
  {
    label: t('data.importTab.formats.gpx.label'),
    value: 'gpx',
    description: t('data.importTab.formats.gpx.description'),
    fileExtensions: ['.gpx', '.zip'],
    acceptedFormats: '.gpx,.zip',
    uploadFunction: 'uploadGpxImportFile',
    supportsDataTypeSelection: false
  },
  {
    label: t('data.importTab.formats.geojson.label'),
    value: 'geojson',
    description: t('data.importTab.formats.geojson.description'),
    fileExtensions: ['.json', '.geojson'],
    acceptedFormats: '.json,.geojson',
    uploadFunction: 'uploadGeoJsonImportFile',
    supportsDataTypeSelection: false
  },
  {
    label: t('data.importTab.formats.csv.label'),
    value: 'csv',
    description: t('data.importTab.formats.csv.description'),
    fileExtensions: ['.csv'],
    acceptedFormats: '.csv',
    uploadFunction: 'uploadCsvImportFile',
    supportsDataTypeSelection: false
  },
  {
    label: t('data.importTab.formats.immich.label'),
    value: 'immich',
    description: t('data.importTab.formats.immich.description'),
    fileExtensions: [],
    acceptedFormats: '',
    supportsDataTypeSelection: false
  }
])

// Computed
const isImmichFormat = computed(() => importFormat.value === 'immich')
const isFormLocked = computed(() => props.readOnly || isUploading.value || hasActiveImportJob.value)

const canStartImport = computed(() => {
  if (isFormLocked.value) {
    return false
  }

  const hasValidFile = selectedFile.value
  const hasValidDateFilter = !enableDateFilter.value || (importStartDate.value && importEndDate.value)
  const formatConfig = getCurrentFormatConfig()

  // For formats that don't support data type selection, only check file and date filter
  if (!formatConfig.supportsDataTypeSelection) {
    return hasValidFile && hasValidDateFilter
  }

  // For formats that support data type selection, we need at least one data type selected
  return hasValidFile && importOptions.value.dataTypes.length > 0 && hasValidDateFilter
})

// Methods
const onInvalidFile = (file) => {
  toast.add({
    severity: 'error',
    summary: t('data.importTab.invalidFileSummary'),
    detail: t('data.importTab.invalidFileDetail', {
      name: file.name,
      label: getCurrentFormatConfig().label,
      extensions: getCurrentFormatConfig().fileExtensions.join(', ')
    }),
    life: 5000
  })
}

const fileMatchesFormat = (file, formatConfig) => {
  const name = file.name.toLowerCase()
  return formatConfig.fileExtensions.some(ext => name.endsWith(ext))
}

// A file picked for one format is usually not valid for another (e.g. .csv after switching to GPX).
watch(importFormat, () => {
  if (selectedFile.value && !fileMatchesFormat(selectedFile.value, getCurrentFormatConfig())) {
    selectedFile.value = null
  }
})

const startImport = async () => {
  if (props.readOnly) {
    showDemoDisabledToast()
    return
  }

  try {
    const options = {importFormat: importFormat.value}
    const formatConfig = getCurrentFormatConfig()

    // Only add data type options for formats that support it
    if (formatConfig.supportsDataTypeSelection) {
      options.dataTypes = importOptions.value.dataTypes
    }

    if (enableDateFilter.value && importStartDate.value && importEndDate.value) {
      options.startTime = importStartDate.value.toISOString()
      options.endTime = importEndDate.value.toISOString()
    }

    // Add clear data before import option
    options.clearDataBeforeImport = clearDataBeforeImport.value

    // Use the appropriate upload function based on format configuration
    const uploadFunction = exportImportStore[formatConfig.uploadFunction]
    if (!uploadFunction) {
      throw new Error(`Upload function '${formatConfig.uploadFunction}' not found`)
    }

    scrollToCard(uploadProgressCard)
    await uploadFunction(selectedFile.value, options)

    toast.add({
      severity: 'success',
      summary: t('data.importTab.importStartedSummary'),
      detail: t('data.importTab.importStartedDetail'),
      life: 5000
    })

    // Clear the file selection
    selectedFile.value = null

    // Start polling for status updates
    if (currentImportJob.value) {
      startImportStatusPolling(currentImportJob.value.importJobId)
      scrollToCard(jobStatusCard)
    }
  } catch (error) {
    console.error('Import error:', error)

    const problem = normalizeApiError(error, t('data.importTab.importFailedFallback'))
    const errorMessage = formatApiErrorDetail(problem)

    if (problem.code === 'IMPORT_ACTIVE_JOB_CONFLICT') {
      toast.add({
        severity: 'warn',
        summary: t('data.importTab.importInProgressSummary'),
        detail: errorMessage,
        life: 5000
      })
    } else {
      toast.add({
        severity: 'error',
        summary: t('data.importTab.importFailedSummary'),
        detail: errorMessage,
        life: 5000
      })
    }
  }
}

// Immich imports read photos from the server instead of an uploaded file; progress shows like any other import
const onImmichImportStarted = (job) => {
  startImportStatusPolling(job.importJobId)
  scrollToCard(jobStatusCard)
}

const refreshImportJobs = async () => {
  try {
    await exportImportStore.fetchImportJobs()
  } catch (error) {
    console.error('Error refreshing import jobs:', error)
    toast.add({
      severity: 'error',
      summary: t('data.importTab.refreshFailedSummary'),
      detail: t('data.importTab.refreshFailedFallback'),
      life: 5000
    })
  }
}

const formatDate = (dateString) => {
  return `${timezone.formatDateDisplay(dateString)} ${timezone.formatTime(dateString, { withSeconds: true })}`
}

const downloadCsvTemplate = async () => {
  if (props.readOnly) {
    showDemoDisabledToast()
    return
  }

  try {
    await exportImportStore.downloadCsvTemplate()
    toast.add({
      severity: 'success',
      summary: t('data.importTab.templateDownloadedSummary'),
      detail: t('data.importTab.templateDownloadedDetail'),
      life: 3000
    })
  } catch (error) {
    console.error('Error downloading CSV template:', error)
    toast.add({
      severity: 'error',
      summary: t('data.importTab.templateDownloadFailedSummary'),
      detail: t('data.importTab.templateDownloadFailedFallback'),
      life: 3000
    })
  }
}

// Store utility methods
const {getDataTypeDisplayName, getFileSizeDisplay, getStatusDisplayInfo} = exportImportStore

// Toggle all import data types
const toggleAllImportDataTypes = () => {
  if (props.readOnly) {
    return
  }

  if (importOptions.value.dataTypes.length === availableDataTypes.value.length) {
    // Deselect all
    importOptions.value.dataTypes = []
  } else {
    // Select all
    importOptions.value.dataTypes = availableDataTypes.value.map(dt => dt.key)
  }
}

const showDemoDisabledToast = () => {
  showDemoModeToast(toast, t('data.importTab.demoToast'))
}

// Helper methods to get current format configuration
const getCurrentFormatConfig = () => {
  return importFormatOptions.value.find(option => option.value === importFormat.value) || importFormatOptions.value[0]
}

const getUploadNote = () => {
  const config = getCurrentFormatConfig()
  const extensions = config.fileExtensions.join(', ')
  return t('data.importTab.onlyFormatFilesSupported', { label: config.label, extensions })
}

const getFormatInfoMessage = () => {
  const messages = {
    'owntracks': t('data.importTab.formatInfoMessages.owntracks'),
    'google-timeline': t('data.importTab.formatInfoMessages.googleTimeline'),
    'gpx': t('data.importTab.formatInfoMessages.gpx'),
    'geojson': t('data.importTab.formatInfoMessages.geojson'),
    'csv': t('data.importTab.formatInfoMessages.csv')
  }
  return messages[importFormat.value] || t('data.importTab.formatInfoMessages.fallback', { label: getCurrentFormatConfig().label })
}

const getUploadPhaseDescription = () => {
  const progress = uploadProgress.value || 0

  if (progress < 10) {
    return t('data.importTab.uploadPhase.starting')
  } else if (progress < 50) {
    return t('data.importTab.uploadPhase.uploading')
  } else if (progress < 90) {
    return t('data.importTab.uploadPhase.inProgress')
  } else if (progress < 100) {
    return t('data.importTab.uploadPhase.finalizing')
  } else {
    return t('data.importTab.uploadPhase.processing')
  }
}

const getProgressPhaseDescription = (job) => {
  if (!job || job.status === 'completed') return ''

  // Use backend-provided progress message if available
  if (job.progressMessage) {
    return formatMessageDescriptor(job.progressMessage)
  }

  // Fallback to client-side logic for backwards compatibility
  const progress = job.progress || 0

  if (job.status === 'validating') {
    return t('data.importTab.progressPhase.validating')
  }

  if (job.status === 'processing') {
    if (progress < 25) {
      return t('data.importTab.progressPhase.parsing')
    } else if (progress < 95) {
      return clearDataBeforeImport.value
        ? t('data.importTab.progressPhase.importingBulk')
        : t('data.importTab.progressPhase.importingMerge')
    } else {
      return t('data.importTab.progressPhase.generatingTimeline')
    }
  }

  return job.status
}

const openTimelineJobDetails = (timelineJobId) => {
  if (timelineJobId) {
    // Open in new tab
    const url = router.resolve(`/app/timeline/jobs/${timelineJobId}`).href
    window.open(url, '_blank')
  }
}

// Extract timeline job ID as computed to avoid watch triggering on every poll update
const currentTimelineJobId = computed(() => currentImportJob.value?.timelineJobId)
const currentImportStatus = computed(() => currentImportJob.value?.status)
const showTimelineSubProgress = computed(() =>
  Boolean(timelineJobProgress.value && timelineJobProgress.value.status !== 'COMPLETED')
)
const isTimelineCompleteForImport = computed(() => timelineJobProgress.value?.status === 'COMPLETED')
const timelineDisplayStep = computed(() => formatMessageDescriptor(timelineJobProgress.value?.currentStep) || '')
// Coverage is updated in the background after an import changed GPS points, also when a later step failed; the
// import does not wait for it.
const coverageUpdateMessage = computed(() => {
  const status = currentImportJob.value?.status
  const update = status === 'completed' || status === 'failed' ? currentImportJob.value?.coverageUpdate : null
  if (update === 'updating') {
    return status === 'failed'
      ? t('data.importTab.coverageUpdatingAfterFailure')
      : t('data.importTab.coverageUpdating')
  }
  if (update === 'off') return t('data.importTab.coverageOff')
  return ''
})

// Watch for timeline job ID changes to start/stop polling
watch(currentTimelineJobId, (newTimelineJobId, oldTimelineJobId) => {
  if (newTimelineJobId && newTimelineJobId !== oldTimelineJobId && currentImportStatus.value === 'processing') {
    if (oldTimelineJobId) {
      stopTimelinePolling()
    }
    startTimelinePolling(newTimelineJobId)
  } else if (!newTimelineJobId && oldTimelineJobId) {
    // Stop polling if timeline job ID is removed
    stopTimelinePolling()
  }
}, { immediate: true })

// Stop polling when import completes
watch(() => currentImportJob.value?.status, (newStatus) => {
  if (newStatus === 'completed' || newStatus === 'failed') {
    stopTimelinePolling()
  }
})

// Cleanup on unmount
onUnmounted(() => {
  window.removeEventListener('beforeunload', warnBeforeUnloadDuringUpload)

  // Cancel import polling
  if (importPollCanceller) {
    importPollCanceller.cancel()
    importPollCanceller = null
  }

  // Stop timeline polling
  stopTimelinePolling()
})

// Computed property for timeline progress key metric
const timelineKeyMetric = computed(() => {
  if (!timelineJobProgress.value?.details) return null

  const details = timelineJobProgress.value.details

  // GPS loading phase
  if (details.gpsPointsLoaded !== undefined && details.totalGpsPoints) {
    return {
      icon: 'pi-map-marker',
      text: t('data.importTab.gpsPointsLoaded', {
        loaded: details.gpsPointsLoaded.toLocaleString(),
        total: details.totalGpsPoints.toLocaleString()
      })
    }
  }

  // Geocoding phase
  if (details.totalLocations !== undefined) {
    const resolved = details.totalResolved || 0
    const pending = details.externalPending || 0
    const pendingText = pending > 0 ? t('data.importTab.pendingSuffix', { count: pending }) : ''
    return {
      icon: 'pi-globe',
      text: t('data.importTab.locationsGeocoded', { resolved, total: details.totalLocations, pending: pendingText })
    }
  }

  return null
})

// Completion is announced by the IMPORT_COMPLETED in-app notification.

// Reloading or closing the page aborts an upload in flight (processing after it is server-side).
const warnBeforeUnloadDuringUpload = (event) => {
  if (!isUploading.value) {
    return
  }
  event.preventDefault()
  event.returnValue = ''
}

// On component mount, fetch import jobs and resume polling if there's an active job
onMounted(async () => {
  window.addEventListener('beforeunload', warnBeforeUnloadDuringUpload)
  try {
    await exportImportStore.fetchImportJobs()

    // Find the most recent active import job and set it as current
    const activeJob = importJobs.value.find(job =>
        ['processing', 'validating'].includes(job.status)
    )

    if (activeJob) {
      console.log('Found active import job on mount:', activeJob.importJobId)
      exportImportStore.setCurrentImportJob(activeJob)
      startImportStatusPolling(activeJob.importJobId)
    } else if (currentImportJob.value && ['processing', 'validating'].includes(currentImportJob.value.status)) {
      // Fallback: if currentImportJob is set but not in the jobs list, poll it anyway
      console.log('Resuming polling for current import job:', currentImportJob.value.importJobId)
      startImportStatusPolling(currentImportJob.value.importJobId)
    }
  } catch (error) {
    console.error('Failed to fetch import jobs on mount:', error)
  }
})
</script>

<style scoped>
/* Import-specific styles - shared styles are in DataExportImportPage.vue */
.import-form-card,
.import-history-card,
.upload-progress-card {
  margin-bottom: 2rem;
}

.demo-disabled-note {
  display: block;
  margin-bottom: 0.25rem;
}

.format-option.disabled,
.import-data-type.disabled {
  cursor: not-allowed;
  opacity: 0.72;
}

.format-option.disabled:hover,
.import-data-type.disabled:hover {
  border-color: var(--gp-border);
  background: var(--gp-surface-muted);
}

/* Upload Progress */
.upload-status {
  display: flex;
  flex-direction: column;
  gap: 1.5rem;
}

.upload-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.upload-title {
  font-size: 1.25rem;
  font-weight: 600;
  color: var(--gp-text-primary);
  margin: 0;
}

.upload-details {
  display: flex;
  flex-direction: column;
  gap: 1rem;
}

.upload-detail {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.upload-progress-bar {
  margin-top: 0.5rem;
}

.upload-info-message {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.75rem;
  background: var(--gp-surface-muted);
  border-radius: var(--gp-radius-medium);
  color: var(--gp-text-secondary);
  font-size: 0.9rem;
}

.upload-info-message i {
  color: var(--p-primary-500);
}

/* Import Options */
.import-options {
  display: flex;
  flex-direction: column;
  gap: 1.5rem;
}

.import-data-types {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
  gap: 1rem;
  margin-left: 0;
  margin-top: 0.5rem;
}

.import-data-type {
  display: flex;
  align-items: flex-start;
  gap: 0.75rem;
  padding: 1rem;
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-medium);
  background: var(--gp-surface-muted);
  transition: all 0.2s ease;
}

.import-data-type:hover {
  border-color: var(--gp-primary);
  background: var(--gp-surface-hover);
}

.import-type-info {
  flex: 1;
}

.import-type-label {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  font-weight: 600;
  color: var(--gp-text-primary);
  margin-bottom: 0.25rem;
  cursor: pointer;
}

.import-type-icon {
  color: var(--gp-primary);
}

.import-type-description {
  font-size: 0.9rem;
  color: var(--gp-text-secondary);
  margin: 0;
  line-height: 1.4;
}

.date-filter-controls {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 1rem;
  margin-left: 0;
  margin-top: 0.75rem;
}

.warning-message {
  background-color: #fff3cd;
  border: 1px solid #ffeaa7;
  border-radius: 6px;
  color: #856404;
  font-size: 0.9rem;
  display: flex;
  align-items: center;
}

/* Import Summary */
.import-summary {
  margin-top: 1rem;
  padding: 1rem;
  background: var(--gp-surface-muted);
  border-radius: var(--gp-radius-medium);
}

.summary-title {
  font-size: 1rem;
  font-weight: 600;
  color: var(--gp-text-primary);
  margin: 0 0 0.75rem 0;
}

.summary-items {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.summary-item {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  color: var(--gp-text-primary);
}

.summary-item i {
  color: var(--gp-primary);
  width: 1rem;
}

/* Timeline Progress (Compact Inline) */
.timeline-progress-container {
  margin-top: 1rem;
  padding: 1rem;
  background: var(--gp-surface-muted);
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-medium);
  display: flex;
  flex-direction: column;
  gap: 0.75rem;
}

.timeline-progress-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.timeline-progress-title {
  font-size: 0.95rem;
  font-weight: 600;
  color: var(--gp-text-primary);
  margin: 0;
}

.timeline-progress-percentage {
  font-size: 0.95rem;
  font-weight: 600;
  color: var(--gp-primary);
}

.timeline-progress-bar {
  margin: 0.25rem 0;
}

.timeline-progress-details {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.timeline-current-step {
  display: flex;
  align-items: center;
  font-size: 0.9rem;
  color: var(--gp-text-primary);
  font-weight: 500;
}

.timeline-key-metric {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  font-size: 0.875rem;
  color: var(--gp-text-secondary);
  padding-left: 1.375rem; /* Align with step text (icon width + gap) */
}

.timeline-key-metric i {
  color: var(--gp-primary);
  font-size: 0.875rem;
  flex-shrink: 0;
}

.timeline-details-btn {
  align-self: flex-start;
  margin-top: 0.25rem;
}

/* Import History */
.import-history {
  display: flex;
  flex-direction: column;
  gap: 1.5rem;
}

.import-list {
  display: flex;
  flex-direction: column;
  gap: 1rem;
}

.import-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 1rem;
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-medium);
  background: var(--gp-surface-muted);
}

.import-item-info {
  flex: 1;
}

.import-item-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 0.5rem;
}

.import-item-date {
  font-weight: 500;
  color: var(--gp-text-primary);
}

.import-item-details {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.import-detail {
  color: var(--gp-text-secondary);
  font-size: 0.9rem;
}

.import-size {
  color: var(--gp-text-muted);
  font-size: 0.8rem;
  font-weight: 500;
}

/* Responsive Design */
@media (max-width: 768px) {
  .import-data-types {
    grid-template-columns: 1fr;
    margin-left: 0;
  }

  .import-item {
    flex-direction: column;
    align-items: stretch;
    gap: 1rem;
  }
}

@media (max-width: 480px) {
  .date-filter-controls {
    margin-left: 0;
  }

  .import-item-header {
    flex-direction: column;
    align-items: flex-start;
    gap: 0.5rem;
  }

  .import-item-details {
    flex-direction: column;
    align-items: flex-start;
    gap: 0.25rem;
  }
}

/* CSV Format Documentation Styles */
.csv-format-docs {
  margin-top: 1.5rem;
  padding: 1.5rem;
  background: var(--gp-surface-ground);
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-medium);
}

.csv-docs-title {
  font-size: 1rem;
  font-weight: 600;
  color: var(--gp-text-primary);
  margin: 0 0 1rem 0;
}

.csv-download-template {
  margin-bottom: 1.5rem;
}

.template-button {
  width: 100%;
  max-width: 250px;
}

.csv-docs-section {
  margin-bottom: 1.5rem;
}

.csv-docs-section:last-child {
  margin-bottom: 0;
}

.csv-docs-subtitle {
  font-size: 0.9rem;
  font-weight: 600;
  color: var(--gp-text-primary);
  margin: 0 0 0.75rem 0;
}

.csv-field-list {
  list-style: none;
  padding: 0;
  margin: 0;
}

.csv-field-list li {
  padding: 0.5rem 0;
  color: var(--gp-text-secondary);
  font-size: 0.875rem;
  line-height: 1.5;
}

.csv-field-list li strong {
  color: var(--gp-text-primary);
  font-family: var(--gp-font-mono);
  font-size: 0.9em;
}

.csv-example-code {
  background: var(--gp-surface-card);
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-small);
  padding: 1rem;
  font-family: var(--gp-font-mono);
  font-size: 0.8rem;
  line-height: 1.5;
  color: var(--gp-text-primary);
  overflow-x: auto;
  margin: 0;
}

/* Dark Mode */

@media (max-width: 768px) {
  .csv-format-docs {
    padding: 1rem;
  }

  .template-button {
    width: 100%;
    max-width: none;
  }

  .csv-example-code {
    font-size: 0.7rem;
  }
}
</style>
