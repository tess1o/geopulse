import { beforeEach, describe, expect, it } from 'vitest'
import { i18n, loadLocale } from '@/locales'
import { keywordFilters } from './searchKeywordFilters'

const fields = text => keywordFilters(text).map(filter => filter.fields)

describe('keywordFilters', () => {
  // The shared setup puts English back after each test.
  beforeEach(async () => {
    i18n.global.locale.value = await loadLocale('uk')
  })

  it('matches words in the current language and in English', () => {
    expect(fields('дощ')).toEqual([{ weather: { conditions: ['RAIN'] } }])
    expect(fields('rain')).toEqual([{ weather: { conditions: ['RAIN'] } }])
    expect(fields('пішки')).toEqual([{ trip: { types: ['WALK'] } }])
    expect(fields('walk')).toEqual([{ trip: { types: ['WALK'] } }])
    expect(fields('транспорт')).toEqual([{ trip: { types: ['PUBLIC_TRANSPORT'] } }])
  })

  it('turns sky words into weather conditions', () => {
    expect(fields('сонячно')).toEqual([{ weather: { conditions: ['SUNNY'] } }])
    expect(fields('sunny')).toEqual([{ weather: { conditions: ['SUNNY'] } }, { weather: { conditions: ['PARTLY_CLOUDY'] } }])
    expect(fields('overcast')).toEqual([{ weather: { conditions: ['CLOUDY'] } }])
  })

  it('labels filters in the current language', () => {
    expect(keywordFilters('car').map(filter => filter.label)).toEqual(['Поїздка: Автомобіль'])
  })

  it('matches prefixes of three or more letters only', () => {
    expect(fields('sno')).toEqual([{ weather: { conditions: ['SNOW'] } }])
    expect(fields('sn')).toEqual([])
    expect(fields('carrefour')).toEqual([])
    expect(fields('unknown')).toEqual([])
    expect(fields('Ternopil')).toEqual([])
  })
})
