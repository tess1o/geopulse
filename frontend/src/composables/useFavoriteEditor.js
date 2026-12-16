import {areaGeometryKey, areaPayload, getAreaPolygonLngLat} from '@/maps/favoritesManagement/shared/favoritesManagementGeometry'
import { useI18n } from 'vue-i18n'
import { ref } from 'vue'
import { useToast } from 'primevue/usetoast'
import { useFavoritesStore } from '@/stores/favorites'
import { useTimelineRegeneration } from '@/composables/useTimelineRegeneration'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'
import { useFavoriteHistoryFormat } from '@/composables/useFavoriteHistoryFormat'

/**
 * Composable for editing favorite locations.
 * Encapsulates all the logic for:
 * - Dialog state management
 * - Original bounds tracking (for AREA favorites)
 * - Detecting bounds changes
 * - Deciding between timeline regeneration vs simple update
 * 
 * @returns {Object} Editor state and methods
 */
export function useFavoriteEditor() {
  const toast = useToast()
  const { t } = useI18n()
  const favoritesStore = useFavoritesStore()
  const { errorText } = useFavoriteHistoryFormat()
  const recoverConflict = async (error) => {
    if (!selectedFavorite.value) return
    selectedFavorite.value.editorError = errorText(error)
    selectedFavorite.value.fieldErrors = Object.fromEntries((error.violations || []).map(violation =>
      [violation.field?.split('.').at(-1), violation.detail || errorText(error)]))
    if (error?.code !== 'FAVORITE_HISTORY_CHANGED') return
    try {
      await favoritesStore.fetchFavoritePlaces()
      const fresh = favoritesStore.getFavoriteById(Number(selectedFavorite.value?.id))
      if (fresh && selectedFavorite.value) Object.assign(selectedFavorite.value, {
        historyRevision: fresh.historyRevision, validFrom: fresh.validFrom, validUntil: fresh.validUntil,
        latitude: fresh.latitude, longitude: fresh.longitude, originalDefinition: fresh
      })
      else if (selectedFavorite.value) selectedFavorite.value.invalid = true
      if (fresh?.type === 'AREA') originalBounds.value = areaGeometryKey(fresh)
    } catch { /* Keep the draft and its original revision until a reload succeeds. */ }
  }

  // Dialog state
  const showDialog = ref(false)
  const selectedFavorite = ref(null)
  const originalBounds = ref(null)

  // Timeline regeneration (from inner composable)
  const {
    timelineRegenerationVisible,
    timelineRegenerationType,
    currentJobId,
    jobProgress,
    withTimelineRegeneration
  } = useTimelineRegeneration()

  /**
   * Open the edit dialog for a favorite
   * @param {Object} favorite - The favorite to edit (must include id, name, type, and bounds if AREA)
   */
  const openEditor = (favorite) => {
    selectedFavorite.value = JSON.parse(JSON.stringify(favorite))

    // Store original bounds for comparison (only for AREA favorites)
    if (favorite.type === 'AREA') {
      originalBounds.value = areaGeometryKey(favorite)
    } else {
      originalBounds.value = null
    }

    showDialog.value = true
  }

  /**
   * Close the edit dialog and reset state
   */
  const closeEditor = () => {
    showDialog.value = false
    selectedFavorite.value = null
    originalBounds.value = null
  }

  /**
   * Check if bounds have changed from the original
   * @param {Object|null} newBounds - The new bounds object
   * @returns {boolean} True if bounds changed
   */
  const hasBoundsChanged = (newBounds) => {
    if (!newBounds || !originalBounds.value) return false

    return areaGeometryKey(newBounds) !== originalBounds.value
  }

  /**
   * Handle saving the edited favorite, for the visits the dialog's scope chose:
   * - 'version': this version, for all its visits. A new location regenerates the timeline; a new name does not.
   * - 'from': a new version with these details from `effectiveFrom` on; earlier visits keep this version.
   * - 'visit': only the visit the edit started from, through `options.onVisitRename`.
   *
   * @param {Object} updatedData - The updated favorite data from the dialog
   * @param {Object} options - Optional callbacks
   * @param {Function} options.onSuccess - Called after successful save
   * @param {Function} options.onVisitRename - Names only the visit; receives the dialog data
   */
  const handleSave = async (updatedData, options = {}) => {
    const isArea = updatedData.type === 'AREA'
    // Prepare bounds if it's an area favorite
    const bounds = isArea ? areaPayload(updatedData) : null

    // Capture values to avoid closure issues
    const favoriteId = updatedData.id
    const favoriteName = updatedData.name
    const city = updatedData.city
    const country = updatedData.country
    const position = updatedData.position || null

    // Check if bounds changed
    const boundsChanged = hasBoundsChanged(bounds)
    const done = () => {
      showDialog.value = false
      options.onSuccess?.()
    }

    if (updatedData.scope === 'visit') {
      try {
        // The visit's correction reports its own progress and result
        await options.onVisitRename?.(updatedData)
        showDialog.value = false
      } catch (error) {
        toast.add({ severity: 'error', summary: t('common.error'),
          detail: errorText(error), life: 5000 })
      }
      return
    }

    if (updatedData.scope === 'from') {
      const ring = boundsChanged ? getAreaPolygonLngLat(updatedData) : null
      const change = {
        effectiveFrom: updatedData.effectiveFrom,
        name: favoriteName,
        // Sent as edited: the server keeps the current city or country only when one is absent, not when it was cleared
        city,
        country,
        expectedRevision: updatedData.historyRevision,
        ...(position || {}),
        ...(ring ? { geometry: { type: 'Polygon', coordinates: [ring] } } : {})
      }
      await withTimelineRegeneration(
        () => favoritesStore.splitFavorite(favoriteId, change), {
          modalType: 'favorite',
          successMessage: t('favoritesGeocodingDialogs.editFavorite.toastChangedFrom', { name: favoriteName }),
          errorMessage: t('favoritesGeocodingDialogs.editFavorite.toastFailed'),
          errorFormatter: errorText,
          onError: recoverConflict,
          onSuccess: done
        })
      return
    }

    const editOptions = { position, expectedRevision: updatedData.historyRevision }
    if (boundsChanged || position) {
      // A new location changes which visits the version names: use timeline regeneration flow
      await withTimelineRegeneration(
        () => favoritesStore.editFavorite(favoriteId, favoriteName, city, country, bounds, editOptions), {
          modalType: 'favorite',
          successMessage: t('favoritesGeocodingDialogs.editFavorite.toastUpdatedRegenerating', { name: favoriteName }),
          errorMessage: t('favoritesGeocodingDialogs.editFavorite.toastFailed'),
          errorFormatter: errorText,
          onError: recoverConflict,
          onSuccess: done
        })
    } else {
      // No location change: simple update
      try {
        await favoritesStore.editFavorite(favoriteId, favoriteName, city, country, bounds, editOptions)
        toast.add({
          severity: 'success',
          summary: t('common.success'),
          detail: t('favoritesGeocodingDialogs.editFavorite.toastUpdated', { name: favoriteName }),
          life: 3000
        })
        done()
      } catch (error) {
        await recoverConflict(error)
        console.error('Error updating favorite:', error)
        toast.add({
          severity: 'error',
          summary: t('common.error'),
          detail: errorText(error),
          life: 5000
        })
      }
    }
  }

  return {
    // Dialog state
    showDialog,
    selectedFavorite,

    // Methods
    openEditor,
    closeEditor,
    handleSave,

    // Timeline regeneration modal state (for parent to render)
    withTimelineRegeneration,
    timelineRegenerationVisible,
    timelineRegenerationType,
    currentJobId,
    jobProgress
  }
}
