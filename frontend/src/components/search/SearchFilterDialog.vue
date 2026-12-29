<template>
  <!-- Next to its button where there is room for it, a dialog on phones. -->
  <component :is="anchor ? Popover : Dialog" ref="overlay" v-bind="overlayProps" @hide="emit('close')" @show="focusFirst">
    <form ref="form" class="search-filter-form" :class="`search-filter-form--${kind}`" tabindex="-1" :aria-label="title" @submit.prevent="apply" @keydown.esc.capture="handleEscape">
      <h2 v-if="anchor" class="search-filter-title">{{ title }}</h2>
      <DateRangePicker v-if="kind === 'dates'" v-model="dateRange" :inline="Boolean(anchor)" picker-id="search-date-range" />

      <template v-else-if="kind === 'place'">
        <label for="search-visited-place">{{ t('search.editor.visitedPlace') }}</label>
        <AutoComplete id="search-places" input-id="search-visited-place" v-model="placeInput" fluid
          :suggestions="placeResults" :disabled="places.length >= 20" option-label="displayName" :min-length="2"
          @complete="findPlaces" @option-select="addPlace($event.value)" />
        <Message v-if="placeError" severity="error" :closable="false">{{ placeError }}</Message>
        <Message v-if="pendingPlace" severity="warn" :closable="false">{{ t('search.editor.placeChoose') }}</Message>
        <div v-if="places.length" class="search-filter-places">
          <Button v-for="place in places" :key="searchPlaceKey(place)" type="button" size="small" outlined
            icon="pi pi-times" icon-pos="right" :label="placeLabel(place)"
            :aria-label="t('search.remove', { filter: placeLabel(place) })" @click="removePlace(place)" />
        </div>
        <label for="search-stay-min">{{ t('search.editor.minStay') }}</label>
        <InputNumber input-id="search-stay-min" v-model="minStay" fluid :min="0" :max-fraction-digits="1" />
      </template>

      <template v-else-if="kind === 'trip'">
        <label for="search-trip-types">{{ t('search.editor.tripTypes') }}</label>
        <MultiSelect input-id="search-trip-types" v-model="tripTypes" :options="tripTypeOptions" fluid
          option-label="label" option-value="value" display="chip" />
        <label for="search-trip-distance">{{ t('search.editor.minDistance', { unit: distanceUnitLabel() }) }}</label>
        <InputNumber input-id="search-trip-distance" v-model="minDistance" fluid :min="0" :max-fraction-digits="2" />
        <label for="search-trip-duration">{{ t('search.editor.minDuration') }}</label>
        <InputNumber input-id="search-trip-duration" v-model="minTrip" fluid :min="0" :max-fraction-digits="1" />
      </template>

      <template v-else-if="kind === 'label'">
        <label for="search-label-ids">{{ t('search.editor.chooseLabels') }}</label>
        <MultiSelect input-id="search-label-ids" v-model="labelIds" :options="labelOptions" fluid
          option-label="name" option-value="id" display="chip" filter :selection-limit="20" />
        <Message v-if="labelError" severity="error" :closable="false">{{ labelError }}</Message>
      </template>

      <SearchFilterChoices v-else-if="kind === 'note'" v-model="notePresence" name="search-note" :label="title" :options="noteOptions" />

      <template v-else-if="kind === 'weather'">
        <SearchFilterChoices v-model="weatherConditions" name="search-weather" multiple :label="title" :options="weatherOptions" />
        <div class="search-filter-pair">
          <div>
            <label for="search-weather-min">{{ t('search.editor.minTemp', { unit: temperatureUnitLabel() }) }}</label>
            <InputNumber input-id="search-weather-min" v-model="minTemp" fluid :max-fraction-digits="1" />
          </div>
          <div>
            <label for="search-weather-max">{{ t('search.editor.maxTemp', { unit: temperatureUnitLabel() }) }}</label>
            <InputNumber input-id="search-weather-max" v-model="maxTemp" fluid :max-fraction-digits="1" />
          </div>
        </div>
        <small class="search-filter-hint">{{ t('search.editor.weatherHint') }}</small>
        <Message v-if="tempOrderError" severity="error" :closable="false">{{ t('search.editor.tempOrder') }}</Message>
      </template>

      <template v-else-if="kind === 'photos'">
        <Message v-if="!photosAvailable" severity="info" :closable="false">{{ photoProblem }}</Message>
        <template v-else>
          <SearchFilterChoices v-model="photoPresence" name="search-photos" :label="title" :options="photoOptions" />
          <!-- Only days with photos can be narrowed down by what is in them. -->
          <template v-if="photoPresence === 'present'">
            <template v-if="photoTextAvailable">
              <label for="search-photo-text">{{ t('search.editor.photoText') }}</label>
              <InputText id="search-photo-text" v-model="photoText" fluid />
            </template>
            <Message v-else severity="info" :closable="false">{{ photoProblem }}</Message>
          </template>
        </template>
      </template>

      <div class="search-filter-actions">
        <Button v-if="!anchor" type="button" text :label="t('common.cancel')" @click="emit('close')" />
        <Button v-else-if="Object.keys(fields).length" type="button" text :label="t('search.editor.clear')" @click="emit('apply', {})" />
        <Button v-if="kind !== 'photos' || photosAvailable" type="submit" :label="t('search.apply')" class="search-filter-apply" />
      </div>
    </form>
  </component>
