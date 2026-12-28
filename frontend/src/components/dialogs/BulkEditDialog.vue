<template>
  <Dialog
      :visible="visible"
      :header="t('miscDialogs.bulkEdit.header', { count: selectedItems.length, itemType: itemTypeName })"
      :modal="true"
      :closable="!saving"
      @update:visible="handleClose"
      class="bulk-edit-dialog gp-dialog-md"
  >
    <div class="dialog-content">
      <!-- Selected Items Summary -->
      <div class="summary-section">
        <i class="pi pi-info-circle"></i>
        <span>{{ t('miscDialogs.bulkEdit.editingPrefix') }} <strong>{{selectedItems.length}}</strong> {{itemTypeName.toLowerCase()}}{{selectedItems.length !== 1 ? 's' : ''}}</span>
      </div>

      <!-- Field Selections -->
      <div class="field-section">
        <h4>{{ t('miscDialogs.bulkEdit.fieldsHeading') }}</h4>

        <!-- City Field -->
        <div class="field-group">
          <div class="field-header">
            <Checkbox
                v-model="updateCity"
                :binary="true"
                inputId="updateCity"
            />
            <label for="updateCity" class="field-label">{{ t('miscDialogs.bulkEdit.updateCity') }}</label>
          </div>
          <AutoComplete
              v-model="cityValue"
              :suggestions="citySuggestions"
              @complete="searchCities"
              :disabled="!updateCity"
              :placeholder="t('miscDialogs.bulkEdit.cityPlaceholder')"
              class="field-input"
              :class="{ 'p-invalid': updateCity && !cityValue }"
          />
          <small v-if="updateCity && !cityValue" class="p-error">{{ t('miscDialogs.bulkEdit.cityRequired') }}</small>
        </div>

        <!-- Country Field -->
        <div class="field-group">
          <div class="field-header">
            <Checkbox
                v-model="updateCountry"
                :binary="true"
                inputId="updateCountry"
            />
            <label for="updateCountry" class="field-label">{{ t('miscDialogs.bulkEdit.updateCountry') }}</label>
          </div>
          <AutoComplete
              v-model="countryValue"
              :suggestions="countrySuggestions"
              @complete="searchCountries"
              :disabled="!updateCountry"
              :placeholder="t('miscDialogs.bulkEdit.countryPlaceholder')"
              class="field-input"
              :class="{ 'p-invalid': updateCountry && !countryValue }"
          />
          <small v-if="updateCountry && !countryValue" class="p-error">{{ t('miscDialogs.bulkEdit.countryRequired') }}</small>
        </div>
      </div>

      <!-- Validation Message -->
      <Message v-if="!updateCity && !updateCountry" severity="warn" :closable="false">
        {{ t('miscDialogs.bulkEdit.selectAtLeastOneField') }}
      </Message>

      <!-- Typo Warning Dialog -->
      <Dialog
          v-model:visible="showTypoWarning"
          :header="t('miscDialogs.bulkEdit.typoWarning.header')"
          :modal="true"
          class="typo-warning-dialog gp-dialog-sm"
      >
        <div class="typo-content">
          <i class="pi pi-exclamation-triangle warning-icon"></i>
          <p>{{ t('miscDialogs.bulkEdit.typoWarning.notFoundMessage') }}</p>
          <ul class="typo-list">
            <li v-for="warning in typoWarnings" :key="warning.field">
              <strong>{{ t(`miscDialogs.bulkEdit.fields.${warning.field}`) }}:</strong> "{{warning.value}}"
              <div v-if="warning.suggestions.length > 0" class="suggestions">
                {{ t('miscDialogs.bulkEdit.typoWarning.didYouMean') }}
                <a v-for="(suggestion, index) in warning.suggestions"
                   :key="index"
                   @click="applySuggestion(warning.field, suggestion)"
                   class="suggestion-link">
                  {{suggestion}}
                </a>
              </div>
            </li>
          </ul>
          <p>{{ t('miscDialogs.bulkEdit.typoWarning.continuePrompt') }}</p>
        </div>
        <template #footer>
          <Button :label="t('common.cancel')" severity="secondary" @click="showTypoWarning = false" text />
          <Button :label="t('miscDialogs.bulkEdit.typoWarning.continueAnyway')" severity="warning" @click="proceedWithUpdate" />
        </template>
      </Dialog>
    </div>

    <template #footer>
      <Button :label="t(bulkUpdateMethod === 'queueBulkUpdate' ? 'favoriteHistory.ux.cancelEdit' : 'common.cancel')" severity="secondary" @click="handleClose" :disabled="saving" text />
      <Button
          :label="saving ? t('miscDialogs.bulkEdit.updating') : bulkUpdateMethod === 'queueBulkUpdate' ? t('favoriteHistory.dialog.queue') : t('miscDialogs.bulkEdit.updateButton', { count: selectedItems.length })"
          severity="primary"
          @click="handleSave"
          :disabled="!isFormValid || saving"
          :loading="saving"
      />
    </template>
  </Dialog>
