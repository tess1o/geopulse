<template>
  <Dialog
    :visible="visible"
    modal
    append-to="body"
    :show-header="false"
    :closable="false"
    :dismissable-mask="false"
    :draggable="false"
    :close-on-escape="false"
    :pt="{ root: { 'aria-label': t('analytics.cinematicRewind.dialogLabel', { period: periodTitle }) } }"
    class="cinematic-rewind-dialog"
    @update:visible="handleDialogVisibility"
  >
    <div
      ref="playerRef"
      class="cinematic-player"
      tabindex="-1"
      :style="{ '--cinematic-accent': appearance.activePathColor }"
      @keydown="handleKeydown"
    >
      <button class="cinematic-close" type="button" :aria-label="t('analytics.cinematicRewind.close')" @click="close">
        <i class="pi pi-times"></i>
      </button>
      <p class="cinematic-sr-only" role="status" aria-live="polite">{{ announcement }}</p>

      <div v-if="loading" class="cinematic-state">
        <ProgressSpinner />
        <p>{{ t('analytics.cinematicRewind.preparing') }}</p>
      </div>
      <div v-else-if="loadError" class="cinematic-state cinematic-state--error" role="alert">
        <i class="pi pi-exclamation-triangle"></i>
        <h2>{{ t('analytics.cinematicRewind.loadFailed') }}</h2>
        <p>{{ loadError }}</p>
        <Button :label="t('analytics.cinematicRewind.tryAgain')" icon="pi pi-refresh" @click="loadReplay" />
      </div>
      <div v-else-if="!hasStoryContent" class="cinematic-state">
        <i class="pi pi-compass"></i>
        <h2>{{ t('analytics.cinematicRewind.notEnoughActivity') }}</h2>
      </div>
      <template v-else>
        <BaseMap
          :key="mapKey"
          map-id="cinematic-rewind-map"
          :center="initialMapCenter"
          :zoom="2"
          height="100%"
          width="100%"
          :map-render-mode="MAP_RENDER_MODES.VECTOR"
          :style-override="mapStyle"
          :enable-fullscreen="false"
          :show-scale="false"
          :options="{ interactive: false, attributionControl: true }"
          @map-ready="handleMapReady"
          @map-warning="handleMapWarning"
        />

        <div v-if="unsupported" class="cinematic-state cinematic-state--overlay">
          <i class="pi pi-desktop"></i>
          <h2>{{ t('analytics.cinematicRewind.unsupported') }}</h2>
        </div>
        <div v-else-if="mapFailed" class="cinematic-state cinematic-state--overlay cinematic-state--error" role="alert">
          <i class="pi pi-map"></i>
          <h2>{{ t('analytics.cinematicRewind.mapFailed') }}</h2>
          <Button :label="t('analytics.cinematicRewind.tryAgain')" icon="pi pi-refresh" @click="retryMap" />
        </div>

        <div v-else class="cinematic-vignette" aria-hidden="true"></div>
        <div v-if="notice && !unsupported" class="cinematic-notice">{{ notice }}</div>
        <div v-if="(buffering || waitingForPhotos) && !unsupported" class="cinematic-buffering">
          <i class="pi pi-spin pi-spinner"></i>
          {{ buffering ? t('analytics.cinematicRewind.loadingMap') : t('analytics.cinematicRewind.loadingPhotos') }}
        </div>

        <section v-if="photoGate && !unsupported && !mapFailed" class="cinematic-gate" :role="photoGate.alert ? 'alert' : undefined">
          <i v-if="photoGate.alert" class="pi pi-exclamation-circle" aria-hidden="true"></i>
          <ProgressSpinner v-else class="cinematic-gate-spinner" stroke-width="5" />
          <p>{{ photoGate.message }}</p>
          <div class="cinematic-gate-actions">
            <Button v-if="photoGate.alert" :label="t('analytics.cinematicRewind.keepWaiting')" icon="pi pi-refresh" @click="rewindPhotos.keepWaiting()" />
            <Button :label="t('analytics.cinematicRewind.playWithoutPhotos')" severity="secondary" outlined @click="playWithoutPhotos" />
          </div>
        </section>
        <button
          v-else-if="showStartPrompt"
          type="button"
          class="cinematic-start"
          @click="play"
        >
          <i class="pi pi-play" aria-hidden="true"></i>
          {{ t('analytics.cinematicRewind.start') }}
        </button>

        <Transition name="cinematic-card" mode="out-in">
        <section v-if="currentScene?.type === 'intro'" :key="currentSceneIndex" class="cinematic-card cinematic-card--hero">
          <p>{{ isMonthly ? t('analytics.cinematicRewind.yourMonth') : t('analytics.cinematicRewind.yourYear') }}</p>
          <h1>{{ periodTitle }}</h1>
          <span>{{ t('analytics.cinematicRewind.introSummary', { distance: formatDistanceRounded(metrics.totalDistance || 0), trips: metrics.tripCount || 0 }) }}</span>
        </section>

        <section v-else-if="currentScene?.type === 'overview'" :key="currentSceneIndex" class="cinematic-card cinematic-card--caption">
          <p>{{ isMonthly ? t('analytics.cinematicRewind.overviewMonth') : t('analytics.cinematicRewind.overview') }}</p>
          <h2 v-if="highlightCount > 0">{{ t('analytics.cinematicRewind.highlightsFrom', { highlights: highlightCount, trips: metrics.tripCount || 0 }, highlightCount) }}</h2>
          <h2 v-else>{{ t('analytics.cinematicRewind.placesToRemember', { count: placeCount }, placeCount) }}</h2>
        </section>

        <section
          v-else-if="isTravelScene(currentScene) && showChapterCard"
          :key="`${currentSceneIndex}-chapter`"
          class="cinematic-card cinematic-card--chapter"
        >
          <h1>{{ chapterLabel(currentScene.trip) }}</h1>
          <p v-if="tripTitle(currentScene.trip)">{{ tripTitle(currentScene.trip) }}</p>
        </section>

        <section v-else-if="isStaying" :key="`${currentSceneIndex}-stay`" class="cinematic-card cinematic-card--caption">
          <p>{{ chapterLabel(currentScene.trip) }}</p>
          <h2>{{ stayTitle(currentScene.trip) }}</h2>
          <span v-if="currentScene.trip.name">{{ currentScene.trip.name }}</span>
        </section>

        <section v-else-if="isTravelScene(currentScene)" :key="currentSceneIndex" class="cinematic-card cinematic-card--caption">
          <h2>{{ chapterLabel(currentScene.trip) }}</h2>
          <p v-if="tripTitle(currentScene.trip)" class="cinematic-route">{{ tripTitle(currentScene.trip) }}</p>
          <span>{{ tripDetails(currentScene.trip) }}</span>
        </section>

        <section v-else-if="currentScene?.type === 'place'" :key="currentSceneIndex" class="cinematic-card cinematic-card--caption">
          <p>{{ t('analytics.cinematicRewind.placeHighlight') }}</p>
          <h2>{{ currentScene.place.name }}</h2>
          <span>{{ t('analytics.cinematicRewind.visits', { count: currentScene.place.visits || 0 }) }}</span>
        </section>

        <section v-else-if="currentScene?.type === 'closing'" :key="currentSceneIndex" class="cinematic-card cinematic-card--hero">
          <p>{{ isMonthly ? t('analytics.cinematicRewind.monthInMotion') : t('analytics.cinematicRewind.yearInMotion') }}</p>
          <h1>{{ formatDistanceRounded(metrics.totalDistance || 0) }}</h1>
          <span>{{ t('analytics.cinematicRewind.closingSummary', { cities: metrics.citiesVisited || 0, trips: metrics.tripCount || 0, days: metrics.activeDays || 0 }) }}</span>
        </section>
        </Transition>

        <figure v-if="photoReel" class="cinematic-reel">
          <Transition name="cinematic-reel-photo" mode="out-in">
            <div :key="photoReel.current.photo.id" class="cinematic-reel-current">
              <button
                type="button"
                class="cinematic-photo-frame"
                :aria-label="t('analytics.cinematicRewind.openPhoto')"
                @click="openPhoto(photoReel.index)"
              >
                <img :src="photoReel.current.url" :alt="photoAlt">
              </button>
              <p class="cinematic-photo-caption">{{ formatPhotoDate(photoReel.current.photo.takenAt) }}</p>
            </div>
          </Transition>
          <ol v-if="photoReel.total > 1" class="cinematic-reel-strip" :aria-label="t('analytics.cinematicRewind.photoCount', { current: photoReel.index + 1, total: photoReel.total })">
            <li
              v-for="(entry, index) in photoReel.shown"
              :key="entry.photo.id"
              :class="{ current: index === photoReel.index }"
            >
              <button type="button" :aria-label="t('analytics.cinematicRewind.openPhoto')" @click="openPhoto(index)">
                <img :src="entry.url" alt="">
              </button>
            </li>
          </ol>
        </figure>

        <nav
          v-if="!unsupported"
          class="cinematic-months"
          :style="{ '--chapter-count': chapterStrip.length }"
          :aria-label="isMonthly ? t('analytics.cinematicRewind.chapters') : t('analytics.cinematicRewind.months')"
        >
          <button
            v-for="entry in chapterStrip"
            :key="entry.chapter"
            type="button"
            :class="{ 'has-trip': entry.scene, active: entry.chapter === activeChapter }"
            :disabled="!entry.scene"
            :aria-label="t('analytics.cinematicRewind.jumpToMonth', { month: entry.name })"
            :aria-current="entry.chapter === activeChapter ? 'step' : undefined"
            @click="seekToMs(entry.scene.startMs)"
          >
            {{ entry.short }}
          </button>
        </nav>

        <div v-if="!unsupported" class="cinematic-controls" role="group" :aria-label="t('analytics.cinematicRewind.controls')">
          <button type="button" :aria-label="t('analytics.cinematicRewind.restart')" @click="restart"><i class="pi pi-replay"></i></button>
          <button type="button" :aria-label="t('analytics.cinematicRewind.previous')" @click="previousScene"><i class="pi pi-step-backward"></i></button>
          <button type="button" :aria-label="isPlaying ? t('analytics.cinematicRewind.pause') : t('analytics.cinematicRewind.play')" @click="togglePlayback">
            <i :class="isPlaying ? 'pi pi-pause' : 'pi pi-play'"></i>
          </button>
          <button type="button" :aria-label="t('analytics.cinematicRewind.next')" @click="nextScene"><i class="pi pi-step-forward"></i></button>
          <span class="cinematic-clock">{{ formatClock(elapsedMs) }}</span>
          <input
            type="range"
            min="0"
            max="1000"
            step="1"
            :value="Math.round(progressRatio * 1000)"
            :aria-label="t('analytics.cinematicRewind.seek')"
            @input="seekFromInput"
          >
          <span class="cinematic-clock cinematic-clock--total">{{ formatClock(totalDurationMs) }}</span>
        </div>
      </template>
    </div>
  </Dialog>

  <PhotoViewerDialog
    v-model:visible="viewerVisible"
    :photos="viewerPhotos"
    :initial-photo-index="viewerIndex"
    :allow-show-on-map="false"
    :preloaded-blob-url-resolver="(photoId) => rewindPhotos.urls.value.get(photoId)"
  />
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import ProgressSpinner from 'primevue/progressspinner'
import BaseMap from '@/components/maps/BaseMap.vue'
import PhotoViewerDialog from '@/components/dialogs/PhotoViewerDialog.vue'
import { useDigestStore } from '@/stores/digest'
import { useTimezone } from '@/composables/useTimezone'
import {
  JOURNEY_STAY_PHOTO_START,
  PLACE_PHOTO_WINDOW,
  buildCinematicStory,
  isValidRewindPlace,
  useCinematicRewind
} from '@/composables/useCinematicRewind'
import { useRewindPhotos } from '@/composables/useRewindPhotos'
import { buildTripReplayTimeline, resolveTripReplayCursor, unwrapReplayLongitudes } from '@/maps/shared/tripReplayMath'
import {
  buildCinematicCameraPlan,
  journeyRouteProgress,
  resolveCinematicCamera,
  resolveCinematicHome,
  tripRouteProgress
} from '@/maps/shared/cinematicCamera'
import { MAP_RENDER_MODES, resolveMapEngineModeFromInstance } from '@/maps/contracts/mapContracts'
import { PATH_OUTLINE_EXTRA_WIDTH, getOutlineColor } from '@/maps/shared/mapAppearance'
import { resolveProfileMapLibreStyle } from '@/maps/runtime/mapSourceResolver'
import { useMapAppearance } from '@/composables/useMapAppearance'
import {
  createFeatureCollection,
  ensureGeoJsonSource,
  ensureLayer,
  getMapLibreSource,
  nextLayerToken,
  removeLayers,
  removeSources
} from '@/maps/vector/utils/maplibreLayerUtils'
import { formatDistanceRounded } from '@/utils/calculationsHelpers'
import { formatDuration } from '@/utils/durationFormatter'
import { getMovementTypeEmoji } from '@/constants/movementTypes'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'

