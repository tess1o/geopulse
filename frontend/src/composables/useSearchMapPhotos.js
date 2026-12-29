import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { normalizePhoto, useImmichStore } from '@/stores/immich'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'

const MAX_RANGE_DAYS = 31
const MAX_PARALLEL_REQUESTS = 3

/** Joins neighbouring days (newest first) so a run of days takes one Immich search. */
function toRanges(days) {
  const ranges = []
  for (const day of days) {
    const range = ranges.at(-1)
    if (range && range.length < MAX_RANGE_DAYS && range.at(-1).startUtc === day.endUtc) range.push(day)
    else ranges.push([day])
  }
  return ranges
}

/**
 * Immich photos of the days on the search map. Nothing is requested until the photo layer is enabled, and each day
 * is loaded once. A day that failed is tried again when the shown days change or the layer is switched on again.
 *
 * @param {Object} options
 * @param {Ref<Array>} options.days - search days ({ date, startUtc, endUtc }), newest first
 * @param {Ref<boolean>} options.enabled - whether the photo layer is on
 */
export function useSearchMapPhotos({ days, enabled }) {
  const { t } = useI18n()
  const immich = useImmichStore()
  const byDate = shallowRef(new Map())
  const pending = new Set()
  const requests = ref(0)
  const photosError = ref('')

  const photos = computed(() => days.value.flatMap(day => byDate.value.get(day.date) || []))
  const photosLoading = computed(() => requests.value > 0)

  async function loadRange(range) {
    try {
      const response = await immich.searchPhotos({ startDate: range.at(-1).startUtc, endDate: range[0].endUtc })
      const loaded = (response?.photos || []).map(normalizePhoto)
      const updated = new Map(byDate.value)
      for (const day of range) {
        // The search includes its end, which already belongs to the next day.
        updated.set(day.date, loaded.filter(photo => {
          const takenAt = Date.parse(photo.takenAt)
          return takenAt >= Date.parse(day.startUtc) && takenAt < Date.parse(day.endUtc)
        }))
      }
      byDate.value = updated
    } catch (error) {
      photosError.value = formatApiErrorDetail(error, t('maps.timelineMap.immichError.fetchDetailFallback'))
    } finally {
      range.forEach(day => pending.delete(day.date))
    }
  }

  watch([days, enabled], async () => {
    if (!enabled.value) return
    const missing = days.value.filter(day => !byDate.value.has(day.date) && !pending.has(day.date))
    photosError.value = ''
    if (!missing.length) return
    missing.forEach(day => pending.add(day.date))
    const queue = toRanges(missing)
    requests.value++
    const work = async () => {
      while (queue.length) await loadRange(queue.shift())
    }
    await Promise.all(Array.from({ length: Math.min(MAX_PARALLEL_REQUESTS, queue.length) }, work))
    requests.value--
  }, { immediate: true })

  return { photos, photosLoading, photosError }
}