</template>

<script setup>
import {ref, computed, watch, onMounted} from 'vue'
import { useConfirm } from 'primevue/useconfirm'
import { useI18n } from 'vue-i18n'
import {useToast} from 'primevue/usetoast'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import Checkbox from 'primevue/checkbox'
import AutoComplete from 'primevue/autocomplete'
import Message from 'primevue/message'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'

const { t } = useI18n()

const props = defineProps({
  visible: Boolean,
  selectedItems: {
    type: Array,
    default: () => []
  },
  itemTypeName: {
    type: String,
    required: true // e.g., "Favorites" or "Geocoding Results"
  },
  store: {
    type: Object,
    required: true // The Pinia store instance (favoritesStore or geocodingStore)
  },
  bulkUpdateMethod: {
    type: String,
    required: true // Name of the method to call (e.g., 'bulkUpdateFavorites' or 'bulkUpdateGeocoding')
  },
  distinctValuesMethod: {
    type: String,
    required: true // Name of the method to call (e.g., 'fetchDistinctValues')
  },
  idField: {
    type: String,
    default: 'id' // Field name for the ID (usually 'id')
  }
})

const emit = defineEmits(['close', 'save'])

const toast = useToast()
const confirm = useConfirm()

// Form state
const updateCity = ref(false)
const updateCountry = ref(false)
const cityValue = ref('')
const countryValue = ref('')
const saving = ref(false)

// Autocomplete state
const citySuggestions = ref([])
const countrySuggestions = ref([])
const existingCities = ref([])
const existingCountries = ref([])

// Typo warning state
const showTypoWarning = ref(false)
const typoWarnings = ref([])

// Computed
const isFormValid = computed(() => {
  if (!updateCity.value && !updateCountry.value) return false
  if (updateCity.value && !cityValue.value?.trim()) return false
  if (updateCountry.value && !countryValue.value?.trim()) return false
  return true
})

// Methods
const searchCities = (event) => {
  const query = event.query.toLowerCase()
  citySuggestions.value = existingCities.value.filter(city =>
      city.toLowerCase().includes(query)
  )
}

const searchCountries = (event) => {
  const query = event.query.toLowerCase()
  countrySuggestions.value = existingCountries.value.filter(country =>
      country.toLowerCase().includes(query)
  )
}

const loadDistinctValues = async () => {
  try {
    const method = props.store[props.distinctValuesMethod]
    if (typeof method !== 'function') {
      console.error(`Method ${props.distinctValuesMethod} not found in store`)
      return
    }
    const result = await method()
    existingCities.value = result.cities || []
    existingCountries.value = result.countries || []
  } catch (error) {
    console.error('Error loading distinct values:', error)
  }
}

const checkForTypos = () => {
  const warnings = []

  if (updateCity.value && cityValue.value) {
    const normalizedCity = cityValue.value.trim()
    if (!existingCities.value.includes(normalizedCity)) {
      warnings.push({
        field: 'city',
        value: normalizedCity,
        suggestions: findSimilar(normalizedCity, existingCities.value)
      })
    }
  }

  if (updateCountry.value && countryValue.value) {
    const normalizedCountry = countryValue.value.trim()
    if (!existingCountries.value.includes(normalizedCountry)) {
      warnings.push({
        field: 'country',
        value: normalizedCountry,
        suggestions: findSimilar(normalizedCountry, existingCountries.value)
      })
    }
  }

  return warnings
}

const findSimilar = (value, list) => {
  return list.filter(item => {
    const distance = levenshteinDistance(value.toLowerCase(), item.toLowerCase())
    return distance > 0 && distance <= 2
  }).slice(0, 3)
}

const levenshteinDistance = (str1, str2) => {
  const matrix = []

  for (let i = 0; i <= str2.length; i++) {
    matrix[i] = [i]
  }

  for (let j = 0; j <= str1.length; j++) {
    matrix[0][j] = j
  }

  for (let i = 1; i <= str2.length; i++) {
    for (let j = 1; j <= str1.length; j++) {
      if (str2.charAt(i - 1) === str1.charAt(j - 1)) {
        matrix[i][j] = matrix[i - 1][j - 1]
      } else {
        matrix[i][j] = Math.min(
            matrix[i - 1][j - 1] + 1,
            matrix[i][j - 1] + 1,
            matrix[i - 1][j] + 1
        )
      }
    }
  }

  return matrix[str2.length][str1.length]
}