const props = defineProps({
  visible: { type: Boolean, default: false },
  year: { type: Number, required: true },
  // The month of a monthly Rewind; null plays the whole year.
  month: { type: Number, default: null },
  digest: { type: Object, default: () => ({}) }
})
const emit = defineEmits(['update:visible'])

const { t } = useI18n()
const timezone = useTimezone()
const digestStore = useDigestStore()
const rewindPhotos = useRewindPhotos()
const playerRef = ref(null)
const replayData = ref(null)
const loading = ref(false)
const loadError = ref('')
const map = ref(null)
const mapReady = ref(false)
const initialMapIdle = ref(false)
const unsupported = ref(false)
const projectionFallback = ref(false)
// The map failed to load its style in time; a new key mounts a fresh map.
const mapFailed = ref(false)
const mapKey = ref(0)
// The viewer chose to play without photos (Immich failed or is slow).
const withoutPhotos = ref(false)
const viewerVisible = ref(false)
const viewerPhotos = ref([])
const viewerIndex = ref(0)
const reducedMotion = ref(false)
const documentHidden = ref(typeof document !== 'undefined' && document.hidden)
let loadToken = 0
let bufferTimer = null
let pendingIdleHandler = null
let styleLoadHandler = null
let resizeHandler = null
let mapInitTimer = null
let tilesMissingSince = null
let autoStarted = false
let resumeAfterViewer = false
const cameraPlan = ref([])
// BaseMap takes [lat, lng] and re-centres on every new array, so this is set once per loaded replay.
const initialMapCenter = ref([0, 0])