</template>

<script setup>
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AutoComplete from 'primevue/autocomplete'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import InputNumber from 'primevue/inputnumber'
import InputText from 'primevue/inputtext'
import Message from 'primevue/message'
import MultiSelect from 'primevue/multiselect'
import Popover from 'primevue/popover'
import SearchFilterChoices from '@/components/search/SearchFilterChoices.vue'
import DateRangePicker from '@/components/ui/DateRangePicker.vue'
import { useTimezone } from '@/composables/useTimezone'
import { MOVEMENT_TYPES } from '@/constants/movementTypes'
import { conditionCode, WEATHER_CONDITIONS } from '@/utils/searchFilterLabels'
import { getWeatherCodeInfo } from '@/utils/weatherDisplay'
import apiService from '@/utils/apiService'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'
import { searchPlaceFromLocation, searchPlaceKey } from '@/utils/timelineSearchQuery'
import {
  celsiusToInput, distanceUnitLabel, inputToCelsius, inputToMeters, metersToInput, minutesToSeconds, secondsToMinutes,
  temperatureUnitLabel
} from '@/utils/searchUnits'

const props = defineProps({
  kind: { type: String, required: true },
  fields: { type: Object, required: true },
  labelOptions: { type: Array, required: true },
  labelError: { type: String, default: '' },
  placeLabel: { type: Function, required: true },
  title: { type: String, required: true },
  /** The button to open next to; without one the editor is a dialog. */
  anchor: { type: Object, default: null },
  photosAvailable: { type: Boolean, default: true },
  photoTextAvailable: { type: Boolean, default: true },
  /** Why photos, or searching what is in them, cannot be used. */
  photoProblem: { type: String, default: '' }
})
const emit = defineEmits(['close', 'apply'])
const { t } = useI18n()
const timezone = useTimezone()
const overlay = ref(null)
const form = ref(null)
const overlayProps = computed(() => props.anchor
  ? { closeOnEscape: false }
  : { visible: true, modal: true, draggable: false, header: props.title, class: 'search-filter-dialog',
      'onUpdate:visible': () => emit('close') })

// PrimeVue renders the popover's place in the page one tick after mounting. Shown earlier, it would be created open
// and never run its opening step, which positions, raises and focuses it.
onMounted(async () => {
  if (!props.anchor) return
  await nextTick()
  overlay.value?.show({ currentTarget: props.anchor }, props.anchor)
})

function focusFirst() {
  if (!props.anchor) return
  // An editor that only explains why it cannot be used has no field; the form itself then takes Escape.
  const field = form.value?.querySelector('input[type="radio"]:checked')
    || form.value?.querySelector('input:not(:disabled), button:not(:disabled), [tabindex="0"]')
  ;(field || form.value)?.focus()
}

// Runs before the field's own handler: with a list open, Escape closes only that list.
function handleEscape(event) {
  if (!props.anchor || form.value.querySelector('[aria-expanded="true"]')) return
  event.stopPropagation()
  props.anchor.focus()
  emit('close')
}

const initial = props.fields
const dateRange = ref(null)
if (initial.fromDate && initial.toDate) {
  const { start, end } = timezone.createDateRangeUtc(initial.fromDate, initial.toDate)
  dateRange.value = [start, end]
}

const places = ref([...(initial.places || [])])
const placeResults = ref([])
const placeInput = ref('')
const placeError = ref('')
// Inputs are in the user's units; the query keeps meters, seconds and °C.
const minStay = ref(secondsToMinutes(initial.stay?.minDurationSeconds))
const tripTypes = ref([...(initial.trip?.types || [])])
const minDistance = ref(metersToInput(initial.trip?.minDistanceMeters))
const minTrip = ref(secondsToMinutes(initial.trip?.minDurationSeconds))
const labelIds = ref([...(initial.labelIds || [])])
const notePresence = ref(initial.hasNote === false ? 'absent' : 'present')
const weatherConditions = ref([...(initial.weather?.conditions || [])])
const minTemp = ref(celsiusToInput(initial.weather?.minTempC))
const maxTemp = ref(celsiusToInput(initial.weather?.maxTempC))
const photoText = ref(initial.photos?.text || '')
// 'any' is no filter at all, so opening the editor and applying it changes nothing.
const photoPresence = ref(!initial.photos ? 'any' : initial.photos.hasPhotos === false ? 'absent' : 'present')
const photoOptions = computed(() => ['any', 'present', 'absent'].map(value => ({ value, label: t(`search.photo.${value}`) })))
const tripTypeOptions = computed(() => MOVEMENT_TYPES.map(value => ({ value, label: t(`movementTypes.${value}`) })))
const noteOptions = computed(() => [
  { value: 'present', label: t('search.note.present') },
  { value: 'absent', label: t('search.note.absent') }
])
const weatherOptions = computed(() => WEATHER_CONDITIONS.map(value => ({
  value, label: t(`search.weatherConditions.${value}`), icon: getWeatherCodeInfo(conditionCode(value)).icon
})))

