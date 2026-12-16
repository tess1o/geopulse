<template>
  <div class="favorite-date-time">
    <div class="date-time-row">
      <DatePicker :inputId="id"
                  :modelValue="pickerDay"
                  :dateFormat="getPrimeVueDatePickerFormat()"
                  :firstDayOfWeek="getPrimeVueFirstDayOfWeek()"
                  :minDate="minDay"
                  :maxDate="maxDay"
                  showIcon
                  class="date-input"
                  :invalid="invalid || inputInvalid"
                  @update:modelValue="onDay"/>
      <DatePicker v-if="withTime"
                  :inputId="`${id}-time`"
                  :modelValue="pickerTime"
                  timeOnly
                  :hourFormat="hourFormat"
                  showIcon
                  iconDisplay="input"
                  icon="pi pi-clock"
                  class="time-input"
                  :invalid="invalid || inputInvalid"
                  :aria-label="t('favoriteHistory.dateInput.timeLabel')"
                  @update:modelValue="onPickerTime"/>
      <Button v-if="allowNow"
              :label="t('favoriteHistory.dateInput.now')"
              size="small"
              text
              @click="setNow"/>
    </div>
    <div class="date-time-options">
      <Checkbox :inputId="`${id}-with-time`" v-model="withTime" binary @update:modelValue="onWithTime"/>
      <label :for="`${id}-with-time`">{{ t('favoriteHistory.dateInput.withTime') }}</label>
    </div>
    <small v-if="!exists" class="date-time-error" role="alert">
      {{ t('favoriteHistory.dateInput.skippedTime', { timezone: zone }) }}
    </small>
    <small class="date-time-hint">{{ hint }}</small>
    <small v-if="end && resolved.instant && !withTime" class="date-time-hint">{{ t('favoriteHistory.dateInput.stopsOn', { date: formatDateDisplay(resolved.instant) }) }}</small>
  </div>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'
import Checkbox from 'primevue/checkbox'
import DatePicker from 'primevue/datepicker'
import { useTimezone } from '@/composables/useTimezone'
import { calendarDate, calendarDay, zonedInstant, zonedParts } from '@/utils/zonedDateTime'

/**
 * A moment in the user's profile timezone: a day, which means its midnight, or a day and a time. The timezone is
 * shown, a time a daylight-saving change skips is refused, and "Now" means this very moment, not today's midnight.
 * The model is an ISO instant, or null while incomplete or invalid.
 */
const props = defineProps({
  modelValue: { type: String, default: null },
  id: { type: String, required: true },
  allowNow: { type: Boolean, default: false },
  end: { type: Boolean, default: false },
  /** Earliest and latest allowed instants (ISO); the calendar limits the days to them. */
  min: { type: String, default: null },
  max: { type: String, default: null },
  invalid: { type: Boolean, default: false }
})

const emit = defineEmits(['update:modelValue', 'update:invalid'])
const { t } = useI18n()
const { getTimezone, getTimeFormat, getPrimeVueDatePickerFormat, getPrimeVueFirstDayOfWeek, formatDateDisplay, formatDateTimeDisplay, fromUtc } = useTimezone()

const zone = computed(() => getTimezone())
const day = ref(null)
const time = ref('00:00')
const withTime = ref(false)
const exact = ref(null) // "Now": the exact instant, kept until the user changes the day or time

const load = (instant) => {
  const parts = zonedParts(instant, zone.value)
  day.value = parts.date
  time.value = parts.time || '00:00'
  withTime.value = Boolean(instant) && !parts.midnight
  exact.value = instant || null
}
load(props.modelValue)

const resolved = computed(() => {
  if (exact.value) return { instant: exact.value, exists: true }
  if (withTime.value && !/^\d{2}:\d{2}$/.test(time.value)) return { instant: null, exists: true }
  return zonedInstant(day.value, withTime.value ? time.value : null, zone.value)
})
const exists = computed(() => !day.value || resolved.value.exists)
const inputInvalid = computed(() => !resolved.value.instant)
watch(inputInvalid, value => emit('update:invalid', value), { immediate: true })
const pickerDay = computed(() => calendarDate(day.value))
// The time in the user's 12- or 24-hour format, not the browser's; the picker holds it as a Date of no particular day
const hourFormat = computed(() => getTimeFormat() === '12h' ? '12' : '24')
const pickerTime = computed(() => {
  const match = /^(\d{2}):(\d{2})$/.exec(time.value || '')
  return match ? new Date(2000, 0, 1, Number(match[1]), Number(match[2])) : null
})
const minDay = computed(() => calendarDate(zonedParts(props.min, zone.value).date))
const maxDay = computed(() => calendarDate(zonedParts(props.max, zone.value).date))

const hint = computed(() => {
  if (!resolved.value.instant) return t('favoriteHistory.dateInput.timezone', { timezone: zone.value })
  return t('favoriteHistory.dateInput.atTime', { when: formatDateTimeDisplay(resolved.value.instant, { withSeconds: true }),
    timezone: `${zone.value} ${fromUtc(resolved.value.instant).format('Z')}` })
})

const publish = () => {
  const instant = resolved.value.instant
  if (instant !== props.modelValue) emit('update:modelValue', instant)
}

watch(() => props.modelValue, (value) => {
  if (value !== resolved.value.instant) load(value)
})

const onDay = (value) => {
  exact.value = null
  day.value = calendarDay(value)
  publish()
}
const onTime = (value) => {
  exact.value = null
  time.value = value || ''
  publish()
}
const onPickerTime = (value) => {
  const pad = number => String(number).padStart(2, '0')
  onTime(value instanceof Date && !Number.isNaN(value.getTime()) ? `${pad(value.getHours())}:${pad(value.getMinutes())}` : '')
}
const onWithTime = () => {
  exact.value = null
  if (!withTime.value) time.value = '00:00'
  publish()
}
const setNow = () => {
  const now = new Date().toISOString()
  const parts = zonedParts(now, zone.value)
  day.value = parts.date
  time.value = parts.time
  withTime.value = true
  exact.value = now
  publish()
}
</script>

<style scoped>
.favorite-date-time {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
}

.date-time-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  flex-wrap: wrap;
}

.date-input {
  flex: 1 1 10rem;
  min-width: 0;
}

.time-input {
  flex: 0 0 auto;
  width: 9.5rem;
}

.date-time-options {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  font-size: 0.85rem;
}

.date-time-hint {
  color: var(--gp-text-secondary);
}

.date-time-error {
  color: var(--p-red-500, #dc2626);
}
</style>