// How long tiles may stay missing during playback before the film holds for them.
const TILE_STALL_MS = 900
const TILE_WAIT_MAX_MS = 2500
const INITIAL_IDLE_MAX_MS = 4000
// A map whose style has not loaded by then shows an error with a retry instead of a blank film.
const MAP_INIT_MAX_MS = 20000
// The user's own map look: the tiles of their timeline map and the path colours, width and outline of
// Profile → Appearance (the trip being replayed uses the highlighted-trip colour).
const appearance = useMapAppearance()
const mapStyle = shallowRef(null)


const token = nextLayerToken('gp-cinematic')
const ids = {
  allSource: `${token}-all-source`,
  allLayer: `${token}-all-layer`,
  ghostSource: `${token}-ghost-source`,
  ghostLayer: `${token}-ghost-layer`,
  progressSource: `${token}-progress-source`,
  allOutlineLayer: `${token}-all-outline-layer`,
  progressGlowLayer: `${token}-progress-glow-layer`,
  progressLayer: `${token}-progress-layer`,
  markerSource: `${token}-marker-source`,
  markerHaloLayer: `${token}-marker-halo-layer`,
  markerLayer: `${token}-marker-layer`,
  placesSource: `${token}-places-source`,
  placesLayer: `${token}-places-layer`
}
const layerIds = [ids.allOutlineLayer, ids.allLayer, ids.ghostLayer, ids.placesLayer, ids.progressGlowLayer, ids.progressLayer, ids.markerHaloLayer, ids.markerLayer]
const sourceIds = [ids.allSource, ids.ghostSource, ids.progressSource, ids.markerSource, ids.placesSource]

const metrics = computed(() => props.digest?.metrics || {})
const topPlaces = computed(() => Array.isArray(props.digest?.topPlaces) ? props.digest.topPlaces : [])
const replayTrips = computed(() => replayData.value?.trips || [])
// Without photos every chapter is filmed with none; until the searches settle the story has no photos yet and the
// film cannot start, so the story only changes before playback.
const chapterPhotos = computed(() => withoutPhotos.value
  ? replayTrips.value.map(() => [])
  : rewindPhotos.chapterPhotos.value)
const story = computed(() => buildCinematicStory({
  trips: replayTrips.value,
  topPlaces: topPlaces.value,
  chapterPhotos: chapterPhotos.value || replayTrips.value.map(() => []),
  // A film of places has no trips to search by, so its photos come from one search over the whole period.
  photos: replayTrips.value.length === 0 ? (chapterPhotos.value || []).flat() : []
}))
const hasStoryContent = computed(() => replayTrips.value.length > 0 || topPlaces.value.some(isValidRewindPlace))
const photosReady = computed(() => withoutPhotos.value || ['ready', 'unconfigured'].includes(rewindPhotos.phase.value))
const controllerReady = computed(() => props.visible && mapReady.value && initialMapIdle.value && photosReady.value
  && !unsupported.value && !mapFailed.value)
const scenePhotos = (scene) => (scene?.photos || []).filter((photo) => photo?.id && (photo.previewUrl || photo.thumbnailUrl))
// Read lazily by the film clock, after useCinematicRewind below has defined the current scene.
const currentScenePhotosReady = computed(() => withoutPhotos.value || scenePhotos(currentScene.value).length === 0
  || rewindPhotos.sceneStatus.value.get(currentSceneIndex.value) === 'done')
const {
  elapsedMs,
  isPlaying,
  buffering,
  totalDurationMs,
  currentScene,
  currentSceneIndex,
  sceneProgress,
  progressRatio,
  play,
  pause,
  restart,
  previousScene,
  nextScene,
  seekToMs,
  seekToRatio,
  setBuffering
} = useCinematicRewind({ story, ready: controllerReady, hold: computed(() => !currentScenePhotosReady.value) })
const waitingForPhotos = computed(() => isPlaying.value && !currentScenePhotosReady.value)

const isMonthly = computed(() => Number.isInteger(props.month))
const midMonth = (month) => `${props.year}-${String(month).padStart(2, '0')}-15T12:00:00Z`
const periodTitle = computed(() => isMonthly.value ? timezone.format(midMonth(props.month), 'MMMM YYYY') : String(props.year))
const isTravelScene = (scene) => scene?.type === 'trip' || scene?.type === 'journey'
const highlightCount = computed(() => story.value.filter(isTravelScene).length)
const placeCount = computed(() => story.value.filter((scene) => scene.type === 'place').length)

// While the photos load (or fail), the film waits behind this panel; the viewer can always go on without them.
const photoGate = computed(() => {
  if (photosReady.value || !replayData.value) return null
  const phase = rewindPhotos.phase.value
  if (phase === 'failed') return { alert: true, message: t('analytics.cinematicRewind.photosFailed') }
  if (phase === 'stalled') return { alert: true, message: t('analytics.cinematicRewind.photosSlow') }
  const { done, total } = rewindPhotos.progress.value
  return {
    alert: false,
    message: total > 0
      ? t('analytics.cinematicRewind.loadingPhotosProgress', { done, total })
      : t('analytics.cinematicRewind.searchingPhotos')
  }
})
const notice = computed(() => {
  if (projectionFallback.value) return t('analytics.cinematicRewind.mercatorFallback')
  if (withoutPhotos.value && ['failed', 'stalled'].includes(rewindPhotos.phase.value)) {
    return t('analytics.cinematicRewind.photosUnavailable')
  }
  return ''
})
// With reduced motion nothing starts on its own, so the film offers a clear way in.
const showStartPrompt = computed(() => controllerReady.value && !isPlaying.value && elapsedMs.value === 0)

/** The scene's route split where it has breaks: a list of [lng, lat] lines, each with at least two points. */
const routeLines = (points) => {
  const lines = []
  let line = []
  points.forEach((point) => {
    if (point.breakBefore && line.length) {
      lines.push(line)
      line = []
    }
    line.push([point.longitude, point.latitude])
  })
  lines.push(line)
  return lines.map(unwrapReplayLongitudes).filter((coordinates) => coordinates.length >= 2)
}
const tripPath = (trip) => (Array.isArray(trip?.path) ? trip.path : [])
  .filter((point) => Number.isFinite(point?.latitude) && Number.isFinite(point?.longitude))
const timelineOf = (points, durationMs = 0) => points.length >= 2
  ? buildTripReplayTimeline(points, { preferredDurationMs: durationMs })
  : null

// A trip draws its whole path; a journey draws the way there, the movement around the destination once it has
// arrived, and the way back.
const activeRoute = computed(() => {
  const scene = currentScene.value
  if (!isTravelScene(scene)) return null
  const points = tripPath(scene.trip)
  if (scene.type === 'trip') {
    return { points, outbound: timelineOf(points, Number(scene.trip.tripDuration || 0) * 1000), arrival: points.length - 1 }
  }
  const arrival = Number.isInteger(scene.trip.arrivalPathIndex) ? scene.trip.arrivalPathIndex : null
  const departure = Number.isInteger(scene.trip.departurePathIndex) ? scene.trip.departurePathIndex : null
  return {
    points,
    outbound: arrival === null ? null : timelineOf(points.slice(0, arrival + 1)),
    back: departure === null ? null : timelineOf(points.slice(departure)),
    arrival: arrival ?? -1,
    departure: departure ?? points.length,
    destination: scene.trip.destination
  }
})
const routeProgress = computed(() => {
  const scene = currentScene.value
  if (scene?.type === 'journey') return journeyRouteProgress(sceneProgress.value, scene.phases)
  if (scene?.type === 'trip') return { outbound: tripRouteProgress(sceneProgress.value, scene.phases), return: 0 }
  return null
})
const cursorOn = (timeline, progress) => timeline ? resolveTripReplayCursor(timeline, timeline.durationMs * progress) : null
// Where the marker is: on the way there, at the destination during the stay, then on the way back.
const activeCursor = computed(() => {
  const route = activeRoute.value
  const progress = routeProgress.value
  if (!route || !progress) return null
  if (currentScene.value.type === 'trip' || progress.outbound < 1) {
    return cursorOn(route.outbound, progress.outbound) || (route.points[0] ? { ...route.points[0], segmentIndex: 0 } : null)
  }
  if (route.back && progress.return > 0) return cursorOn(route.back, progress.return)
  const destination = route.destination
  return destination ? { longitude: destination.longitude, latitude: destination.latitude, segmentIndex: 0 } : null
})
const isStaying = computed(() => currentScene.value?.type === 'journey' && Boolean(currentScene.value.trip.destination)
  && sceneProgress.value >= currentScene.value.phases.outboundEnd && sceneProgress.value < currentScene.value.phases.stayEnd)