const applySuggestion = (field, suggestion) => {
  if (field === 'city') {
    cityValue.value = suggestion
  } else if (field === 'country') {
    countryValue.value = suggestion
  }
  showTypoWarning.value = false
}

const handleSave = () => {
  if (!isFormValid.value) return

  const warnings = checkForTypos()
  if (warnings.length > 0) {
    typoWarnings.value = warnings
    showTypoWarning.value = true
    return
  }

  proceedWithUpdate()
}

const proceedWithUpdate = async () => {
  showTypoWarning.value = false
  saving.value = true

  try {
    const ids = props.selectedItems.map(item => item[props.idField])

    const method = props.store[props.bulkUpdateMethod]
    if (typeof method !== 'function') {
      throw new Error(`Method ${props.bulkUpdateMethod} not found in store`)
    }

    const result = await method(
        ids,
        updateCity.value,
        updateCity.value ? cityValue.value.trim() : null,
        updateCountry.value,
        updateCountry.value ? countryValue.value.trim() : null
    )

    const successMsg = result.queued
        ? t('miscDialogs.bulkEdit.toasts.queuedDetail', { count: result.successCount })
        : result.failedCount > 0
        ? t('miscDialogs.bulkEdit.toasts.partialDetail', { success: result.successCount, total: result.totalRequested, failed: result.failedCount })
        : t('miscDialogs.bulkEdit.toasts.successDetail', { count: result.successCount, itemType: props.itemTypeName.toLowerCase() })

    toast.add({
      severity: result.failedCount > 0 ? 'warn' : 'success',
      summary: t('miscDialogs.bulkEdit.toasts.completeSummary'),
      detail: successMsg,
      life: 5000
    })

    emit('save')
    saving.value = false
    resetForm()
    emit('close')
  } catch (error) {
    console.error(`Error bulk updating ${props.itemTypeName}:`, error)
    toast.add({
      severity: 'error',
      summary: t('miscDialogs.bulkEdit.toasts.failedSummary'),
      detail: formatApiErrorDetail(error, t('miscDialogs.bulkEdit.toasts.failedFallback', { itemType: props.itemTypeName.toLowerCase() })),
      life: 5000
    })
  } finally {
    saving.value = false
  }
}

const handleClose = () => {
  if (saving.value) return
  const close = () => { resetForm(); emit('close') }
  if (props.bulkUpdateMethod === 'queueBulkUpdate' && (updateCity.value || updateCountry.value || cityValue.value || countryValue.value)) {
    confirm.require({ message: t('favoriteHistory.ux.discardEdit'), header: t('favoriteHistory.ux.discardTitle'), accept: close })
  } else close()
}

const resetForm = () => {
  updateCity.value = false
  updateCountry.value = false
  cityValue.value = ''
  countryValue.value = ''
  showTypoWarning.value = false
  typoWarnings.value = []
}

watch(() => props.visible, (newVal) => {
  if (newVal) {
    loadDistinctValues()
    resetForm()
  }
})

onMounted(() => {
  loadDistinctValues()
})
</script>

<style scoped>
.bulk-edit-dialog {
  font-family: var(--gp-font-family);
}

.dialog-content {
  display: flex;
  flex-direction: column;
  gap: 1.5rem;
}

.summary-section {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  padding: 1rem;
  background: var(--gp-primary-soft);
  border-radius: var(--gp-radius-medium);
  color: var(--gp-primary-text);
}

.summary-section i {
  font-size: 1.25rem;
}

.field-section h4 {
  margin: 0 0 1rem 0;
  color: var(--gp-text-primary);
  font-size: 1rem;
  font-weight: 600;
}

.field-group {
  margin-bottom: 1.5rem;
}

.field-header {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  margin-bottom: 0.5rem;
}

.field-label {
  font-weight: 500;
  color: var(--gp-text-primary);
  cursor: pointer;
  user-select: none;
}

.field-input {
  width: 100%;
}

.typo-content {
  display: flex;
  flex-direction: column;
  gap: 1rem;
}

.warning-icon {
  font-size: 3rem;
  color: var(--p-yellow-500);
  text-align: center;
  display: block;
}

.typo-list {
  list-style: none;
  padding: 0;
  margin: 0;
}

.typo-list li {
  padding: 0.75rem;
  background: var(--gp-warning-soft);
  border-radius: var(--gp-radius-small);
  margin-bottom: 0.5rem;
}

.suggestions {
  margin-top: 0.5rem;
  font-size: 0.875rem;
  color: var(--gp-text-secondary);
}

.suggestion-link {
  color: var(--p-primary-600);
  cursor: pointer;
  margin-left: 0.5rem;
  text-decoration: underline;
}

.suggestion-link:hover {
  color: var(--p-primary-700);
}
</style>
