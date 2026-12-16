import { computed, onBeforeUnmount, ref, unref, watch } from 'vue'
import { selectJourneyPhotos, selectPlacePhotos, selectTripPhotos } from '@/utils/photoMemoryCuration'
import { TRIP_FOLLOW_MS, buildJourneyPhases, buildTripPhases } from '@/maps/shared/cinematicCamera'

export const CINEMATIC_SCENE_DURATIONS = Object.freeze({
  intro: 3000,
  overview: 3000,
  place: 4000,
  closing: 4000
})
// The replay API returns one chapter per active month (or per seven days of a month), so the film covers them all.
export const MAX_CINEMATIC_TRIPS = 12
// Every photo stays on screen at least this long; a scene with more photos lasts longer instead of rushing them.
export const PHOTO_DWELL_MS = 1600
// A place with photos stays on screen longer.
export const PLACE_PHOTOS_EXTRA_MS = 2000
// A place's photos play from the camera's arrival (40 % in) until just before the scene ends.
export const PLACE_PHOTO_WINDOW = Object.freeze({ start: 0.4, end: 0.95 })
// A journey travels there and back in these times; the stay in between lasts as long as its photos need.
export const JOURNEY_OUTBOUND_MS = 3000
export const JOURNEY_RETURN_MS = 1800
export const JOURNEY_STAY_MS = 4000
// The stay's photos start once the camera has settled over the destination.
export const JOURNEY_STAY_PHOTO_START = 0.15

export const isValidRewindPlace = (place) => {
  const [latitude, longitude] = Array.isArray(place?.coordinates) ? place.coordinates : []
  return Number.isFinite(latitude) && latitude >= -90 && latitude <= 90
    && Number.isFinite(longitude) && longitude >= -180 && longitude <= 180
}

const byStartTime = (first, second) => String(first.trip.startTime).localeCompare(String(second.trip.startTime))

/** A journey to somewhere: there, a stay with its photos, and back. Other trips draw their route as one. */
export const isDestinationJourney = (trip) => trip?.kind === 'JOURNEY' && Number.isFinite(trip?.destination?.latitude)
  && Number.isFinite(trip?.destination?.longitude)

// Home is where most journeys left from; a single trip that ends there does not collect the photos taken at home.
const homeNameOf = (trips) => {
  const counts = new Map()
  trips.filter((trip) => trip?.kind === 'JOURNEY' && trip.originName)
    .forEach((trip) => counts.set(trip.originName, (counts.get(trip.originName) || 0) + 1))
  return [...counts.entries()].sort((first, second) => second[1] - first[1])[0]?.[0] || null
}

const tripScene = (trip, photos) => {
  if (isDestinationJourney(trip)) {
    const stayMs = Math.max(JOURNEY_STAY_MS, Math.ceil(photos.length * PHOTO_DWELL_MS / (1 - JOURNEY_STAY_PHOTO_START)))
    const phases = buildJourneyPhases({
      outboundMs: Number.isInteger(trip.arrivalPathIndex) ? JOURNEY_OUTBOUND_MS : 0,
      stayMs,
      returnMs: Number.isInteger(trip.departurePathIndex) ? JOURNEY_RETURN_MS : 0
    })
    return { type: 'journey', durationMs: phases.durationMs, phases, trip, photos }
  }
  const phases = buildTripPhases({ followMs: Math.max(TRIP_FOLLOW_MS, photos.length * PHOTO_DWELL_MS) })
  return { type: 'trip', durationMs: phases.durationMs, phases, trip, photos }
}

/**
 * The film's trips in date order, each with its own photos; a photo is used by one scene only. `chapterPhotos`
 * holds the photos found for each trip's own time window (same order as `trips`); without it every trip picks from
 * `photos`.
 */
const selectFilmTrips = (trips, photos, chapterPhotos, usedPhotoIds) => {
  const homeName = homeNameOf(trips)
  return trips.map((trip, index) => ({ trip, candidates: Array.isArray(chapterPhotos) ? (chapterPhotos[index] || []) : photos }))
    .sort(byStartTime)
    .slice(0, MAX_CINEMATIC_TRIPS)
    .map(({ trip, candidates }) => {
      const tripPhotos = trip?.kind === 'JOURNEY'
        ? selectJourneyPhotos(trip, candidates, usedPhotoIds)
        : selectTripPhotos(trip, candidates, usedPhotoIds, { homeName })
      tripPhotos.forEach((photo) => usedPhotoIds.add(photo.id))
      return { trip, photos: tripPhotos }
    })
}