// Photos play one after another, large, while they have the screen: a trip's while the camera travels to the
// destination, a journey's during the stay there, a place's once the camera has arrived. A strip below collects each
// one as it appears.
const photoWindow = (scene) => {
  if (scene?.type === 'trip') return { start: scene.phases.flightEnd, end: scene.phases.followEnd }
  if (scene?.type === 'journey') {
    const { outboundEnd, stayEnd } = scene.phases
    return { start: outboundEnd + ((stayEnd - outboundEnd) * JOURNEY_STAY_PHOTO_START), end: stayEnd }
  }
  if (scene?.type === 'place') return PLACE_PHOTO_WINDOW
  return null
}
const loadedScenePhotos = (scene) => (scene?.photos || [])
  .map((photo) => ({ photo, url: rewindPhotos.urls.value.get(photo.id) }))
  .filter((entry) => entry.url)
const photoReel = computed(() => {
  const scene = currentScene.value
  const window = photoWindow(scene)
  if (!window || sceneProgress.value < window.start) return null
  // A trip's strip stays on its finished route; a journey's photos leave with the stay.
  if (scene.type === 'journey' && sceneProgress.value >= window.end) return null
  const loaded = loadedScenePhotos(scene)
  if (loaded.length === 0) return null
  const travel = (sceneProgress.value - window.start) / (window.end - window.start)
  const index = Math.min(loaded.length - 1, Math.floor(travel * loaded.length))
  return { current: loaded[index], index, shown: loaded.slice(0, index + 1), total: loaded.length }
})
const photoAlt = computed(() => currentScene.value?.type === 'place'
  ? t('analytics.cinematicRewind.photoAltPlace', { place: currentScene.value.place.name })
  : t('analytics.cinematicRewind.photoAlt', { month: chapterLabel(currentScene.value?.trip) }))
// The month fills the screen while the camera flies to the trip, then becomes the caption headline.
const showChapterCard = computed(() => isTravelScene(currentScene.value) && sceneProgress.value < currentScene.value.phases.flightEnd)
// A yearly Rewind has a chapter per month; a monthly one per seven days (1–7, 8–14, …), as the replay API picks them.
const DAYS_PER_MONTHLY_CHAPTER = 7
const chapterOf = (value) => {
  const [, month, day] = timezone.format(value, 'YYYY-MM-DD').split('-').map(Number)
  return isMonthly.value ? Math.floor((day - 1) / DAYS_PER_MONTHLY_CHAPTER) : month
}
const chapterScene = (chapter) => story.value.find((scene) => isTravelScene(scene) && chapterOf(scene.trip.startTime) === chapter) || null
const chapterStrip = computed(() => {
  if (!isMonthly.value) {
    return Array.from({ length: 12 }, (_, index) => ({
      chapter: index + 1,
      short: timezone.format(midMonth(index + 1), 'MMM'),
      name: timezone.format(midMonth(index + 1), 'MMMM'),
      scene: chapterScene(index + 1)
    }))
  }
  const daysInMonth = new Date(Date.UTC(props.year, props.month, 0)).getUTCDate()
  const monthName = timezone.format(midMonth(props.month), 'MMMM')
  return Array.from({ length: Math.ceil(daysInMonth / DAYS_PER_MONTHLY_CHAPTER) }, (_, chapter) => {
    const days = `${chapter * DAYS_PER_MONTHLY_CHAPTER + 1}–${Math.min(daysInMonth, (chapter + 1) * DAYS_PER_MONTHLY_CHAPTER)}`
    return { chapter, short: days, name: `${days} ${monthName}`, scene: chapterScene(chapter) }
  })
})
const activeChapter = computed(() => isTravelScene(currentScene.value) ? chapterOf(currentScene.value.trip.startTime) : null)

const formatClock = (value) => {
  const seconds = Math.max(0, Math.floor((Number(value) || 0) / 1000))
  return `${String(Math.floor(seconds / 60)).padStart(2, '0')}:${String(seconds % 60).padStart(2, '0')}`
}
const chapterLabel = (trip) => trip ? timezone.format(trip.startTime, isMonthly.value ? 'D MMMM' : 'MMMM') : ''
// A journey's destination by its city when known, rather than the café or hotel it spent most time at.
const destinationLabel = (trip) => trip?.destination?.city || trip?.destination?.name || trip?.destinationName
// A named trip shows its name; otherwise where it went, as far as the timeline knows.
const tripTitle = (trip) => {
  if (trip?.name) return trip.name
  const from = trip?.originName
  const to = trip?.kind === 'JOURNEY' ? destinationLabel(trip) : trip?.destinationName
  if (from && to) return from === to ? from : t('analytics.cinematicRewind.route', { from, to })
  if (to) return t('analytics.cinematicRewind.routeTo', { place: to })
  if (from) return t('analytics.cinematicRewind.routeFrom', { place: from })
  return ''
}
const stayTitle = (trip) => {
  const nights = trip?.destination?.nights || 0
  const place = destinationLabel(trip)
  if (!place) return t('analytics.cinematicRewind.nightsAway', { count: trip?.nightsAway || 0 }, trip?.nightsAway || 0)
  return nights > 0
    ? t('analytics.cinematicRewind.nightsIn', { count: nights, place }, nights)
    : t('analytics.cinematicRewind.dayIn', { place })
}
const tripDetails = (trip) => {
  const distance = formatDistanceRounded(trip?.distanceMeters || 0)
  if (trip?.kind === 'JOURNEY') {
    const nights = trip.nightsAway || 0
    if (nights > 0) return `${t('analytics.cinematicRewind.nightsAway', { count: nights }, nights)} · ${distance}`
    return trip.destination
      ? `${t('analytics.cinematicRewind.dayTrip')} · ${distance}`
      : `${t('analytics.cinematicRewind.legs', { count: trip.legCount || 0 })} · ${distance}`
  }
  return `${movementLabel(trip?.movementType)} · ${distance} · ${formatDuration(trip?.tripDuration || 0)}`
}
const formatPhotoDate = (value) => value ? timezone.formatDateDisplay(value) : ''
const movementLabel = (movementType) => {
  const type = String(movementType || 'UNKNOWN').toUpperCase()
  const key = `movementTypes.${type}`
  return `${getMovementTypeEmoji(type)} ${t(key)}`
}

