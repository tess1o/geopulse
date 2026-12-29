import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it } from 'vitest'
import { useAuthStore } from '@/stores/auth'
import {
  celsiusToInput, distanceUnitLabel, inputToCelsius, inputToMeters, metersToInput, minutesToSeconds, secondsToMinutes,
  temperatureUnitLabel
} from './searchUnits'

describe('search units', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('uses kilometers, minutes and Celsius by default', () => {
    expect([distanceUnitLabel(), temperatureUnitLabel()]).toEqual(['km', '°C'])
    expect(inputToMeters(10.5)).toBe(10500)
    expect(metersToInput(10500)).toBe(10.5)
    expect(minutesToSeconds(30)).toBe(1800)
    expect(secondsToMinutes(1800)).toBe(30)
    expect(inputToCelsius(-3)).toBe(-3)
  })

  it('uses miles and Fahrenheit for imperial users and keeps the query in SI', () => {
    useAuthStore().user = { distanceUnit: 'MILES', temperatureUnit: 'FAHRENHEIT' }
    expect([distanceUnitLabel(), temperatureUnitLabel()]).toEqual(['mi', '°F'])
    expect(inputToMeters(10)).toBe(16093)
    expect(metersToInput(16093)).toBe(10)
    expect(inputToCelsius(50)).toBe(10)
    expect(celsiusToInput(10)).toBe(50)
    expect(celsiusToInput(inputToCelsius(51))).toBe(51)
  })

  it('keeps empty inputs empty', () => {
    expect([inputToMeters(null), minutesToSeconds(null), inputToCelsius(null), metersToInput(undefined)]).toEqual([null, null, null, null])
  })
})