// Suggestions belong to the text they were found for: typing drops them until the new ones arrive.
const pendingPlace = ref(false)
watch(placeInput, (value) => {
  pendingPlace.value = false
  if (typeof value === 'string') placeResults.value = []
})
const tempOrderError = ref(false)

async function findPlaces({ query }) {
  if (query.trim().length < 2) {
    placeResults.value = []
    return
  }
  placeError.value = ''
  try {
    const results = await apiService.get('/location-analytics/search', { q: query.trim() }, { redirectOnServerError: false })
    if (placeInput.value === query) placeResults.value = results
  } catch (error) {
    if (placeInput.value === query) {
      placeResults.value = []
      placeError.value = formatApiErrorDetail(error, t('search.loadPlacesFailed'))
    }
  }
}

function addPlace(result) {
  const place = searchPlaceFromLocation(result)
  if (place && places.value.length < 20 && !places.value.some(selected => searchPlaceKey(selected) === searchPlaceKey(place))) {
    places.value.push(place)
  }
  placeInput.value = ''
  placeResults.value = []
}

function removePlace(place) {
  places.value = places.value.filter(selected => searchPlaceKey(selected) !== searchPlaceKey(place))
}

const nonEmpty = object => Object.fromEntries(Object.entries(object).filter(([, value]) => value != null &&
  (!Array.isArray(value) || value.length > 0)))
const group = (key, fields) => Object.keys(fields).length ? { [key]: fields } : {}

function apply() {
  // Typed but not chosen: applying would silently search every place, so ask for a choice or a clear field.
  if (props.kind === 'place' && typeof placeInput.value === 'string' && placeInput.value.trim()) {
    pendingPlace.value = true
    return
  }
  tempOrderError.value = props.kind === 'weather' && minTemp.value != null && maxTemp.value != null && minTemp.value > maxTemp.value
  if (tempOrderError.value) return
  const fields = {
    dates: () => dateRange.value
      ? { fromDate: timezone.formatUrlDate(dateRange.value[0]), toDate: timezone.formatUrlDate(dateRange.value[1]) }
      : nonEmpty({ fromDate: initial.fromDate, toDate: initial.toDate }),
    place: () => ({ ...nonEmpty({ places: places.value }), ...group('stay', nonEmpty({ minDurationSeconds: minutesToSeconds(minStay.value) })) }),
    trip: () => group('trip', nonEmpty({
      types: tripTypes.value, minDistanceMeters: inputToMeters(minDistance.value), minDurationSeconds: minutesToSeconds(minTrip.value)
    })),
    label: () => nonEmpty({ labelIds: labelIds.value }),
    note: () => ({ hasNote: notePresence.value === 'present' }),
    weather: () => group('weather', nonEmpty({
      conditions: weatherConditions.value,
      minTempC: inputToCelsius(minTemp.value), maxTempC: inputToCelsius(maxTemp.value)
    })),
    photos: () => {
      if (photoPresence.value === 'any') return {}
      if (photoPresence.value === 'absent') return { photos: { hasPhotos: false } }
      const text = photoText.value.trim()
      return { photos: text ? { text } : { hasPhotos: true } }
    }
  }[props.kind]()
  emit('apply', fields)
}
</script>

<style scoped>
.search-filter-form {
  display: grid;
  gap: 0.65rem;
  width: min(24rem, 78vw);
}

/* Two choices need no more room than they take. */
.search-filter-form--note { width: auto; min-width: 14rem; }

.search-filter-form:focus { outline: none; }
.search-filter-title { margin: 0; font-size: 1rem; font-weight: 600; }
.search-filter-form label { font-size: 0.875rem; }

.search-filter-actions, .search-filter-places {
  display: flex;
  gap: 0.5rem;
  flex-wrap: wrap;
}

.search-filter-actions { margin-top: 0.35rem; }
.search-filter-apply { margin-inline-start: auto; }
.search-filter-hint { color: var(--gp-text-secondary); }

.search-filter-pair {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-items: end;
  gap: 0.75rem;
}

.search-filter-pair > div { display: grid; gap: 0.35rem; }
</style>