// One line for screen readers per state or chapter, never per animation frame.
const announcement = computed(() => {
  if (loading.value) return t('analytics.cinematicRewind.preparing')
  if (photoGate.value) return photoGate.value.message
  if (buffering.value) return t('analytics.cinematicRewind.loadingMap')
  if (waitingForPhotos.value) return t('analytics.cinematicRewind.loadingPhotos')
  const scene = currentScene.value
  if (isTravelScene(scene)) return [chapterLabel(scene.trip), tripTitle(scene.trip)].filter(Boolean).join(': ')
  if (scene?.type === 'place') return scene.place.name
  return ''
})

const loadReplay = async () => {
  const requestToken = ++loadToken
  loading.value = true
  loadError.value = ''
  replayData.value = null
  rewindPhotos.reset()
  try {
    const data = isMonthly.value
      ? await digestStore.fetchMonthlyReplay(props.year, props.month)
      : await digestStore.fetchYearlyReplay(props.year)
    if (requestToken === loadToken) {
      replayData.value = data
      // Open over home so the first frame is never somewhere the user has not been.
      const [longitude, latitude] = resolveCinematicHome(story.value)
      initialMapCenter.value = [latitude, longitude]
      // The map loads while the photos are found and fetched; neither waits for the other.
      rewindPhotos.search(replayTrips.value.length > 0 ? replayTrips.value : [periodWindow()])
    }
  } catch (error) {
    if (requestToken === loadToken) loadError.value = formatApiErrorDetail(error, t('analytics.cinematicRewind.loadFailed'))
  } finally {
    if (requestToken === loadToken) loading.value = false
  }
}

// The whole period as one search window, for a film without trips.
const periodWindow = () => {
  const start = timezone.create(isMonthly.value
    ? `${props.year}-${String(props.month).padStart(2, '0')}-01`
    : `${props.year}-01-01`)
  const end = isMonthly.value ? start.endOf('month') : timezone.create(`${props.year}-12-31`)
  return { kind: 'JOURNEY', startTime: timezone.startOfDayUtc(start), endTime: timezone.endOfDayUtc(end) }
}

const playWithoutPhotos = () => {
  withoutPhotos.value = true
}

const openPhoto = (index) => {
  resumeAfterViewer = isPlaying.value
  pause()
  viewerPhotos.value = loadedScenePhotos(currentScene.value).map((entry) => entry.photo)
  viewerIndex.value = index
  viewerVisible.value = true
}

const staticRouteData = () => createFeatureCollection(replayTrips.value
  .flatMap((trip) => routeLines(tripPath(trip)))
  .map((coordinates) => ({ type: 'Feature', geometry: { type: 'LineString', coordinates }, properties: {} })))
const placeData = () => createFeatureCollection(topPlaces.value.filter(isValidRewindPlace).map((place) => ({
  type: 'Feature',
  geometry: { type: 'Point', coordinates: [place.coordinates[1], place.coordinates[0]] },
  properties: { name: place.name || '' }
})))

const setupLayers = () => {
  if (!map.value || unsupported.value) return
  ensureGeoJsonSource(map.value, ids.allSource, staticRouteData())
  ensureGeoJsonSource(map.value, ids.ghostSource, createFeatureCollection([]))
  ensureGeoJsonSource(map.value, ids.progressSource, createFeatureCollection([]))
  ensureGeoJsonSource(map.value, ids.markerSource, createFeatureCollection([]))
  ensureGeoJsonSource(map.value, ids.placesSource, placeData())
  const roundLine = { 'line-cap': 'round', 'line-join': 'round' }
  const { defaultPathColor, activePathColor, pathWidth, highlightedPathWidth, outlineEnabled } = appearance.value
  // With the outline setting on, routes get the same contrasting casing as on the timeline; without it the
  // replayed trip still gets a soft glow of its own colour so it stands out over any tiles.
  const outlineWidth = (width) => width + PATH_OUTLINE_EXTRA_WIDTH
  const casing = (color, width) => outlineEnabled
    ? { 'line-color': getOutlineColor(color), 'line-width': outlineWidth(width), 'line-opacity': 1 }
    : null
  const allCasing = casing(defaultPathColor, pathWidth)
  if (allCasing) {
    ensureLayer(map.value, { id: ids.allOutlineLayer, type: 'line', source: ids.allSource, layout: roundLine, paint: allCasing })
  }
  ensureLayer(map.value, { id: ids.allLayer, type: 'line', source: ids.allSource, layout: roundLine, paint: { 'line-color': defaultPathColor, 'line-width': pathWidth, 'line-opacity': 0.9 } })
  ensureLayer(map.value, { id: ids.ghostLayer, type: 'line', source: ids.ghostSource, layout: roundLine, paint: { 'line-color': activePathColor, 'line-width': Math.max(2, pathWidth - 1), 'line-opacity': 0.6, 'line-dasharray': [1, 2] } })
  ensureLayer(map.value, { id: ids.placesLayer, type: 'circle', source: ids.placesSource, paint: { 'circle-radius': 5, 'circle-color': '#f59e0b', 'circle-stroke-color': '#fff', 'circle-stroke-width': 2 } })
  ensureLayer(map.value, {
    id: ids.progressGlowLayer,
    type: 'line',
    source: ids.progressSource,
    layout: roundLine,
    paint: casing(activePathColor, highlightedPathWidth)
      || { 'line-color': activePathColor, 'line-width': highlightedPathWidth + 10, 'line-blur': 8, 'line-opacity': 0.35 }
  })
  ensureLayer(map.value, { id: ids.progressLayer, type: 'line', source: ids.progressSource, layout: roundLine, paint: { 'line-color': activePathColor, 'line-width': highlightedPathWidth } })
  ensureLayer(map.value, { id: ids.markerHaloLayer, type: 'circle', source: ids.markerSource, paint: { 'circle-radius': 18, 'circle-color': activePathColor, 'circle-opacity': 0.3, 'circle-blur': 0.8 } })
  ensureLayer(map.value, { id: ids.markerLayer, type: 'circle', source: ids.markerSource, paint: { 'circle-radius': 6.5, 'circle-color': '#fff', 'circle-stroke-color': activePathColor, 'circle-stroke-width': 3 } })
  lastGhostScene = null
  lastProgressKey = null
  lastMarkerKey = null
}

// Space-blue sky with an atmosphere glow around the globe that fades out as the camera comes down.
const applySky = () => {
  try {
    map.value?.setSky?.({
      'sky-color': '#0b1d4d',
      'horizon-color': '#93c5fd',
      'sky-horizon-blend': 0.6,
      'atmosphere-blend': ['interpolate', ['linear'], ['zoom'], 0, 1, 5, 1, 8, 0]
    })
  } catch {
    // Styles that reject a sky keep their own look.
  }
}

// The parts of the screen the captions, photos and controls cover; routes are framed in what is left.
const viewportInsets = (width) => width > 720
  ? { top: 64, bottom: 190, left: 0, right: Math.min(width * 0.32, 448) + Math.min(width * 0.06, 96) }
  : { top: 64, bottom: 170, left: 0, right: 0 }

const buildCameraPlan = () => {
  if (!map.value || unsupported.value) return
  const container = map.value.getContainer?.()
  const width = container?.clientWidth || window.innerWidth
  cameraPlan.value = buildCinematicCameraPlan({
    scenes: story.value,
    viewport: { width, height: container?.clientHeight || window.innerHeight, insets: viewportInsets(width) }
  })
}

