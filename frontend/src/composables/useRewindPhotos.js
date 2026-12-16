import { computed, getCurrentScope, onScopeDispose, ref } from 'vue'
import { useImmichStore } from '@/stores/immich'
import { imageService } from '@/utils/imageService'

export const REWIND_PHOTO_BUDGET_MS = 90_000
export const REWIND_PREVIEW_TIMEOUT_MS = 20_000
const AFTER_ARRIVAL_MS = 48 * 60 * 60 * 1000

const normalizePhoto = (photo) => ({
  ...photo,
  previewUrl: photo.previewUrl?.replace(/^\/api\/v1/, '') || null,
  thumbnailUrl: photo.thumbnailUrl?.replace(/^\/api\/v1/, '') || null
})

const runPool = async (tasks, concurrency, run, active) => {
  let next = 0
  await Promise.all(Array.from({ length: Math.min(concurrency, tasks.length) }, async () => {
    while (active() && next < tasks.length) await run(tasks[next++])
  }))
}

const verifyPhotoDecodes = async (url) => {
  const image = new Image()
  if (typeof image.decode === 'function') {
    image.src = url
    await image.decode()
  } else {
    await new Promise((resolve, reject) => {
      image.onload = resolve
      image.onerror = reject
      image.src = url
    })
  }
}

