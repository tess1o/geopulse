<template>
  <Dialog :visible="internalVisible"
          @update:visible="onDialogHide"
          v-model:header="internalHeader"
          modal
          class="gp-dialog-sm">
    <div class="dialog-content">
      <InputText v-model="locationName"
                 :placeholder="t('favoritesGeocodingDialogs.addFavorite.locationNamePlaceholder')"
                 :aria-label="t('favoritesGeocodingDialogs.addFavorite.locationNamePlaceholder')"
                 maxlength="100"
                 class="w-full"/>

      <fieldset class="applies-section">
        <legend class="field-label">{{ t('favoritesGeocodingDialogs.addFavorite.appliesLabel') }}</legend>
        <div v-for="option in appliesOptions" :key="option" class="applies-option">
          <RadioButton v-model="applies" :inputId="`add-applies-${option}`" name="add-applies" :value="option"/>
          <label :for="`add-applies-${option}`">{{ t(`favoritesGeocodingDialogs.addFavorite.applies.${option}`) }}</label>
        </div>

        <template v-if="applies === 'from' || applies === 'period'">
          <label class="field-label" for="add-valid-from">{{ t('favoritesGeocodingDialogs.addFavorite.fromLabel') }}</label>
          <FavoriteDateTimeInput id="add-valid-from" v-model="validFrom" allowNow :max="applies === 'period' ? validUntil : null"/>
        </template>
        <template v-if="applies === 'until' || applies === 'period'">
          <label class="field-label" for="add-valid-until">{{ t('favoritesGeocodingDialogs.addFavorite.untilLabel') }}</label>
          <FavoriteDateTimeInput id="add-valid-until" v-model="validUntil" end allowNow :min="applies === 'period' ? validFrom : null"/>
        </template>
        <small class="applies-summary">{{ summary }}</small>
      </fieldset>
      <details :open="['from', 'period'].includes(applies)">
        <summary>{{ t('favoriteHistory.ux.replacing') }}</summary>
        <p>{{ t('favoriteHistory.ux.replacingHint') }}</p>
      </details>
    </div>
    <template #footer>
      <Button :label="t(queueMode ? 'favoriteHistory.ux.cancelEdit' : 'common.cancel')" @click="onDialogHide"/>
      <Button :label="t(queueMode ? 'favoriteHistory.dialog.queue' : 'favoritesGeocodingDialogs.addFavorite.save')" :disabled="!canSave" @click="onSaveButton"/>
    </template>
  </Dialog>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { useConfirm } from 'primevue/useconfirm'
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import InputText from 'primevue/inputtext'
import RadioButton from 'primevue/radiobutton'
import FavoriteDateTimeInput from '@/components/favorites/FavoriteDateTimeInput.vue'
import { useFavoriteHistoryFormat } from '@/composables/useFavoriteHistoryFormat'

/**
 * Names a new favorite and says when it applies: always (the default), from a date on, or during a period. Emits
 * `add-to-favorites` with the name and the period, { validFrom, validUntil } as ISO instants.
 */
const props = defineProps({
  visible: Boolean,
  queueMode: Boolean,
  header: String,
  initialName: {
    type: String,
    default: ''
  }
})
const emit = defineEmits(['add-to-favorites', 'close'])

const { t } = useI18n()
const confirm = useConfirm()
const { formatBound } = useFavoriteHistoryFormat()

const appliesOptions = ['always', 'from', 'until', 'period']
const locationName = ref(props.initialName || '')
const internalVisible = ref(props.visible)
const internalHeader = ref(props.header)
const applies = ref('always')
const validFrom = ref(null)
const validUntil = ref(null)

const period = computed(() => ({
  validFrom: ['from', 'period'].includes(applies.value) ? validFrom.value : null,
  validUntil: ['until', 'period'].includes(applies.value) ? validUntil.value : null
}))

const canSave = computed(() => {
  if (!locationName.value?.trim()) return false
  if (applies.value === 'always') return true
  if (applies.value === 'until') return Boolean(validUntil.value)
  if (!validFrom.value) return false
  if (applies.value === 'from') return true
  return Boolean(validUntil.value) && new Date(validFrom.value) < new Date(validUntil.value)
})

const summary = computed(() => {
  switch (applies.value) {
    case 'until': return validUntil.value
      ? t('favoriteHistory.period.until', { date: formatBound(validUntil.value) })
      : t('favoritesGeocodingDialogs.addFavorite.summaryPickDate')
    case 'from':
      return validFrom.value
        ? t('favoritesGeocodingDialogs.addFavorite.summaryFrom', { date: formatBound(validFrom.value) })
        : t('favoritesGeocodingDialogs.addFavorite.summaryPickDate')
    case 'period':
      return validFrom.value && validUntil.value
        ? t('favoritesGeocodingDialogs.addFavorite.summaryPeriod',
          { from: formatBound(validFrom.value), until: formatBound(validUntil.value) })
        : t('favoritesGeocodingDialogs.addFavorite.summaryPickDate')
    default:
      return t('favoritesGeocodingDialogs.addFavorite.summaryAlways')
  }
})

const onSaveButton = () => {
  if (!canSave.value) return
  emit('add-to-favorites', locationName.value.trim(), period.value)
}

const onDialogHide = () => {
  const close = () => { internalVisible.value = false }
  if (locationName.value !== props.initialName || applies.value !== 'always' || validFrom.value || validUntil.value) {
    confirm.require({ message: t('favoriteHistory.ux.discardEdit'), header: t('favoriteHistory.ux.discardTitle'), accept: close })
  } else close()
}

watch(() => props.visible, (val) => {
  internalVisible.value = val
  if (val) {
    locationName.value = props.initialName || ''
    applies.value = 'always'
    validFrom.value = null
    validUntil.value = null
  }
})
watch(() => props.header, (val) => {
  internalHeader.value = val
})
watch(() => props.initialName, (val) => {
  if (internalVisible.value) {
    locationName.value = val || ''
  }
})
watch(internalVisible, (val) => {
  if (!val) {
    emit('close')
  }
})
</script>

<style scoped>
.dialog-content {
  padding: 0.5rem 0;
  display: flex;
  flex-direction: column;
  gap: 0.75rem;
}

.w-full {
  width: 100%;
}

.applies-section {
  border: 1px solid var(--gp-border);
  border-radius: 8px;
  padding: 0.75rem;
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.applies-option {
  display: flex;
  align-items: center;
  gap: 0.5rem;
}

.field-label {
  font-weight: 600;
  font-size: 0.85rem;
  color: var(--gp-text-primary);
}

.applies-summary {
  color: var(--gp-text-secondary);
}
</style>
