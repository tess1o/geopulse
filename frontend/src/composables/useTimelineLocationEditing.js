import { ref } from 'vue'
import { useConfirm } from 'primevue/useconfirm'
import { useToast } from 'primevue/usetoast'
import { useFavoriteEditor } from '@/composables/useFavoriteEditor'
import { useFavoritesStore } from '@/stores/favorites'
import { useGeocodingStore } from '@/stores/geocoding'
import { useTimelineStore } from '@/stores/timeline'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'
import { t } from '@/locales'

const findFavoriteById = (favoritePlaces, favoriteId) => {
  const points = favoritePlaces?.points || []
  const areas = favoritePlaces?.areas || []
  return [...points, ...areas].find((favorite) => String(favorite.id) === String(favoriteId)) || null
}

/** When a stay starts and ends, ISO instants. */
const stayBounds = (stay) => {
  const start = stay.timestamp || stay.startTime
  const end = stay.endTime || new Date(new Date(start).getTime() + (stay.stayDuration ?? 0) * 1000).toISOString()
  return { start: new Date(start).toISOString(), end, latitude: stay.latitude, longitude: stay.longitude }
}

/**
 * Renaming the place of a timeline stay.
 *
 * @param options.onFavoriteSaved  after a favorite changed, with the dialog data
 * @param options.onGeocodingSaved after a geocoded place changed
 * @param options.onCorrectionSaved after only one visit was renamed: the saved correction, to follow its rebuild
 */
export function useTimelineLocationEditing(options = {}) {
  const confirm = useConfirm()
  const toast = useToast()
  const favoritesStore = useFavoritesStore()
  const geocodingStore = useGeocodingStore()
  const timelineStore = useTimelineStore()

  // The stay a favorite rename started from: the dialog offers to rename only it, or it and the later visits
  const renameVisit = ref(null)

  const showGeocodingEditDialog = ref(false)
  const editGeocodingData = ref(null)

  const {
    showDialog: showFavoriteDialog,
    selectedFavorite,
    openEditor: openFavoriteEditor,
    closeEditor: closeFavoriteEditor,
    handleSave: saveFavorite,
    withTimelineRegeneration,
    timelineRegenerationVisible,
    timelineRegenerationType,
    currentJobId,
    jobProgress
  } = useFavoriteEditor()

  const closeGeocodingDialog = () => {
    showGeocodingEditDialog.value = false
    editGeocodingData.value = null
  }

  /** Names only this visit: a correction that keeps the stay's favorite and gives the visit its own name. */
  const renameOnlyVisit = async (data) => {
    const visit = renameVisit.value
    if (!visit) return
    const result = await timelineStore.saveCorrections({
      op: 'SET_PLACE',
      anchorStart: visit.start,
      anchorEnd: visit.end,
      affectedFrom: visit.start,
      affectedTo: visit.end,
      payload: { favoriteId: data.id, latitude: visit.latitude, longitude: visit.longitude, locationName: data.name.trim(), locationNameCustom: true }
    })
    await options.onCorrectionSaved?.({ ...result, operation: 'create' })
  }

  const handleFavoriteDialogSave = async (data) => {
    await saveFavorite(data, {
      onSuccess: async () => {
        await options.onFavoriteSaved?.(data)
      },
      onVisitRename: renameOnlyVisit
    })
  }

  /** Opens the editor on a version chosen in the place's history, without a visit to rename. */
  const openFavoriteVersionEditor = async (version) => {
    const versionId = typeof version === 'object' ? version.id : version
    let favorite = findFavoriteById(favoritesStore.favoritePlaces, versionId)
    if (!favorite) {
      await favoritesStore.fetchFavoritePlaces()
      favorite = findFavoriteById(favoritesStore.favoritePlaces, versionId)
    }
    if (!favorite) return
    renameVisit.value = null
    openFavoriteEditor({ ...favorite, initialScope: version.initialScope })
  }

  const handleSaveGeocoding = async (updatedData) => {
    if (!editGeocodingData.value?.id) return

    const oldGeocodingId = editGeocodingData.value.id
    try {
      const updated = await geocodingStore.updateGeocodingResult(oldGeocodingId, updatedData)
      await options.onGeocodingSaved?.(oldGeocodingId, updated)

      toast.add({
        severity: 'success',
        summary: 'Updated',
        detail: 'Stay location name updated successfully.',
        life: 3000
      })

      closeGeocodingDialog()
    } catch (error) {
      console.error('Failed to update geocoding result from timeline:', error)
      toast.add({
        severity: 'error',
        summary: 'Update Failed',
        detail: formatApiErrorDetail(error, 'Failed to update stay location'),
        life: 5000
      })
    }
  }

  const openFavoriteRenameDialog = async (stayItem) => {
    let favorite = findFavoriteById(favoritesStore.favoritePlaces, stayItem.favoriteId)

    if (!favorite) {
      await favoritesStore.fetchFavoritePlaces()
      favorite = findFavoriteById(favoritesStore.favoritePlaces, stayItem.favoriteId)
    }

    if (!favorite) {
      toast.add({
        severity: 'error',
        summary: 'Favorite Not Found',
        detail: 'Could not load favorite details for this stay.',
        life: 4000
      })
      return
    }

    renameVisit.value = stayBounds(stayItem)
    openFavoriteEditor({ ...favorite })
  }

  const openGeocodingRenameDialog = async (stayItem) => {
    try {
      const geocoding = await geocodingStore.getGeocodingResult(stayItem.geocodingId)
      editGeocodingData.value = {
        id: geocoding?.id ?? stayItem.geocodingId,
        displayName: geocoding?.displayName ?? stayItem.locationName ?? '',
        city: geocoding?.city ?? stayItem.city ?? '',
        country: geocoding?.country ?? stayItem.country ?? '',
        latitude: geocoding?.latitude ?? stayItem.latitude,
        longitude: geocoding?.longitude ?? stayItem.longitude,
        providerName: geocoding?.providerName || 'Unknown'
      }
      showGeocodingEditDialog.value = true
    } catch (error) {
      console.error('Failed to load geocoding details for stay rename:', error)
      toast.add({
        severity: 'error',
        summary: 'Unable to Rename',
        detail: formatApiErrorDetail(error, 'Could not load geocoding details'),
        life: 5000
      })
    }
  }

  const handleRenameStay = (stayItem) => {
    if (!stayItem?.favoriteId && !stayItem?.geocodingId) {
      return
    }

    // The favorite editor itself asks which visits the new name is for, starting with this visit only
    if (stayItem.favoriteId) {
      openFavoriteRenameDialog(stayItem)
      return
    }

    const locationName = stayItem.locationName || 'this location'

    confirm.require({
      header: t('timeline.locationEdit.renameStayHeader'),
      message: t('timeline.locationEdit.renameStayMessage', { name: locationName }),
      icon: 'pi pi-exclamation-triangle',
      accept: () => {
        openGeocodingRenameDialog(stayItem)
      }
    })
  }

  return {
    showFavoriteDialog,
    selectedFavorite,
    openFavoriteEditor,
    closeFavoriteEditor,
    handleFavoriteDialogSave,
    withTimelineRegeneration,
    timelineRegenerationVisible,
    timelineRegenerationType,
    currentJobId,
    jobProgress,
    showGeocodingEditDialog,
    editGeocodingData,
    closeGeocodingDialog,
    handleSaveGeocoding,
    handleRenameStay,
    renameVisit,
    openFavoriteVersionEditor
  }
}