export const useRewindPhotos = () => {
  const immichStore = useImmichStore()
  const phase = ref('idle')
  const chapterPhotos = ref(null)
  const urls = ref(new Map())
  const sceneStatus = ref(new Map())
  const searches = ref([])
  const previews = ref([])
  const progress = computed(() => {
    const tasks = [...searches.value, ...previews.value]
    return { done: tasks.filter(task => task.status === 'done' || task.status === 'failed').length, total: tasks.length }
  })
  let generation = 0
  let budgetTimer = null
  let searchWork = null
  let previewWork = null
  let configured = false
  let scenes = []
  let readyScenes = 2
  const cancelPreviews = new Set()

  const startBudget = () => {
    clearTimeout(budgetTimer)
    budgetTimer = setTimeout(() => {
      if (phase.value !== 'ready' && phase.value !== 'unconfigured') phase.value = 'stalled'
    }, REWIND_PHOTO_BUDGET_MS)
  }

  const reset = () => {
    generation += 1
    clearTimeout(budgetTimer)
    budgetTimer = null
    cancelPreviews.forEach(cancel => cancel())
    urls.value.forEach(url => imageService.revokeBlobUrl(url))
    urls.value = new Map()
    sceneStatus.value = new Map()
    chapterPhotos.value = null
    searches.value = []
    previews.value = []
    scenes = []
    configured = false
    searchWork = null
    previewWork = null
    phase.value = 'idle'
  }

  const resumeSearches = () => {
    if (searchWork) return searchWork
    const token = generation
    const active = () => token === generation
    searchWork = (async () => {
      try {
        if (!configured) {
          await immichStore.fetchConfig()
          if (!active()) return
          if (!immichStore.isConfigured) {
            phase.value = 'unconfigured'
            chapterPhotos.value = searches.value.map(() => [])
            searches.value = []
            clearTimeout(budgetTimer)
            return
          }
          configured = true
        }
        await runPool(searches.value.filter(task => task.status === 'pending'), 3, async (task) => {
          task.status = 'loading'
          for (let attempt = 0; attempt < 2 && active(); attempt += 1) {
            try {
              const trip = task.trip
              const endMs = Date.parse(trip.endTime) + (trip.kind === 'JOURNEY' ? 0 : AFTER_ARRIVAL_MS)
              const result = await immichStore.searchPhotos({ startDate: trip.startTime, endDate: new Date(endMs).toISOString() })
              if (!active()) return
              task.photos = (Array.isArray(result?.photos) ? result.photos : []).filter(Boolean).map(normalizePhoto)
              task.status = 'done'
              return
            } catch {
              if (!active()) return
              if (attempt === 1) task.status = 'failed'
            }
          }
        }, active)
        if (!active()) return
        if (searches.value.some(task => task.status === 'failed')) {
          if (phase.value !== 'stalled') phase.value = 'failed'
        } else if (searches.value.every(task => task.status === 'done')) {
          if (phase.value !== 'stalled') phase.value = 'loading'
          chapterPhotos.value = searches.value.map(task => task.photos)
        }
      } catch {
        if (active() && phase.value !== 'stalled') phase.value = 'failed'
      }
    })().finally(() => { if (active()) searchWork = null })
    return searchWork
  }

  const search = (trips) => {
    reset()
    searches.value = trips.map(trip => ({ trip, status: 'pending', photos: null }))
    phase.value = 'searching'
    startBudget()
    return resumeSearches()
  }

  // shortcut: imageService has no abort signal; cancel transport here when it accepts one.
  const loadPreview = (photo, token) => new Promise((resolve) => {
    let settled = false
    let ownedUrl = null
    const finish = (result) => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      cancelPreviews.delete(cancel)
      if (ownedUrl && ownedUrl !== result) imageService.revokeBlobUrl(ownedUrl)
      ownedUrl = null
      resolve(result)
    }
    const cancel = () => finish(null)
    const timer = setTimeout(cancel, REWIND_PREVIEW_TIMEOUT_MS)
    cancelPreviews.add(cancel)
    ;(async () => {
      try {
        const url = await imageService.loadAuthenticatedImage(photo.previewUrl || photo.thumbnailUrl)
        if (settled || token !== generation) {
          imageService.revokeBlobUrl(url)
          return
        }
        ownedUrl = url
        await verifyPhotoDecodes(url)
        if (!settled) finish(token === generation ? url : null)
      } catch {
        finish(null)
      }
    })()
  })

  const updateSceneStatus = () => {
    const statuses = new Map(previews.value.map(task => [task.photo.id, task.status]))
    sceneStatus.value = new Map(scenes.map(scene => [scene.index, scene.ids.every(id => statuses.get(id) === 'done' || statuses.get(id) === 'failed') ? 'done' : 'loading']))
    const first = scenes.filter(scene => scene.ids.length > 0).slice(0, readyScenes)
    if (phase.value !== 'stalled' && phase.value !== 'failed' && first.every(scene => sceneStatus.value.get(scene.index) === 'done')) phase.value = 'ready'
  }

  const resumePreviews = () => {
    if (previewWork) return previewWork
    const token = generation
    const active = () => token === generation
    updateSceneStatus()
    previewWork = runPool(previews.value.filter(task => task.status === 'pending'), 4, async (task) => {
      task.status = 'loading'
      for (let attempt = 0; attempt < 2 && active(); attempt += 1) {
        const url = await loadPreview(task.photo, token)
        if (!active()) {
          if (url) imageService.revokeBlobUrl(url)
          return
        }
        if (url) {
          urls.value = new Map(urls.value).set(task.photo.id, url)
          task.status = 'done'
          break
        }
        if (attempt === 1) task.status = 'failed'
      }
      if (active()) updateSceneStatus()
    }, active).finally(() => { if (active()) previewWork = null })
    return previewWork
  }

  const preload = (filmScenes, options = {}) => {
    if (previewWork) return previewWork
    if (phase.value === 'unconfigured') {
      sceneStatus.value = new Map(filmScenes.map(scene => [scene.index, 'done']))
      return Promise.resolve()
    }
    readyScenes = options.readyScenes ?? 2
    const photos = new Map()
    scenes = filmScenes.map(scene => {
      const eligible = (scene.photos || []).filter(photo => photo?.id && (photo.previewUrl || photo.thumbnailUrl))
      eligible.forEach(photo => photos.set(photo.id, photo))
      return { index: scene.index, ids: eligible.map(photo => photo.id) }
    })
    previews.value = [...photos.values()].map(photo => ({ photo, status: urls.value.has(photo.id) ? 'done' : 'pending' }))
    if (phase.value !== 'stalled') phase.value = 'loading'
    return resumePreviews()
  }

  const keepWaiting = () => {
    startBudget()
    const token = generation
    if (chapterPhotos.value === null) {
      phase.value = 'searching'
      const retry = () => {
        if (token !== generation) return
        searches.value.forEach(task => { if (task.status === 'failed') task.status = 'pending' })
        phase.value = 'searching'
        return resumeSearches()
      }
      return searchWork ? searchWork.then(retry) : retry()
    }
    phase.value = 'loading'
    const retry = () => {
      if (token !== generation) return
      previews.value.forEach(task => { if (task.status === 'failed') task.status = 'pending' })
      phase.value = 'loading'
      return resumePreviews()
    }
    return previewWork ? previewWork.then(retry) : retry()
  }

  if (getCurrentScope()) onScopeDispose(reset)
  return { phase, progress, chapterPhotos, urls, sceneStatus, search, preload, keepWaiting, reset }
}