const lineFeatures = (lines) => lines.map((coordinates) => ({ type: 'Feature', geometry: { type: 'LineString', coordinates }, properties: {} }))
// The route drawn so far along `timeline` (built over `points`) up to `cursor`, split at breaks. Across a break the
// cursor still glides to the next leg, but no line follows it there.
const drawnLines = (points, timeline, cursor) => {
  if (!timeline || !cursor) return []
  const drawn = timeline.points.slice(0, cursor.segmentIndex + 1).map((point) => points[point.index])
  const next = timeline.points[cursor.segmentIndex + 1]
  if (!next || !points[next.index]?.breakBefore) drawn.push({ longitude: cursor.longitude, latitude: cursor.latitude })
  return routeLines(drawn)
}
let lastGhostScene = null
let lastProgressKey = null
let lastMarkerKey = null

// The map sources change only when what they show changes: the ghost once per scene, the drawn route and the marker
// when the cursor moves.
const updateRouteLayers = () => {
  const scene = currentScene.value
  const route = activeRoute.value
  if (lastGhostScene !== currentSceneIndex.value) {
    lastGhostScene = currentSceneIndex.value
    getMapLibreSource(map.value, ids.ghostSource)?.setData(createFeatureCollection(
      route ? lineFeatures(routeLines(route.points)) : []
    ))
  }

  const cursor = activeCursor.value
  const progress = routeProgress.value
  let key = `${currentSceneIndex.value}`
  let lines = []
  if (route && progress && cursor) {
    const outboundDone = progress.outbound >= 1
    const position = `${cursor.segmentIndex}:${cursor.longitude.toFixed(6)},${cursor.latitude.toFixed(6)}`
    if (scene.type === 'trip' || !outboundDone) {
      lines = scene.type === 'trip' && outboundDone
        ? routeLines(route.points)
        : drawnLines(route.points.slice(0, route.arrival + 1), route.outbound, cursor)
      key += `|out|${outboundDone ? 'done' : position}`
    } else {
      // Arrived: the way there and the movement around the destination are drawn whole, the way back as it goes.
      lines = routeLines(route.points.slice(0, route.departure))
      if (route.back && progress.return > 0) {
        lines.push(...drawnLines(route.points.slice(route.departure), route.back, cursor))
        key += `|back|${progress.return >= 1 ? 'done' : position}`
      } else {
        key += '|stay'
      }
    }
  }
  if (key !== lastProgressKey) {
    lastProgressKey = key
    getMapLibreSource(map.value, ids.progressSource)?.setData(createFeatureCollection(lineFeatures(lines)))
  }

  const markerKey = cursor ? `${cursor.longitude.toFixed(6)},${cursor.latitude.toFixed(6)}` : ''
  if (markerKey !== lastMarkerKey) {
    lastMarkerKey = markerKey
    getMapLibreSource(map.value, ids.markerSource)?.setData(createFeatureCollection(
      cursor ? [{ type: 'Feature', geometry: { type: 'Point', coordinates: [cursor.longitude, cursor.latitude] }, properties: {} }] : []
    ))
  }
}

const clearPendingIdle = () => {
  if (bufferTimer) window.clearTimeout(bufferTimer)
  bufferTimer = null
  if (map.value && pendingIdleHandler) map.value.off?.('idle', pendingIdleHandler)
  pendingIdleHandler = null
}

// Runs `done` on the map's next idle, or after `maxMs` so a slow tile server never stalls the film for good.
const waitForIdle = (maxMs, done) => {
  clearPendingIdle()
  const finish = () => {
    clearPendingIdle()
    done()
  }
  pendingIdleHandler = finish
  map.value.once?.('idle', finish)
  bufferTimer = window.setTimeout(finish, maxMs)
}

const holdForMissingTiles = () => {
  if (!isPlaying.value || buffering.value || !initialMapIdle.value) return
  if (map.value.areTilesLoaded?.() !== false) {
    tilesMissingSince = null
    return
  }
  const now = Date.now()
  tilesMissingSince ??= now
  if (now - tilesMissingSince < TILE_STALL_MS) return
  setBuffering(true)
  waitForIdle(TILE_WAIT_MAX_MS, () => {
    tilesMissingSince = null
    setBuffering(false)
  })
}

// One frame of the film: the camera and route layers are both derived from the film clock.
const renderFrame = () => {
  if (!map.value || !mapReady.value || unsupported.value) return
  updateRouteLayers()
  const camera = resolveCinematicCamera(cameraPlan.value[currentSceneIndex.value], sceneProgress.value, {
    cursor: activeCursor.value,
    reducedMotion: reducedMotion.value
  })
  if (camera) map.value.jumpTo(camera)
  holdForMissingTiles()
}

// A style reload resets the projection, so this runs again on every style.load.
const applyGlobeProjection = () => {
  if (!map.value) return
  try {
    map.value.setProjection({ type: 'globe' })
    projectionFallback.value = map.value.getProjection?.()?.type !== 'globe'
  } catch {
    projectionFallback.value = true
  }
}

const clearMapInitTimer = () => {
  if (mapInitTimer) window.clearTimeout(mapInitTimer)
  mapInitTimer = null
}
// BaseMap reports ready only once its style has loaded; a style that never loads would leave a blank, inert film.
const startMapInitTimer = () => {
  clearMapInitTimer()
  mapInitTimer = window.setTimeout(() => {
    mapInitTimer = null
    if (!mapReady.value && !unsupported.value) mapFailed.value = true
  }, MAP_INIT_MAX_MS)
}

const handleMapReady = (mapInstance) => {
  clearMapInitTimer()
  map.value = mapInstance
  unsupported.value = resolveMapEngineModeFromInstance(mapInstance) !== MAP_RENDER_MODES.VECTOR
  if (unsupported.value) return
  applyGlobeProjection()
  applySky()
  setupLayers()
  styleLoadHandler = () => {
    applyGlobeProjection()
    applySky()
    setupLayers()
    renderFrame()
  }
  resizeHandler = () => {
    buildCameraPlan()
    renderFrame()
  }
  mapInstance.on?.('style.load', styleLoadHandler)
  mapInstance.on?.('resize', resizeHandler)
  mapReady.value = true
  buildCameraPlan()
  renderFrame()
  waitForIdle(INITIAL_IDLE_MAX_MS, () => { initialMapIdle.value = true })
}

const handleMapWarning = (warning) => {
  if (warning?.code === 'engine_fatal' || warning?.code === 'vector_engine_init_failed') unsupported.value = true
}

const retryMap = () => {
  cleanupMap()
  mapFailed.value = false
  mapStyle.value = resolveProfileMapLibreStyle()
  mapKey.value += 1
  startMapInitTimer()
}

const cleanupMap = () => {
  clearPendingIdle()
  clearMapInitTimer()
  if (map.value) {
    if (styleLoadHandler) map.value.off?.('style.load', styleLoadHandler)
    if (resizeHandler) map.value.off?.('resize', resizeHandler)
    removeLayers(map.value, layerIds)
    removeSources(map.value, sourceIds)
  }
  styleLoadHandler = null
  resizeHandler = null
  tilesMissingSince = null
  cameraPlan.value = []
  map.value = null
  mapReady.value = false
  initialMapIdle.value = false
}

const resetPlayer = () => {
  pause()
  setBuffering(false)
  seekToMs(0)
  loadToken += 1
  cleanupMap()
  rewindPhotos.reset()
  viewerVisible.value = false
  replayData.value = null
  withoutPhotos.value = false
  unsupported.value = false
  mapFailed.value = false
  projectionFallback.value = false
  loadError.value = ''
  autoStarted = false
  resumeAfterViewer = false
}

