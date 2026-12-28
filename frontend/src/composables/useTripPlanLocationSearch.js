import { zonedParts } from '@/utils/zonedDateTime'
import { ref } from 'vue'
import { useTripsStore } from '@/stores/trips'
import { t } from '@/locales'
import { periodLabel } from '@/utils/favoriteHistory'
import { useTimezone } from '@/composables/useTimezone'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'

const SAVED_FAVORITE_SOURCE_TYPES = new Set(['favorite-point', 'favorite-area'])
const LOCAL_SOURCE_TYPES = new Set([...SAVED_FAVORITE_SOURCE_TYPES, 'geocoding'])

export const isTripPlanSavedFavoriteSource = (sourceType) => SAVED_FAVORITE_SOURCE_TYPES.has(sourceType)

export const isTripPlanLocalSearchSource = (sourceType) => LOCAL_SOURCE_TYPES.has(sourceType)

export const getTripPlanSuggestionCoordinates = (suggestion) => {
  const latitude = Number(suggestion?.latitude)
  const longitude = Number(suggestion?.longitude)

  if (!Number.isFinite(latitude) || !Number.isFinite(longitude)) {
    return null
  }

  return { latitude, longitude }
}

export const buildTripPlanProviderMetaLine = (subtitle, providerName) => {
  const safeSubtitle = subtitle?.trim()
  if (!safeSubtitle) {
    return null
  }

  const safeProviderName = providerName?.trim()
  if (!safeProviderName) {
    return safeSubtitle
  }

  const providerLower = safeProviderName.toLowerCase()
  const parts = safeSubtitle
    .split('•')
    .map((part) => part.trim())
    .filter((part) => part && part.toLowerCase() !== providerLower)

  return parts.length > 0 ? parts.join(' • ') : null
}

export const buildTripPlanLocationMeta = (suggestion, options = {}) => {
  const sourceType = suggestion?.sourceType || ''
  const savedFavoriteGroupLabel = options.savedFavoriteGroupLabel || t('trips.search.savedPlace')
  const geocodingGroupLabel = options.geocodingGroupLabel || savedFavoriteGroupLabel

  if (isTripPlanSavedFavoriteSource(sourceType)) {
    return {
      groupLabel: savedFavoriteGroupLabel,
      groupKind: 'saved',
      metaLine: suggestion?.subtitle?.trim() || null
    }
  }

  if (sourceType === 'geocoding') {
    return {
      groupLabel: geocodingGroupLabel,
      groupKind: 'saved',
      metaLine: suggestion?.subtitle?.trim() || null
    }
  }

  const providerName = suggestion?.providerName?.trim() || ''
  const providerPrefix = options.providerGroupPrefix ?? t('trips.search.providerPrefix')
  return {
    groupLabel: providerName ? `${providerPrefix}${providerName}` : t('trips.search.provider'),
    groupKind: 'provider',
    metaLine: buildTripPlanProviderMetaLine(suggestion?.subtitle, providerName)
  }
}

export const normalizeTripPlanSearchResult = (result, options = {}) => {
  const fallbackLabel = options.fallbackLabel || t('trips.search.plannedPlaceFallback')
  const title = result?.title?.trim()
  const coordinates = getTripPlanSuggestionCoordinates(result)
  const displayName = title || (coordinates
    ? `${fallbackLabel} (${coordinates.latitude.toFixed(5)}, ${coordinates.longitude.toFixed(5)})`
    : fallbackLabel)
  const { groupLabel, groupKind, metaLine } = buildTripPlanLocationMeta(result, options)

  return {
    ...result,
    displayName,
    groupLabel,
    groupKind,
    metaLine
  }
}

export const useTripPlanLocationSearch = (options = {}) => {
  const tripsStore = useTripsStore()
  const { formatDateDisplay, formatDateTimeDisplay, getTimezone } = useTimezone()
  // A day picked as a date reads as that day; a precise time shows its time
  const formatBound = instant => (zonedParts(instant, getTimezone()).midnight
    ? formatDateDisplay(instant) : formatDateTimeDisplay(instant))
  const periodText = version => (version.validFrom || version.validUntil ? periodLabel(version, t, formatBound) : null)
  const query = ref('')
  const suggestions = ref([])
  const isLoading = ref(false)
  const error = ref('')
  const requestToken = ref(0)
  // Outcome of the external provider leg: 'OK' | 'DISABLED' | 'FAILED'
  const externalStatus = ref('OK')

  const reset = () => {
    query.value = ''
    suggestions.value = []
    isLoading.value = false
    error.value = ''
    externalStatus.value = 'OK'
    requestToken.value += 1
  }

  const search = async (eventOrQuery) => {
    const searchQuery = typeof eventOrQuery === 'string'
      ? eventOrQuery.trim()
      : (eventOrQuery?.query || '').trim()
    error.value = ''

    if (searchQuery.length < 2) {
      suggestions.value = []
      isLoading.value = false
      requestToken.value += 1
      return
    }

    const currentRequestToken = ++requestToken.value
    isLoading.value = true

    try {
      const bias = options.getBias?.()
      const response = await tripsStore.searchPlanLocations(searchQuery, {
        lat: bias?.lat,
        lon: bias?.lon,
        limit: options.limit || 12,
        at: options.getAt?.()
      })

      if (currentRequestToken !== requestToken.value) {
        return
      }

      const results = Array.isArray(response?.results)
        ? response.results
        : (Array.isArray(response) ? response : [])

      suggestions.value = results
        .filter((result) => !(options.excludeSavedFavorites && isTripPlanSavedFavoriteSource(result?.sourceType)))
        .map((result) => {
          const normalized = normalizeTripPlanSearchResult(result, options)
          if (isTripPlanSavedFavoriteSource(result.sourceType)) {
            normalized.metaLine = [normalized.metaLine, periodText(result),
              result.favoriteStatus && result.favoriteStatus !== 'ACTIVE' ? t('favoriteHistory.picker.outsidePeriod') : null].filter(Boolean).join(' · ')
          }
          return normalized
        })

      externalStatus.value = response?.externalStatus || 'OK'

      // An unavailable provider used to look identical to "nothing matched". Say which
      // it is, but only when there is nothing else to show — local matches still win.
      if (suggestions.value.length === 0 && externalStatus.value !== 'OK' && response?.externalMessage) {
        error.value = response.externalMessage
      }
    } catch (searchError) {
      if (currentRequestToken !== requestToken.value) {
        return
      }
      suggestions.value = []
      error.value = formatApiErrorDetail(searchError, t('trips.search.failed'))
    } finally {
      if (currentRequestToken === requestToken.value) {
        isLoading.value = false
      }
    }
  }

  return {
    query,
    suggestions,
    isLoading,
    error,
    externalStatus,
    search,
    reset
  }
}
