import { defineStore } from 'pinia'
import apiService from '@/utils/apiService'
import { normalizeApiError } from '@/utils/apiErrorDetail'
import { normalizePhoto } from '@/stores/immich'

/** At most this many photo requests (previews and thumbnails) run at once across the page. */
export const PHOTO_CONCURRENCY = 2
/** The most photos "See all photos" shows for one memory. */
export const ALL_PHOTOS_LIMIT = 500

/** Runs tasks with at most {@code limit} in flight, in the order they were queued. */
export const createLimiter = (limit) => {
  let running = 0
  const queue = []
  const next = () => {
    if (running >= limit || queue.length === 0) return
    running++
    const { task, resolve, reject } = queue.shift()
    Promise.resolve().then(task).then(resolve, reject).finally(() => {
      running--
      next()
    })
  }
  return (task) => new Promise((resolve, reject) => {
    queue.push({ task, resolve, reject })
    next()
  })
}

export const photoLimiter = createLimiter(PHOTO_CONCURRENCY)

export const useMemoriesStore = defineStore('memories', {
  state: () => ({
    edition: null,
    loading: false,
    error: null,
    hidden: [],
    hiddenLoading: false
  }),

  actions: {
    /** Loads an edition by its Sunday, or the current one. */
    async fetchEdition(editionDate = null) {
      this.loading = true
      this.error = null
      try {
        this.edition = await apiService.get('/memories', editionDate ? { edition: editionDate } : {},
          { redirectOnServerError: false })
        return this.edition
      } catch (error) {
        this.error = normalizeApiError(error)
        this.edition = null
        return null
      } finally {
        this.loading = false
      }
    },

    async fetchHidden() {
      this.hiddenLoading = true
      try {
        this.hidden = await apiService.get('/memories/hidden', {}, { redirectOnServerError: false })
        return this.hidden
      } finally {
        this.hiddenLoading = false
      }
    },

    /** Saves one hide target of a card; returns the saved rule. */
    async hide(target) {
      const rule = await apiService.post('/memories/hidden', {
        kind: target.kind,
        subjectKey: target.subjectKey,
        label: target.label,
        dateFrom: target.dateFrom || null,
        dateTo: target.dateTo || null
      })
      this.hidden = [rule, ...this.hidden.filter(existing => existing.id !== rule.id)]
      return rule
    },

    async unhide(id) {
      await apiService.delete(`/memories/hidden/${id}`)
      this.hidden = this.hidden.filter(rule => rule.id !== id)
    },

    /**
     * Up to {@code limit} photos of a card's photo window, through the shared limiter, with how many the preview
     * found and whether that is all of them.
     */
    async fetchPhotos(window, limit = 3) {
      if (!window?.start || !window?.end) return { photos: [], found: 0, complete: true }
      const payload = await photoLimiter(() => apiService.get('/memories/photos',
        { start: window.start, end: window.end, limit }, { redirectOnServerError: false }))
      // Photo URLs come with the /api/v1 prefix the API service adds itself.
      const photos = Array.isArray(payload?.photos) ? payload.photos.map(normalizePhoto) : []
      return { photos, found: payload?.found ?? photos.length, complete: payload?.complete !== false }
    },

    /** Every photo of a card's photo window, oldest first, for the photo viewer. Only asked for on demand. */
    async fetchAllPhotos(window) {
      const payload = await apiService.get('/integrations/immich/photos/search',
        { from: window.start, to: window.end, limit: ALL_PHOTOS_LIMIT }, { redirectOnServerError: false })
      return (Array.isArray(payload?.photos) ? payload.photos : [])
        .map(normalizePhoto)
        .sort((first, second) => String(first.takenAt || '').localeCompare(String(second.takenAt || '')))
    }
  }
})