const close = () => {
  resetPlayer()
  emit('update:visible', false)
}
const handleDialogVisibility = (value) => { if (!value) close() }
const togglePlayback = () => { isPlaying.value ? pause() : play() }
const seekFromInput = (event) => seekToRatio(Number(event.target.value) / 1000)
const handleKeydown = (event) => {
  // A focused button keeps its native Space activation and the scrubber keeps its native arrow keys.
  const target = event.target instanceof Element ? event.target : null
  const onControl = Boolean(target?.closest('button, input'))
  const onScrubber = Boolean(target?.closest('input'))
  if (event.key === 'Escape') close()
  else if (event.key === ' ' && !onControl) { event.preventDefault(); togglePlayback() }
  else if (event.key === 'ArrowRight' && !onScrubber) nextScene()
  else if (event.key === 'ArrowLeft' && !onScrubber) previousScene()
}
const autoStart = () => {
  if (controllerReady.value && !reducedMotion.value && !autoStarted && !documentHidden.value) {
    autoStarted = true
    play()
  }
}
const handleVisibilityChange = () => {
  documentHidden.value = document.hidden
  if (document.hidden) pause()
  else autoStart()
}

watch(() => props.visible, async (visible) => {
  if (!visible) {
    // Hidden by the page (e.g. a period change) rather than by close(): stop the clock and free the map too.
    resetPlayer()
    return
  }
  mapStyle.value = resolveProfileMapLibreStyle()
  reducedMotion.value = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches === true
  await loadReplay()
  await nextTick()
  playerRef.value?.focus()
}, { immediate: true })
const mapMounted = computed(() => props.visible && !loading.value && !loadError.value && hasStoryContent.value)
watch(mapMounted, (mounted) => {
  if (mounted && !mapReady.value) startMapInitTimer()
  else if (!mounted) clearMapInitTimer()
})
// Once each chapter's photos are chosen, their previews load in film order.
watch(() => rewindPhotos.chapterPhotos.value, (photos) => {
  if (photos) rewindPhotos.preload(story.value.map((scene) => ({ index: scene.index, photos: scenePhotos(scene) })))
})
watch(story, buildCameraPlan)
watch([mapReady, replayData, topPlaces], setupLayers, { deep: true })
watch([elapsedMs, cameraPlan], renderFrame)
watch(controllerReady, autoStart)
watch(viewerVisible, (visible) => {
  if (!visible && resumeAfterViewer) {
    resumeAfterViewer = false
    play()
  }
})

if (typeof document !== 'undefined') document.addEventListener('visibilitychange', handleVisibilityChange)
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', handleVisibilityChange)
  resetPlayer()
})
</script>

