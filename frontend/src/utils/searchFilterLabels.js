import { t } from '@/locales'
import { useTimezone } from '@/composables/useTimezone'
import { useUnits } from '@/composables/useUnits'
import { formatDistance } from '@/utils/calculationsHelpers'
import { formatDuration } from '@/utils/durationFormatter'
import { formatTemperature } from '@/utils/weatherDisplay'

// One wording for a search filter wherever it appears: the launcher row that adds it and the chip on the
// search page that shows it, so what the user picks is what they then see.

export function placeLabel(place) {
  if (place.name) return [place.name, place.country].filter(Boolean).join(', ')
  const kind = place.type === 'FAVORITE' ? t('place.detailsPage.typeFavorite') : t('place.detailsPage.typeGeocoded')
  return t('search.reference', { kind, id: place.id })
}

// Search order of the weather filter; the backend WeatherCondition enum.
export const WEATHER_CONDITIONS = ['SUNNY', 'PARTLY_CLOUDY', 'CLOUDY', 'RAIN', 'SNOW']

// WMO codes per search condition, as the backend matches them (TimelineSearchRepository.WEATHER_MATCHES).
// The first code of each list picks the icon.
const CONDITION_CODES = {
  SUNNY: [0, 1],
  PARTLY_CLOUDY: [2],
  CLOUDY: [3],
  RAIN: [61, 63, 65, 66, 67, 80, 81, 82, 51, 53, 55, 56, 57],
  SNOW: [71, 73, 75, 77, 85, 86]
}

/** The search condition a weather sample counts as: measured snow or rain first, then its code; null if none. */
export function searchWeatherCondition({ weatherCode, rain, snowfall } = {}) {
  if (snowfall > 0) return 'SNOW'
  if (rain > 0) return 'RAIN'
  return Object.keys(CONDITION_CODES).find(condition => CONDITION_CODES[condition].includes(Number(weatherCode))) || null
}

export const conditionCode = condition => CONDITION_CODES[condition][0]

const temperature = celsius => formatTemperature(celsius, useUnits().getTemperatureUnit())

// A query date is a calendar day of the profile timezone, shown in the user's date format.
const formatDate = date => {
  const timezone = useTimezone()
  return timezone.formatDateDisplay(timezone.createDateRangeUtc(date, date).start)
}

const valueOf = {
  text: fields => t('search.quoted', { text: fields.text }),
  dates: fields => [...new Set([fields.fromDate, fields.toDate].filter(Boolean).map(formatDate))].join(' – '),
  place: fields => [...(fields.places || []).map(placeLabel), fields.stay?.minDurationSeconds != null &&
    t('search.summary.duration', { value: formatDuration(fields.stay.minDurationSeconds) })].filter(Boolean).join(', '),
  trip: fields => [...(fields.trip.types || []).map(type => t(`movementTypes.${type}`)),
    fields.trip.minDistanceMeters != null && t('search.summary.distance', { value: formatDistance(fields.trip.minDistanceMeters) }),
    fields.trip.minDurationSeconds != null && t('search.summary.duration', { value: formatDuration(fields.trip.minDurationSeconds) })]
    .filter(Boolean).join(', '),
  label: (fields, labelName) => fields.labelIds.map(labelName).join(', '),
  weather: fields => [...(fields.weather.conditions || []).map(condition => t(`search.weatherConditions.${condition}`)),
    fields.weather.minTempC != null && t('search.summary.minTemp', { value: temperature(fields.weather.minTempC) }),
    fields.weather.maxTempC != null && t('search.summary.maxTemp', { value: temperature(fields.weather.maxTempC) })]
    .filter(Boolean).join(', '),
  photos: fields => t('search.quoted', { text: fields.photos.text })
}

/**
 * The name and value a filter label is made of, or null for a filter that is a phrase of its own ("Has a note").
 */
export function filterParts(kind, fields, { labelName = id => String(id) } = {}) {
  if (!fields || kind === 'note' || (kind === 'photos' && !fields.photos.text)) return null
  const value = valueOf[kind](fields, labelName)
  return value ? { filter: t(`search.filters.${kind}`), value } : null
}

/**
 * Label of a filter kind (see searchFilters) with its query fields, e.g. "Visited: Lviv, Ukraine" or
 * "Has a note". Without fields it is the filter's name. labelName resolves timeline label ids.
 */
export function filterLabel(kind, fields, options) {
  if (fields && kind === 'note') return t(fields.hasNote ? 'search.note.present' : 'search.note.absent')
  if (fields && kind === 'photos' && !fields.photos.text) return t(fields.photos.hasPhotos === false ? 'search.photo.absent' : 'search.photo.present')
  const parts = filterParts(kind, fields, options)
  return parts ? t('search.chip', parts) : t(`search.filters.${kind}`)
}
