import { t } from '@/locales'
import enMovementTypes from '@/locales/en/movementTypes.js'
import enSearch from '@/locales/en/search.js'
import { getMovementTypeIcon, MOVEMENT_TYPES } from '@/constants/movementTypes'
import { getWeatherCodeInfo } from '@/utils/weatherDisplay'
import { filterLabel } from '@/utils/searchFilterLabels'

const MIN_PREFIX = 3

const normalize = value => String(value || '').toLocaleLowerCase().trim()
// Comma-separated phrases, each also matched by its single words ("public transport" → "transport").
const wordsOf = (...lists) => lists.flatMap(list => String(list || '').split(','))
  .map(normalize).filter(Boolean).flatMap(phrase => [phrase, ...phrase.split(/\s+/).filter(word => word !== phrase)])

// Text search matches names, notes and labels. Trip types, weather, notes and photos are structured filters,
// so typed words for them ("walk", "rain") are offered as filters instead. Words come from the current
// language and from English.
const definitions = [
  ...MOVEMENT_TYPES.filter(type => type !== 'UNKNOWN').map(type => ({
    kind: 'trip',
    words: () => wordsOf(type.replace('_', ' '), enMovementTypes[type], t(`movementTypes.${type}`),
      enSearch.keywords[type], t(`search.keywords.${type}`)),
    icon: getMovementTypeIcon(type),
    fields: { trip: { types: [type] } }
  })),
  ...[['SUNNY', 'sunny', 0], ['PARTLY_CLOUDY', 'partlyCloudy', 2], ['CLOUDY', 'cloudy', 3], ['RAIN', 'rain', 61], ['SNOW', 'snow', 71]]
    .map(([condition, keywords, code]) => ({
      kind: 'weather',
      words: () => wordsOf(enSearch.keywords[keywords], t(`search.keywords.${keywords}`)),
      icon: getWeatherCodeInfo(code).icon,
      fields: { weather: { conditions: [condition] } }
    })),
  {
    kind: 'note',
    words: () => wordsOf(enSearch.keywords.note, t('search.keywords.note')),
    icon: 'pi pi-file-edit',
    fields: { hasNote: true }
  },
  {
    kind: 'photos',
    words: () => wordsOf(enSearch.keywords.photos, t('search.keywords.photos')),
    icon: 'pi pi-images',
    fields: { photos: { hasPhotos: true } }
  }
]

const matches = (typed, word) => word === typed || (typed.length >= MIN_PREFIX && word.startsWith(typed))

/**
 * Filters a typed word stands for, e.g. "walk" → trip type WALK. Returns { kind, label, icon, fields } where
 * kind is the search page filter kind and fields go straight into the search query.
 */
export function keywordFilters(text) {
  const typed = normalize(text)
  if (!typed) return []
  return definitions
    .filter(definition => definition.words().some(word => matches(typed, word)))
    .map(({ kind, icon, fields }) => ({ kind, label: filterLabel(kind, fields), icon, fields }))
}