<style scoped>
:global(.cinematic-rewind-dialog) { width:100vw!important; max-width:100vw!important; height:100dvh!important; max-height:100dvh!important; margin:0!important; border:0!important; border-radius:0!important }
:global(.cinematic-rewind-dialog .p-dialog-content) { height:100%; padding:0!important; overflow:hidden!important; background:#020617 }
.cinematic-player { position:relative; width:100%; height:100%; overflow:hidden; background:#020617; color:#fff; outline:none }
.cinematic-player :deep(.base-map) { width:100%!important; height:100%!important }
.cinematic-player :deep(.maplibregl-ctrl-top-left) { display:none }
.cinematic-vignette { position:absolute; inset:0; pointer-events:none; background:linear-gradient(180deg,rgba(2,6,23,.42),transparent 35%,rgba(2,6,23,.62)); box-shadow:inset 0 0 10rem rgba(2,6,23,.35) }
.cinematic-close { position:absolute; z-index:20; top:max(1rem,env(safe-area-inset-top)); right:max(1rem,env(safe-area-inset-right)); width:2.75rem; height:2.75rem; border:1px solid rgba(255,255,255,.3); border-radius:50%; background:rgba(2,6,23,.72); color:#fff; cursor:pointer }
.cinematic-close:focus-visible,.cinematic-controls button:focus-visible,.cinematic-controls input:focus-visible { outline:3px solid #93c5fd; outline-offset:2px }
.cinematic-state { position:absolute; inset:0; z-index:10; display:grid; place-content:center; justify-items:center; gap:1rem; padding:2rem; text-align:center; background:#020617 }
.cinematic-state--overlay { background:rgba(2,6,23,.92) }.cinematic-state--error>i,.cinematic-state>i { font-size:3rem }.cinematic-state--error>i { color:#f87171 }
.cinematic-card { position:absolute; z-index:5; left:clamp(1rem,5vw,5rem); max-width:min(42rem,calc(100% - 2rem)); text-shadow:0 3px 20px rgba(0,0,0,.85); pointer-events:none }
.cinematic-card p { margin:0 0 .45rem; color:#bfdbfe; font-size:.78rem; font-weight:800; letter-spacing:.16em; text-transform:uppercase }
.cinematic-card p small { margin-left:.6rem; padding:.1rem .45rem; border:1px solid rgba(191,219,254,.45); border-radius:999px; font-size:.68rem; letter-spacing:.08em; color:#e0f2fe }
.cinematic-card h1,.cinematic-card h2 { margin:0; line-height:.95 }.cinematic-card h1 { font-size:clamp(4rem,14vw,10rem) }.cinematic-card h2 { font-size:clamp(2rem,6vw,5rem) }
.cinematic-card span { display:block; margin-top:.8rem; font-size:clamp(1rem,2vw,1.35rem); color:rgba(255,255,255,.9) }
.cinematic-card--hero { top:50%; transform:translateY(-50%) }.cinematic-card--caption { bottom:10rem }
.cinematic-card--chapter { top:42%; left:50%; transform:translate(-50%,-50%); text-align:center }
.cinematic-card--chapter h1 { font-size:clamp(3.5rem,12vw,8.5rem); text-transform:capitalize }
.cinematic-card--caption h2 { text-transform:capitalize }
.cinematic-card--chapter p { margin:1rem 0 0; color:#e0f2fe; font-size:clamp(.9rem,2vw,1.2rem); letter-spacing:.1em }
.cinematic-card p.cinematic-route { margin:.65rem 0 0; color:#fff; font-size:clamp(1.05rem,2.4vw,1.6rem); font-weight:700; letter-spacing:0; text-transform:none }
.cinematic-reel { position:absolute; z-index:6; right:clamp(1rem,6vw,6rem); top:50%; width:min(32vw,28rem); margin:0; transform:translateY(-50%) }
.cinematic-reel-current { padding:.55rem; border-radius:1rem; background:#fff; box-shadow:0 1.5rem 4rem rgba(0,0,0,.48); transform:rotate(1.5deg) }
.cinematic-photo-caption { margin:0; padding:.55rem .3rem .15rem; color:#334155; font-weight:700 }
.cinematic-reel-strip { display:flex; justify-content:flex-end; gap:.45rem; margin:.9rem 0 0; padding:0; list-style:none }
.cinematic-reel-strip li { width:3.6rem; aspect-ratio:1; padding:.18rem; border-radius:.5rem; background:rgba(255,255,255,.75); box-shadow:0 .5rem 1.2rem rgba(0,0,0,.4); opacity:.75; animation:cinematic-strip-in .4s cubic-bezier(.34,1.56,.64,1) both; transition:opacity .2s ease, background .2s ease }
.cinematic-reel-strip li.current { opacity:1; background:#fff; outline:2px solid var(--cinematic-accent,#38bdf8); outline-offset:1px }
.cinematic-reel-strip button { display:block; width:100%; height:100%; padding:0; border:0; background:none; cursor:zoom-in }
.cinematic-reel-strip button:focus-visible,.cinematic-photo-frame:focus-visible { outline:3px solid #93c5fd; outline-offset:2px }
.cinematic-reel-strip img { display:block; width:100%; height:100%; object-fit:cover; border-radius:.35rem }
.cinematic-photo-frame { display:block; width:100%; padding:0; border:0; overflow:hidden; border-radius:.65rem; background:none; cursor:zoom-in }
.cinematic-photo-frame img { display:block; width:100%; max-height:54vh; object-fit:cover; animation:cinematic-ken-burns 2.4s ease-out both }
.cinematic-controls { position:absolute; z-index:15; left:50%; bottom:max(1rem,env(safe-area-inset-bottom)); transform:translateX(-50%); display:flex; align-items:center; gap:.55rem; width:min(760px,calc(100% - 2rem)); padding:.65rem .8rem; border:1px solid rgba(255,255,255,.2); border-radius:999px; background:rgba(2,6,23,.8); backdrop-filter:blur(14px) }
.cinematic-controls button { flex:0 0 auto; width:2.2rem; height:2.2rem; border:0; border-radius:50%; background:transparent; color:#fff; cursor:pointer }.cinematic-controls button:hover { background:rgba(255,255,255,.14) }
.cinematic-controls input { flex:1; min-width:4rem }.cinematic-controls span { min-width:2.7rem; font-variant-numeric:tabular-nums; font-size:.8rem; text-align:center }
.cinematic-months { position:absolute; z-index:15; left:50%; bottom:calc(max(1rem,env(safe-area-inset-bottom)) + 4.1rem); transform:translateX(-50%); display:grid; grid-template-columns:repeat(var(--chapter-count,12),minmax(0,1fr)); gap:.25rem; width:min(760px,calc(100% - 2rem)) }
.cinematic-months button { position:relative; padding:.35rem 0 .55rem; border:0; border-radius:.5rem; background:transparent; color:rgba(255,255,255,.38); font-size:.72rem; font-weight:700; letter-spacing:.04em; text-transform:uppercase; text-shadow:0 1px 6px rgba(0,0,0,.8); cursor:pointer; transition:color .2s ease, background .2s ease }
.cinematic-months button:disabled { cursor:default }
.cinematic-months button.has-trip { color:rgba(255,255,255,.78) }
.cinematic-months button.has-trip::after { content:''; position:absolute; left:50%; bottom:.15rem; width:.3rem; height:.3rem; border-radius:50%; background:var(--cinematic-accent,#38bdf8); transform:translateX(-50%) }
.cinematic-months button.has-trip:hover { background:rgba(255,255,255,.12) }
.cinematic-months button.active { color:#0b1d4d; background:#e0f2fe; text-shadow:none }
.cinematic-months button.active::after { background:#0b1d4d }
.cinematic-months button:focus-visible { outline:3px solid #93c5fd; outline-offset:2px }
.cinematic-buffering,.cinematic-notice { position:absolute; z-index:12; left:50%; transform:translateX(-50%); padding:.45rem .8rem; border-radius:999px; background:rgba(2,6,23,.78); font-size:.8rem }
.cinematic-buffering { top:1rem }.cinematic-notice { top:3.9rem; color:#fde68a }
@media (max-width:720px) { .cinematic-reel { right:1rem; top:26%; width:min(46vw,15rem) }.cinematic-reel-strip li { width:2.6rem }.cinematic-card--caption { bottom:8.5rem }.cinematic-months { gap:.1rem; bottom:calc(max(1rem,env(safe-area-inset-bottom)) + 3.6rem) }.cinematic-months button { font-size:.6rem; letter-spacing:0 }.cinematic-controls { gap:.2rem; padding:.5rem }.cinematic-controls button { width:2rem;height:2rem } }
@media (max-width:420px) { .cinematic-controls { flex-wrap:wrap; justify-content:center; border-radius:1.25rem; row-gap:.35rem }.cinematic-controls button { width:2.5rem; height:2.5rem }.cinematic-controls input { order:10; flex:1 0 100% }.cinematic-months { bottom:calc(max(1rem,env(safe-area-inset-bottom)) + 6.4rem) }.cinematic-card--caption { bottom:11rem } }
.cinematic-sr-only { position:absolute; width:1px; height:1px; margin:-1px; padding:0; overflow:hidden; clip:rect(0 0 0 0); white-space:nowrap; border:0 }
.cinematic-gate { position:absolute; z-index:14; left:50%; top:50%; transform:translate(-50%,-50%); display:grid; justify-items:center; gap:.85rem; width:min(26rem,calc(100% - 2rem)); padding:1.4rem 1.2rem; border:1px solid rgba(255,255,255,.2); border-radius:1rem; background:rgba(2,6,23,.86); backdrop-filter:blur(14px); text-align:center }
.cinematic-gate p { margin:0; font-size:1rem }.cinematic-gate>i { font-size:2rem; color:#fde68a }
.cinematic-gate-spinner { width:2.5rem; height:2.5rem }
.cinematic-gate-actions { display:flex; flex-wrap:wrap; justify-content:center; gap:.6rem }
.cinematic-start { position:absolute; z-index:14; left:50%; top:50%; transform:translate(-50%,-50%); display:flex; align-items:center; gap:.7rem; padding:1rem 1.8rem; border:0; border-radius:999px; background:#fff; color:#0b1d4d; font-size:1.2rem; font-weight:800; cursor:pointer; box-shadow:0 1rem 3rem rgba(0,0,0,.45) }
.cinematic-start:focus-visible { outline:3px solid #93c5fd; outline-offset:3px }
.cinematic-card-enter-active { transition:opacity .55s ease, transform .7s cubic-bezier(.16,1,.3,1) }
.cinematic-card-leave-active { transition:opacity .25s ease }
.cinematic-card-enter-from { opacity:0; transform:translateY(1.2rem) }
.cinematic-card--hero.cinematic-card-enter-from { transform:translateY(-50%) scale(.94) }
.cinematic-card--chapter.cinematic-card-enter-from { transform:translate(-50%,-50%) scale(.9) }
.cinematic-card-leave-to { opacity:0 }
.cinematic-reel-photo-enter-active { transition:opacity .35s ease, transform .5s cubic-bezier(.16,1,.3,1) }
.cinematic-reel-photo-leave-active { transition:opacity .2s ease, transform .2s ease }
.cinematic-reel-photo-enter-from { opacity:0; transform:translateX(1.5rem) rotate(4deg) }
.cinematic-reel-photo-leave-to { opacity:0; transform:translateX(-1rem) rotate(-2deg) }
@keyframes cinematic-ken-burns { from { transform:scale(1.08) } to { transform:scale(1) } }
@keyframes cinematic-strip-in { from { opacity:0; scale:.4 } to { scale:1 } }
@media (prefers-reduced-motion:reduce) {
  .cinematic-photo-frame img,.cinematic-reel-strip li { animation:none }
  .cinematic-card-enter-active,.cinematic-card-leave-active,.cinematic-reel-photo-enter-active,.cinematic-reel-photo-leave-active { transition:none }
}
</style>