export const buildCinematicStory = ({ trips = [], topPlaces = [], photos = [], chapterPhotos = null }) => {
  const usedPhotoIds = new Set()
  const tripScenes = selectFilmTrips(trips, photos, chapterPhotos, usedPhotoIds)
    .map(({ trip, photos: tripPhotos }) => tripScene(trip, tripPhotos))
  const placeScenes = tripScenes.length === 0
    ? topPlaces.filter(isValidRewindPlace).slice(0, 5).map((place) => {
        const placePhotos = selectPlacePhotos(place, photos, usedPhotoIds)
        placePhotos.forEach((photo) => usedPhotoIds.add(photo.id))
        const photoWindow = PLACE_PHOTO_WINDOW.end - PLACE_PHOTO_WINDOW.start
        return {
          type: 'place',
          durationMs: Math.max(
            CINEMATIC_SCENE_DURATIONS.place + (placePhotos.length > 0 ? PLACE_PHOTOS_EXTRA_MS : 0),
            Math.ceil(placePhotos.length * PHOTO_DWELL_MS / photoWindow)
          ),
          place,
          photos: placePhotos
        }
      })
    : []
  const scenes = [
    { type: 'intro', durationMs: CINEMATIC_SCENE_DURATIONS.intro },
    { type: 'overview', durationMs: CINEMATIC_SCENE_DURATIONS.overview },
    ...tripScenes,
    ...placeScenes,
    { type: 'closing', durationMs: CINEMATIC_SCENE_DURATIONS.closing }
  ]

  let startMs = 0
  return scenes.map((scene, index) => {
    const timedScene = { ...scene, index, startMs, endMs: startMs + scene.durationMs }
    startMs = timedScene.endMs
    return timedScene
  })
}

/**
 * The film clock. It runs only while `ready`; `hold` also stops it (e.g. while a scene's photos load) but, unlike
 * `ready`, does not stop the viewer from pressing play.
 */
export const useCinematicRewind = ({ story, ready = true, hold = false } = {}) => {
  const elapsedMs = ref(0)
  const isPlaying = ref(false)
  const buffering = ref(false)
  let animationFrameId = null
  let lastFrameTimestamp = null

  const scenes = computed(() => unref(story) || [])
  const totalDurationMs = computed(() => scenes.value.at(-1)?.endMs || 0)
  const currentSceneIndex = computed(() => {
    if (!scenes.value.length) return -1
    const index = scenes.value.findIndex((scene) => elapsedMs.value < scene.endMs)
    return index === -1 ? scenes.value.length - 1 : index
  })
  const currentScene = computed(() => scenes.value[currentSceneIndex.value] || null)
  const sceneProgress = computed(() => {
    const scene = currentScene.value
    if (!scene?.durationMs) return 0
    return Math.max(0, Math.min(1, (elapsedMs.value - scene.startMs) / scene.durationMs))
  })
  const progressRatio = computed(() => totalDurationMs.value > 0 ? elapsedMs.value / totalDurationMs.value : 0)

  const cancelFrame = () => {
    if (animationFrameId !== null && typeof window !== 'undefined') {
      window.cancelAnimationFrame(animationFrameId)
    }
    animationFrameId = null
  }

  const tick = (timestamp) => {
    if (!isPlaying.value) return
    if (lastFrameTimestamp === null || buffering.value || !unref(ready) || unref(hold)) {
      lastFrameTimestamp = timestamp
    } else {
      elapsedMs.value = Math.min(totalDurationMs.value, elapsedMs.value + Math.max(0, timestamp - lastFrameTimestamp))
      lastFrameTimestamp = timestamp
    }

    if (elapsedMs.value >= totalDurationMs.value) {
      isPlaying.value = false
      lastFrameTimestamp = null
      cancelFrame()
      return
    }
    animationFrameId = window.requestAnimationFrame(tick)
  }

  const play = () => {
    if (!unref(ready) || totalDurationMs.value <= 0 || isPlaying.value) return
    if (elapsedMs.value >= totalDurationMs.value) elapsedMs.value = 0
    isPlaying.value = true
    lastFrameTimestamp = null
    animationFrameId = window.requestAnimationFrame(tick)
  }

  const pause = () => {
    isPlaying.value = false
    lastFrameTimestamp = null
    cancelFrame()
  }

  const seekToMs = (value) => {
    elapsedMs.value = Math.max(0, Math.min(totalDurationMs.value, Number(value) || 0))
    lastFrameTimestamp = null
  }
  const seekToRatio = (ratio) => seekToMs((Number(ratio) || 0) * totalDurationMs.value)
  const restart = () => {
    seekToMs(0)
    play()
  }
  const nextScene = () => {
    const next = scenes.value[Math.min(currentSceneIndex.value + 1, scenes.value.length - 1)]
    if (next) seekToMs(next.startMs)
  }
  const previousScene = () => {
    const current = currentScene.value
    const targetIndex = current && elapsedMs.value - current.startMs > 800
      ? currentSceneIndex.value
      : Math.max(0, currentSceneIndex.value - 1)
    const target = scenes.value[targetIndex]
    if (target) seekToMs(target.startMs)
  }
  const setBuffering = (value) => {
    buffering.value = Boolean(value)
    lastFrameTimestamp = null
  }

  watch(scenes, () => {
    pause()
    elapsedMs.value = 0
  })
  onBeforeUnmount(pause)

  return {
    elapsedMs,
    isPlaying,
    buffering,
    totalDurationMs,
    currentSceneIndex,
    currentScene,
    sceneProgress,
    progressRatio,
    play,
    pause,
    restart,
    nextScene,
    previousScene,
    seekToMs,
    seekToRatio,
    setBuffering
  }
}
