import { useUnits } from '@/composables/useUnits'
import { t } from '@/locales'

// The search query keeps SI values (meters, seconds, °C) so links, the API and AI tools never depend on a
// user's settings. Only what people type and read is converted, using their distance and temperature units.

const METERS_PER_UNIT = { KILOMETERS: 1000, MILES: 1609.344 }
const round = (value, digits) => Math.round(value * 10 ** digits) / 10 ** digits
const distanceUnit = () => (useUnits().getDistanceUnit() === 'MILES' ? 'MILES' : 'KILOMETERS')
const fahrenheit = () => useUnits().getTemperatureUnit() === 'FAHRENHEIT'

export const distanceUnitLabel = () => t(distanceUnit() === 'MILES' ? 'common.units.mi' : 'common.units.km')
export const temperatureUnitLabel = () => (fahrenheit() ? '°F' : '°C')

export const metersToInput = meters => (meters == null ? null : round(meters / METERS_PER_UNIT[distanceUnit()], 2))
export const inputToMeters = value => (value == null ? null : Math.round(value * METERS_PER_UNIT[distanceUnit()]))

export const secondsToMinutes = seconds => (seconds == null ? null : round(seconds / 60, 1))
export const minutesToSeconds = minutes => (minutes == null ? null : Math.round(minutes * 60))

export const celsiusToInput = celsius => (celsius == null ? null : fahrenheit() ? round(celsius * 9 / 5 + 32, 1) : celsius)
export const inputToCelsius = value => (value == null ? null : fahrenheit() ? round((value - 32) * 5 / 9, 2) : value)
