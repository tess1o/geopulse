<template>
  <BaseCard v-if="shouldRenderSection" class="immich-photos-card" :class="{ 'immich-photos-card--rewind': isRewind }">
    <div class="immich-photos-header">
      <div>
        <p v-if="isRewind" class="rewind-eyebrow"><i class="pi pi-images"></i> {{ t('analytics.immichPhotos.photoMoments') }}</p>
        <h3 class="section-title">{{ title }}</h3>
        <p v-if="isRewind" class="rewind-description">{{ t('analytics.immichPhotos.rewindDescription') }}</p>
      </div>
      <div class="immich-photos-header-right">
        <span v-if="!isRewind && latestPhotos.length > 0" class="immich-photos-count">
          {{ latestPhotos.length }}
          <template v-if="totalPhotos > latestPhotos.length">/ {{ totalPhotos }}</template>
        </span>
        <Button
          v-if="canLoadMore"
          :label="t('analytics.immichPhotos.loadMore', { count: DEFAULT_LIMIT })"
          icon="pi pi-plus"
          size="small"
          text
          :loading="isLoadingMore"
          @click="handleLoadMore"
        />
        <Button
          v-if="isRewind && latestPhotos.length > 0"
          :label="t('analytics.immichPhotos.showRandomMemories')"
          icon="pi pi-refresh"
          size="small"
          text
          :loading="rewindRandomizing"
          @click="showRandomMemories"
        />
        <Button
          v-if="canLoadAll"
          :label="loadAllButtonLabel"
          icon="pi pi-images"
          size="small"
          text
          :loading="galleryLoading"
          @click="handleLoadAll"
        />
      </div>
    </div>
    <div v-if="showLatestCoverageHint" class="immich-photos-coverage-hint">
      {{ t('analytics.immichPhotos.coverageHint', { shown: latestPhotos.length, total: totalPhotos }) }}
    </div>

    <div v-if="latestPhotosLoading && latestPhotos.length === 0" class="immich-photos-loading">
      <ProgressSpinner />
    </div>
    <div v-else-if="latestPhotos.length === 0" class="immich-photos-empty">
      <i class="pi pi-camera"></i>
      <span>{{ emptyMessage }}</span>
    </div>
    <div v-else-if="isRewind" ref="rewindGridElement" class="rewind-justified-grid">
      <div
        v-for="(row, rowIndex) in rewindPhotoRows"
        :key="`rewind-row-${rowIndex}`"
        class="rewind-justified-row"
        :style="{ height: `${row.height}px` }"
      >
        <button
          v-for="item in row.items"
          :key="item.photo.id"
          class="immich-photo-tile rewind-justified-tile"
          type="button"
          :style="{ width: `${item.width}px` }"
          @click="openPhotoViewer(displayedPhotos, item.index)"
        >
          <img
            v-if="getPhotoBlobUrl(item.photo.id)"
            :src="getPhotoBlobUrl(item.photo.id)"
            :alt="item.photo.originalFileName || t('analytics.immichPhotos.photoAltFallback')"
            @load="captureRewindThumbnailDimensions(item.photo, $event)"
          />
          <div v-else class="immich-photo-placeholder">
            <i class="pi pi-image"></i>
          </div>
          <div class="immich-photo-date immich-photo-date--overlay">
            {{ formatRewindPhotoDate(item.photo.takenAt) }}
          </div>
        </button>
      </div>
    </div>
    <div v-else class="immich-photos-grid">
      <button
        v-for="(photo, index) in displayedPhotos"
        :key="photo.id"
        class="immich-photo-tile"
        :class="{ 'immich-photo-tile--featured': isRewind && index === 0 }"
        type="button"
        @click="openPhotoViewer(displayedPhotos, index)"
      >
        <div class="immich-photo-thumb">
          <img
            v-if="getPhotoBlobUrl(photo.id)"
            :src="getPhotoBlobUrl(photo.id)"
            :alt="photo.originalFileName || t('analytics.immichPhotos.photoAltFallback')"
          />
          <div v-else class="immich-photo-placeholder">
            <i class="pi pi-image"></i>
          </div>
        </div>
        <div class="immich-photo-date" :class="{ 'immich-photo-date--overlay': isRewind }">
          {{ isRewind ? formatRewindPhotoDate(photo.takenAt) : formatPhotoDate(photo.takenAt) }}
        </div>
      </button>
    </div>
    <div v-if="latestPhotosLoading && latestPhotos.length > 0" class="immich-photos-loading-inline">
      <ProgressSpinner stroke-width="6" />
      <span>{{ t('analytics.immichPhotos.loadingMore') }}</span>
    </div>
    <div v-if="photosError" class="immich-photos-error">
      {{ photosError }}
    </div>
  </BaseCard>

  <PhotoViewerDialog
    v-model:visible="photoViewerVisible"
    :photos="photoViewerPhotos"
    :initial-photo-index="photoViewerIndex"
    :allow-show-on-map="showOnMapEnabled"
    :preloaded-blob-url-resolver="getPhotoBlobUrl"
    @show-on-map="handleShowOnMap"
    @close="closePhotoViewer"
  />

  <Dialog
    v-model:visible="galleryVisible"
    modal
    :header="t('analytics.immichPhotos.galleryHeader')"
    class="gp-dialog-xl"
    :content-style="{ padding: '1rem' }"
  >
    <div class="gallery-meta">
      <span v-if="isRewind">{{ t('analytics.immichPhotos.galleryMetaRewind', { count: galleryPhotos.length }, galleryPhotos.length) }}</span>
      <span v-else>{{ t('analytics.immichPhotos.galleryMetaDefault', { shown: galleryPhotos.length, total: totalPhotos }) }}</span>
    </div>

    <div v-if="galleryLoading && galleryPhotos.length === 0" class="immich-photos-loading">
      <ProgressSpinner />
    </div>
    <div v-else-if="galleryPhotos.length === 0" class="immich-photos-empty">
      <i class="pi pi-camera"></i>
      <span>{{ t('analytics.immichPhotos.noPhotosAvailable') }}</span>
    </div>
    <div v-else class="immich-photos-grid gallery-grid">
      <button
        v-for="(photo, index) in galleryPagedPhotos"
        :key="`gallery-${photo.id}`"
        class="immich-photo-tile"
        type="button"
        @click="openGalleryPhotoViewer(index)"
      >
        <div class="immich-photo-thumb">
          <img
            v-if="getPhotoBlobUrl(photo.id)"
            :src="getPhotoBlobUrl(photo.id)"
            :alt="photo.originalFileName || t('analytics.immichPhotos.photoAltFallback')"
          />
          <div v-else class="immich-photo-placeholder">
            <i class="pi pi-image"></i>
          </div>
        </div>
        <div class="immich-photo-date">
          {{ formatPhotoDate(photo.takenAt) }}
        </div>
      </button>
    </div>

    <Paginator
      v-if="galleryPhotos.length > galleryRows"
      :first="galleryFirst"
      :rows="galleryRows"
      :total-records="galleryPhotos.length"
      :rows-per-page-options="[40, 60, 100]"
      @page="handleGalleryPage"
    />
  </Dialog>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'
import ProgressSpinner from 'primevue/progressspinner'
import Dialog from 'primevue/dialog'
import Paginator from 'primevue/paginator'
import { useToast } from 'primevue/usetoast'

import BaseCard from '@/components/ui/base/BaseCard.vue'
import PhotoViewerDialog from '@/components/dialogs/PhotoViewerDialog.vue'

import { useImmichStore } from '@/stores/immich'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'
import { imageService } from '@/utils/imageService'
import { useTimezone } from '@/composables/useTimezone'
import { buildJustifiedPhotoRows } from '@/utils/justifiedPhotoLayout'
import { getCuratedPhotoMemories, selectTimeSpreadPhotoMemories, shufflePhotoMemories } from '@/utils/photoMemoryCuration'
import { t as translate } from '@/locales'

const { t } = useI18n()

const DEFAULT_LIMIT = 20
const DEFAULT_FILTER_CACHE_TTL_MS = 60000
const DEFAULT_FILTER_CACHE_MAX_ENTRIES = 10
const MAP_COORDINATE_PRECISION = 4
const inMemoryFilterDatasetCache = new Map()
const inMemoryFilterDatasetInFlightRequests = new Map()

const props = defineProps({
  title: {
    type: String,
    required: true
  },
  searchParams: {
    type: Object,
    default: null
  },
  emptyMessage: {
    type: String,
    default: () => translate('analytics.immichPhotos.defaultEmptyMessage')
  },
  showOnMapEnabled: {
    type: Boolean,
    default: true
  },
  presentation: {
    type: String,
    default: 'default'
  },
  loadMapMarkers: {
    type: Boolean,
    default: true
  },
  useStorePhotos: {
    type: Boolean,
    default: false
  },
  latestMaxOnPage: {
    type: Number,
    default: 100
  },
  inMemoryFilter: {
    type: Function,
    default: null
  },
  inMemoryFilterCacheKey: {
    type: String,
    default: ''
  },
  inMemoryFilterCacheTtlMs: {
    type: Number,
    default: DEFAULT_FILTER_CACHE_TTL_MS
  },
  inMemoryFilterCacheMaxEntries: {
    type: Number,
    default: DEFAULT_FILTER_CACHE_MAX_ENTRIES
  }
})

const emit = defineEmits(['latest-photos-change', 'latest-photos-settled', 'map-markers-change', 'show-on-map'])

const toast = useToast()
const immichStore = useImmichStore()
const timezone = useTimezone()

const latestPhotos = ref([])
const totalPhotos = ref(0)
const latestPhotosLoading = ref(false)
const latestPhotosLoadingMode = ref(null)
const photosError = ref(null)
const mapMarkerGroups = ref([])
const mapMarkersLoading = ref(false)

const photoBlobUrls = ref(new Map())
const photoBlobLoadingIds = ref(new Set())
let photoBlobContextToken = 0

const currentLimit = ref(DEFAULT_LIMIT)
let latestRequestToken = 0
let galleryRequestToken = 0
let mapMarkersRequestToken = 0

const galleryVisible = ref(false)
const galleryLoading = ref(false)
const galleryPhotos = ref([])
const galleryFirst = ref(0)
const galleryRows = ref(60)

const photoViewerVisible = ref(false)
const photoViewerIndex = ref(0)
const photoViewerPhotos = ref([])
const rewindRandomPhotos = ref([])
const rewindRandomPhotoDeck = ref([])
const rewindRandomizing = ref(false)
const rewindGridElement = ref(null)
const rewindGridWidth = ref(0)
const rewindThumbnailDimensions = ref(new Map())
let rewindGridResizeObserver = null

const immichConfigChecked = ref(false)
const mapMarkerPhotosCache = new Map()
const mapMarkerPhotosInFlight = new Map()

const showSection = computed(() => immichConfigChecked.value && immichStore.isConfigured)
const isRewind = computed(() => props.presentation === 'rewind')
const shouldRenderSection = computed(() => showSection.value && (!isRewind.value || latestPhotosLoading.value || latestPhotos.value.length > 0))
const initialLatestLimit = computed(() => isRewind.value ? null : DEFAULT_LIMIT)
const isLoadingMore = computed(() => latestPhotosLoading.value && latestPhotosLoadingMode.value === 'more')
const hasInMemoryFilter = computed(() => typeof props.inMemoryFilter === 'function')
const safeLatestMaxOnPage = computed(() => {
  const value = Number(props.latestMaxOnPage)
  if (!Number.isFinite(value) || value < DEFAULT_LIMIT) {
    return DEFAULT_LIMIT
  }
  return Math.floor(value)
})
const canLoadMore = computed(() =>
  !isRewind.value &&
  totalPhotos.value > latestPhotos.value.length &&
  latestPhotos.value.length < safeLatestMaxOnPage.value &&
  !latestPhotosLoading.value
)
const canLoadAll = computed(() =>
  (isRewind.value && latestPhotos.value.length > 0) ||
  totalPhotos.value > DEFAULT_LIMIT ||
  galleryPhotos.value.length > 0
)
const galleryPagedPhotos = computed(() => {
  const start = galleryFirst.value
  const end = start + galleryRows.value
  return galleryPhotos.value.slice(start, end)
})
const showLatestCoverageHint = computed(() =>
  !isRewind.value &&
  latestPhotos.value.length > 0 &&
  totalPhotos.value > latestPhotos.value.length
)
const loadAllButtonLabel = computed(() => {
  if (isRewind.value) {
    return t('analytics.immichPhotos.browseAllPhotos')
  }
  if (totalPhotos.value <= 0) {
    return t('analytics.immichPhotos.openFullGallery')
  }
  return t('analytics.immichPhotos.openFullGalleryCount', { count: totalPhotos.value })
})
const displayedPhotos = computed(() => {
  if (!isRewind.value) return latestPhotos.value
  return rewindRandomPhotos.value.length > 0
    ? rewindRandomPhotos.value
    : selectTimeSpreadPhotoMemories(latestPhotos.value, formatLocalDay)
})
const rewindPhotoRows = computed(() => {
  const photos = displayedPhotos.value.map((photo) => {
    const dimensions = rewindThumbnailDimensions.value.get(photo.id)
    return dimensions ? { ...photo, ...dimensions } : photo
  })
  return buildJustifiedPhotoRows(photos, rewindGridWidth.value, {
    targetRowHeight: rewindGridWidth.value && rewindGridWidth.value < 640 ? 170 : 240
  })
})
const normalizedInMemoryFilterCacheKey = computed(() => {
  return (props.inMemoryFilterCacheKey || '').trim()
})
const safeInMemoryFilterCacheTtlMs = computed(() => {
  const ttl = Number(props.inMemoryFilterCacheTtlMs)
  if (!Number.isFinite(ttl) || ttl <= 0) {
    return DEFAULT_FILTER_CACHE_TTL_MS
  }
  return Math.floor(ttl)
})
const safeInMemoryFilterCacheMaxEntries = computed(() => {
  const maxEntries = Number(props.inMemoryFilterCacheMaxEntries)
  if (!Number.isFinite(maxEntries) || maxEntries < 1) {
    return DEFAULT_FILTER_CACHE_MAX_ENTRIES
  }
  return Math.floor(maxEntries)
})

const normalizedBaseParams = computed(() => normalizeBaseParams(props.searchParams))
const hasValidSearchParams = computed(() => {
  const params = normalizedBaseParams.value
  return !!params?.startDate && !!params?.endDate
})
const searchSignature = computed(() => {
  const params = normalizedBaseParams.value
  if (!params) {
    return ''
  }

  return JSON.stringify({
    startDate: params.startDate,
    endDate: params.endDate,
    latitude: params.latitude ?? null,
    longitude: params.longitude ?? null,
    radiusMeters: params.radiusMeters ?? null,
    city: params.city ?? null,
    country: params.country ?? null
  })
})

const normalizePhoto = (photo) => ({
  ...photo,
  thumbnailUrl: photo.thumbnailUrl ? photo.thumbnailUrl.replace(/^\/api\/v1/, '') : null,
  previewUrl: photo.previewUrl ? photo.previewUrl.replace(/^\/api\/v1/, '') : null,
  downloadUrl: photo.downloadUrl ? photo.downloadUrl.replace(/^\/api\/v1/, '') : null
})

const buildMarkerKey = (latitude, longitude, precision = MAP_COORDINATE_PRECISION) => {
  if (typeof latitude !== 'number' || typeof longitude !== 'number') {
    return ''
  }

  const factor = 10 ** precision
  const roundedLat = Math.round(latitude * factor) / factor
  const roundedLng = Math.round(longitude * factor) / factor
  return `${roundedLat},${roundedLng}`
}

const buildMarkerGroupsFromPhotos = (photos, { includePhotos = false } = {}) => {
  const groups = new Map()

  ;(Array.isArray(photos) ? photos : []).forEach((photo) => {
    if (typeof photo?.latitude !== 'number' || typeof photo?.longitude !== 'number') {
      return
    }

    const markerKey = buildMarkerKey(photo.latitude, photo.longitude)
    if (!markerKey) {
      return
    }

    if (!groups.has(markerKey)) {
      groups.set(markerKey, {
        latitude: photo.latitude,
        longitude: photo.longitude,
        markerKey,
        count: 0,
        latestTakenAt: photo.takenAt || null,
        photos: includePhotos ? [] : undefined
      })
    }

    const group = groups.get(markerKey)
    group.count += 1

    if (photo.takenAt && (!group.latestTakenAt || photo.takenAt > group.latestTakenAt)) {
      group.latestTakenAt = photo.takenAt
    }

    if (includePhotos && Array.isArray(group.photos)) {
      group.photos.push(photo)
    }
  })

  return Array.from(groups.values())
    .sort((a, b) => {
      if (!a.latestTakenAt && !b.latestTakenAt) return 0
      if (!a.latestTakenAt) return 1
      if (!b.latestTakenAt) return -1
      return a.latestTakenAt < b.latestTakenAt ? 1 : -1
    })
}

const getInMemoryFilterDatasetCacheKey = () => {
  if (!hasInMemoryFilter.value || !searchSignature.value) {
    return null
  }

  const scopeKey = normalizedInMemoryFilterCacheKey.value || props.title
  return `${scopeKey}::${searchSignature.value}`
}

const evictExpiredInMemoryFilterDatasetCache = () => {
  const now = Date.now()
  inMemoryFilterDatasetCache.forEach((entry, key) => {
    if (!entry || entry.expiresAtEpochMs <= now) {
      inMemoryFilterDatasetCache.delete(key)
      inMemoryFilterDatasetInFlightRequests.delete(key)
    }
  })

  while (inMemoryFilterDatasetCache.size > safeInMemoryFilterCacheMaxEntries.value) {
    const oldestKey = inMemoryFilterDatasetCache.keys().next().value
    if (!oldestKey) {
      break
    }
    inMemoryFilterDatasetCache.delete(oldestKey)
    inMemoryFilterDatasetInFlightRequests.delete(oldestKey)
  }
}

const getCachedFilteredDataset = () => {
  const cacheKey = getInMemoryFilterDatasetCacheKey()
  if (!cacheKey) {
    return null
  }

  evictExpiredInMemoryFilterDatasetCache()
  const cached = inMemoryFilterDatasetCache.get(cacheKey)
  if (!cached) {
    return null
  }

  // Refresh insertion order to behave as LRU for max-size eviction.
  inMemoryFilterDatasetCache.delete(cacheKey)
  inMemoryFilterDatasetCache.set(cacheKey, cached)
  return cached.photos
}

const setCachedFilteredDataset = (photos) => {
  const cacheKey = getInMemoryFilterDatasetCacheKey()
  if (!cacheKey) {
    return
  }

  if (inMemoryFilterDatasetCache.has(cacheKey)) {
    inMemoryFilterDatasetCache.delete(cacheKey)
  }

  inMemoryFilterDatasetCache.set(cacheKey, {
    photos: Array.isArray(photos) ? [...photos] : [],
    expiresAtEpochMs: Date.now() + safeInMemoryFilterCacheTtlMs.value
  })
  evictExpiredInMemoryFilterDatasetCache()
}

const applyInMemoryFilter = (photos) => {
  if (!hasInMemoryFilter.value || !Array.isArray(photos)) {
    return Array.isArray(photos) ? photos : []
  }

  try {
    return photos.filter((photo) => props.inMemoryFilter(photo))
  } catch (err) {
    console.error('Failed to apply in-memory Immich photo filter:', err)
    return []
  }
}

const getFilteredPhotoDataset = async () => {
  const cacheKey = getInMemoryFilterDatasetCacheKey()
  if (!cacheKey) {
    const { photos } = await searchPhotos(null)
    return applyInMemoryFilter(photos)
  }

  const cached = getCachedFilteredDataset()
  if (cached) {
    return cached
  }

  const inFlight = inMemoryFilterDatasetInFlightRequests.get(cacheKey)
  if (inFlight) {
    return inFlight
  }

  const requestPromise = (async () => {
    const { photos } = await searchPhotos(null)
    const filteredPhotos = applyInMemoryFilter(photos)
    setCachedFilteredDataset(filteredPhotos)
    return filteredPhotos
  })()

  inMemoryFilterDatasetInFlightRequests.set(cacheKey, requestPromise)

  try {
    return await requestPromise
  } finally {
    if (inMemoryFilterDatasetInFlightRequests.get(cacheKey) === requestPromise) {
      inMemoryFilterDatasetInFlightRequests.delete(cacheKey)
    }
  }
}

const normalizeBaseParams = (rawParams) => {
  if (!rawParams || typeof rawParams !== 'object') {
    return null
  }

  const params = {
    startDate: rawParams.startDate || null,
    endDate: rawParams.endDate || null
  }

  if (typeof rawParams.latitude === 'number' && Number.isFinite(rawParams.latitude)) {
    params.latitude = rawParams.latitude
  }
  if (typeof rawParams.longitude === 'number' && Number.isFinite(rawParams.longitude)) {
    params.longitude = rawParams.longitude
  }
  if (typeof rawParams.radiusMeters === 'number' && Number.isFinite(rawParams.radiusMeters)) {
    params.radiusMeters = rawParams.radiusMeters
  }

  const city = typeof rawParams.city === 'string' ? rawParams.city.trim() : null
  if (city) {
    params.city = city
  }

  const country = typeof rawParams.country === 'string' ? rawParams.country.trim() : null
  if (country) {
    params.country = country
  }

  return params
}

const resetPhotoState = ({ resetLimit = true } = {}) => {
  latestRequestToken += 1
  galleryRequestToken += 1
  mapMarkersRequestToken += 1
  photoBlobContextToken += 1

  latestPhotos.value = []
  totalPhotos.value = 0
  latestPhotosLoading.value = false
  latestPhotosLoadingMode.value = null
  photosError.value = null
  mapMarkerGroups.value = []
  mapMarkersLoading.value = false
  mapMarkerPhotosCache.clear()
  mapMarkerPhotosInFlight.clear()

  galleryVisible.value = false
  galleryLoading.value = false
  galleryPhotos.value = []
  galleryFirst.value = 0
  galleryRows.value = 60

  photoViewerVisible.value = false
  photoViewerPhotos.value = []
  photoViewerIndex.value = 0
  rewindRandomPhotos.value = []
  rewindRandomPhotoDeck.value = []
  rewindRandomizing.value = false
  rewindThumbnailDimensions.value = new Map()

  if (resetLimit) {
    currentLimit.value = initialLatestLimit.value
  }

  clearPhotoBlobs()
}

const clearPhotoBlobs = () => {
  photoBlobUrls.value.forEach((blobUrl) => {
    imageService.revokeBlobUrl(blobUrl)
  })
  photoBlobUrls.value = new Map()
  photoBlobLoadingIds.value = new Set()
}

const sortPhotosByTakenAtDesc = (photos) => {
  return [...(Array.isArray(photos) ? photos : [])].sort((a, b) => {
    const takenAtA = a?.takenAt || ''
    const takenAtB = b?.takenAt || ''
    if (takenAtA === takenAtB) return 0
    return takenAtA < takenAtB ? 1 : -1
  })
}

const formatLocalDay = (takenAt) => timezone.format(takenAt, 'YYYY-MM-DD')

const refreshRewindGridWidth = () => {
  rewindGridWidth.value = Math.floor(rewindGridElement.value?.clientWidth || 0)
}

const observeRewindGrid = () => {
  if (!rewindGridResizeObserver && window.ResizeObserver && rewindGridElement.value) {
    rewindGridResizeObserver = new ResizeObserver(refreshRewindGridWidth)
    rewindGridResizeObserver.observe(rewindGridElement.value)
  }
}

const captureRewindThumbnailDimensions = (photo, event) => {
  if (!isRewind.value || !photo?.id) return
  const width = event.target?.naturalWidth
  const height = event.target?.naturalHeight
  if (!width || !height) return
  const previous = rewindThumbnailDimensions.value.get(photo.id)
  if (previous?.width === width && previous?.height === height) return
  rewindThumbnailDimensions.value = new Map(rewindThumbnailDimensions.value).set(photo.id, { width, height })
}

const buildSearchParams = (limit = currentLimit.value) => {
  const baseParams = normalizedBaseParams.value
  if (!baseParams) {
    return null
  }

  const params = { ...baseParams }
  if (typeof limit === 'number' && Number.isFinite(limit) && limit > 0) {
    params.limit = limit
  }
  return params
}

const fetchStoreBackedPhotos = async () => {
  const baseParams = normalizedBaseParams.value
  if (!baseParams?.startDate || !baseParams?.endDate) {
    return []
  }

  await immichStore.fetchPhotos(baseParams.startDate, baseParams.endDate)
  return sortPhotosByTakenAtDesc((immichStore.photos || []).map(normalizePhoto))
}

const searchPhotos = async (limit = currentLimit.value) => {
  if (props.useStorePhotos) {
    const allPhotos = await fetchStoreBackedPhotos()
    const visiblePhotos = typeof limit === 'number' && Number.isFinite(limit) && limit > 0
      ? allPhotos.slice(0, limit)
      : allPhotos
    return {
      photos: visiblePhotos,
      totalCount: allPhotos.length
    }
  }

  const params = buildSearchParams(limit)
  if (!params) {
    return { photos: [], totalCount: 0 }
  }

  const payload = await immichStore.searchPhotos(params)
  const photos = (Array.isArray(payload.photos) ? payload.photos : []).map(normalizePhoto)
  const totalCount = Number(payload.totalCount || photos.length)
  return { photos, totalCount }
}

const searchPhotoMapMarkers = async () => {
  if (props.useStorePhotos) {
    const allPhotos = await fetchStoreBackedPhotos()
    const markers = buildMarkerGroupsFromPhotos(allPhotos, { includePhotos: true }).map((marker) => ({
      latitude: marker.latitude,
      longitude: marker.longitude,
      count: Number(marker.count || 0),
      latestTakenAt: marker.latestTakenAt || null,
      markerKey: marker.markerKey,
      singlePhoto: marker.count === 1 && Array.isArray(marker.photos) && marker.photos.length === 1
        ? marker.photos[0]
        : null
    }))
    const geotaggedPhotos = markers.reduce((acc, marker) => acc + Number(marker.count || 0), 0)

    return {
      markers,
      totalPhotos: allPhotos.length,
      geotaggedPhotos
    }
  }

  const params = buildSearchParams(null)
  if (!params) {
    return { markers: [], totalPhotos: 0, geotaggedPhotos: 0 }
  }

  params.coordinatePrecision = MAP_COORDINATE_PRECISION
  const payload = await immichStore.fetchPhotoMapMarkers(params)
  const markers = Array.isArray(payload.markers) ? payload.markers : []
  const totalPhotosCount = Number(payload.totalPhotos || 0)
  const geotaggedPhotos = Number(payload.geotaggedPhotos || markers.reduce((acc, marker) => acc + Number(marker?.count || 0), 0))

  return {
    markers: markers.map((marker) => ({
      latitude: marker.latitude,
      longitude: marker.longitude,
      count: Number(marker.count || 0),
      latestTakenAt: marker.latestTakenAt || null,
      markerKey: buildMarkerKey(marker.latitude, marker.longitude),
      singlePhoto: marker.singlePhoto ? normalizePhoto(marker.singlePhoto) : null
    })),
    totalPhotos: totalPhotosCount,
    geotaggedPhotos
  }
}

const getKnownPhotosById = () => {
  const photoMap = new Map()
  ;[latestPhotos.value, galleryPhotos.value].forEach((collection) => {
    collection.forEach((photo) => {
      if (photo?.id) {
        photoMap.set(photo.id, photo)
      }
    })
  })

  mapMarkerPhotosCache.forEach((photos) => {
    if (!Array.isArray(photos)) {
      return
    }
    photos.forEach((photo) => {
      if (photo?.id && !photoMap.has(photo.id)) {
        photoMap.set(photo.id, photo)
      }
    })
  })

  return photoMap
}

const searchPhotosForMarker = async ({ markerLatitude, markerLongitude, limit = null }) => {
  if (props.useStorePhotos) {
    const allPhotos = await fetchStoreBackedPhotos()
    const markerKey = buildMarkerKey(markerLatitude, markerLongitude)
    const markerPhotos = allPhotos.filter((photo) => buildMarkerKey(photo?.latitude, photo?.longitude) === markerKey)
    const photos = typeof limit === 'number' && Number.isFinite(limit) && limit > 0
      ? markerPhotos.slice(0, limit)
      : markerPhotos

    return {
      photos,
      totalCount: markerPhotos.length
    }
  }

  const params = buildSearchParams(null)
  if (!params) {
    return { photos: [], totalCount: 0 }
  }

  params.coordinatePrecision = MAP_COORDINATE_PRECISION
  params.markerLatitude = markerLatitude
  params.markerLongitude = markerLongitude
  if (typeof limit === 'number' && Number.isFinite(limit) && limit > 0) {
    params.limit = limit
  }

  const payload = await immichStore.fetchPhotosForMapMarker(params)
  const photos = (Array.isArray(payload.photos) ? payload.photos : []).map(normalizePhoto)
  const totalCount = Number(payload.totalCount || photos.length)
  return { photos, totalCount }
}

const loadMissingPhotoBlobs = async (photos, contextToken = photoBlobContextToken) => {
  const photosToLoad = photos.filter((photo) => {
    return !!photo?.thumbnailUrl &&
      !!photo?.id &&
      !photoBlobUrls.value.has(photo.id) &&
      !photoBlobLoadingIds.value.has(photo.id)
  })

  if (photosToLoad.length === 0) {
    return
  }

  photosToLoad.forEach((photo) => {
    const nextLoading = new Set(photoBlobLoadingIds.value)
    nextLoading.add(photo.id)
    photoBlobLoadingIds.value = nextLoading
  })

  await Promise.all(photosToLoad.map(async (photo) => {
    let loadedBlobUrl = null

    try {
      loadedBlobUrl = await imageService.loadAuthenticatedImage(photo.thumbnailUrl)
      if (contextToken !== photoBlobContextToken) {
        if (loadedBlobUrl) {
          imageService.revokeBlobUrl(loadedBlobUrl)
        }
        return
      }

      const nextMap = new Map(photoBlobUrls.value)
      const previousBlob = nextMap.get(photo.id)
      if (previousBlob && previousBlob !== loadedBlobUrl) {
        imageService.revokeBlobUrl(previousBlob)
      }
      nextMap.set(photo.id, loadedBlobUrl)
      photoBlobUrls.value = nextMap
    } catch {
      if (loadedBlobUrl) {
        imageService.revokeBlobUrl(loadedBlobUrl)
      }
    } finally {
      if (contextToken === photoBlobContextToken) {
        const nextLoading = new Set(photoBlobLoadingIds.value)
        nextLoading.delete(photo.id)
        photoBlobLoadingIds.value = nextLoading
      }
    }
  }))
}

// The photo list is final once the search answers; thumbnails load afterwards and may never arrive.
const settleLatestPhotos = (requestToken) => {
  if (requestToken === latestRequestToken) {
    emit('latest-photos-settled', latestPhotos.value)
  }
}

const fetchLatestPhotos = async ({ append = false, mode = 'initial' } = {}) => {
  if (!showSection.value || !hasValidSearchParams.value) {
    resetPhotoState({ resetLimit: false })
    return
  }

  const requestToken = ++latestRequestToken
  latestPhotosLoading.value = true
  latestPhotosLoadingMode.value = mode
  photosError.value = null

  try {
    if (hasInMemoryFilter.value) {
      const filteredDataset = await getFilteredPhotoDataset()
      if (requestToken !== latestRequestToken) {
        return
      }

      totalPhotos.value = filteredDataset.length
      const visibleLimit = Number.isFinite(currentLimit.value)
        ? Math.min(currentLimit.value, safeLatestMaxOnPage.value)
        : filteredDataset.length
      latestPhotos.value = filteredDataset.slice(0, visibleLimit)
      settleLatestPhotos(requestToken)
      await loadMissingPhotoBlobs(displayedPhotos.value, photoBlobContextToken)
      return
    }

    const { photos, totalCount } = await searchPhotos(currentLimit.value)
    if (requestToken !== latestRequestToken) {
      return
    }

    totalPhotos.value = totalCount
    if (append) {
      const existingIds = new Set(latestPhotos.value.map((photo) => photo.id))
      const appendedPhotos = photos.filter((photo) => !existingIds.has(photo.id))
      latestPhotos.value = [...latestPhotos.value, ...appendedPhotos]
    } else {
      latestPhotos.value = photos
    }

    settleLatestPhotos(requestToken)
    await loadMissingPhotoBlobs(displayedPhotos.value, photoBlobContextToken)
  } catch (err) {
    if (requestToken !== latestRequestToken) {
      return
    }

    if (!append) {
      latestPhotos.value = []
      totalPhotos.value = 0
      clearPhotoBlobs()
    }
    photosError.value = formatApiErrorDetail(err, t('analytics.immichPhotos.loadFailed'))
    settleLatestPhotos(requestToken)
  } finally {
    if (requestToken === latestRequestToken) {
      latestPhotosLoading.value = false
      latestPhotosLoadingMode.value = null
    }
  }
}

const fetchMapMarkerGroups = async () => {
  if (!showSection.value || !hasValidSearchParams.value) {
    mapMarkerGroups.value = []
    return
  }

  const requestToken = ++mapMarkersRequestToken
  mapMarkersLoading.value = true

  try {
    if (hasInMemoryFilter.value) {
      const filteredDataset = await getFilteredPhotoDataset()
      if (requestToken !== mapMarkersRequestToken) {
        return
      }

      mapMarkerGroups.value = buildMarkerGroupsFromPhotos(filteredDataset, { includePhotos: true })
      totalPhotos.value = Math.max(totalPhotos.value, filteredDataset.length)
      return
    }

    const { markers, totalPhotos: markerTotalPhotos } = await searchPhotoMapMarkers()
    if (requestToken !== mapMarkersRequestToken) {
      return
    }

    mapMarkerGroups.value = markers
    if (Number.isFinite(markerTotalPhotos) && markerTotalPhotos > 0) {
      totalPhotos.value = Math.max(totalPhotos.value, markerTotalPhotos)
    }
  } catch (err) {
    if (requestToken !== mapMarkersRequestToken) {
      return
    }
    mapMarkerGroups.value = []
    console.warn('Failed to load map marker groups:', err)
  } finally {
    if (requestToken === mapMarkersRequestToken) {
      mapMarkersLoading.value = false
    }
  }
}

const fetchAllPhotosForGallery = async () => {
  const requestToken = ++galleryRequestToken
  galleryLoading.value = true
  photosError.value = null

  try {
    if (isRewind.value && latestPhotos.value.length === totalPhotos.value) {
      galleryPhotos.value = latestPhotos.value
      galleryFirst.value = 0
      await loadMissingPhotoBlobs(galleryPagedPhotos.value, photoBlobContextToken)
      return
    }

    if (hasInMemoryFilter.value) {
      const filteredDataset = await getFilteredPhotoDataset()
      if (requestToken !== galleryRequestToken) {
        return
      }

      galleryPhotos.value = filteredDataset
      totalPhotos.value = filteredDataset.length
      galleryFirst.value = 0
      await loadMissingPhotoBlobs(galleryPagedPhotos.value, photoBlobContextToken)
      return
    }

    const { photos, totalCount } = await searchPhotos(null)
    if (requestToken !== galleryRequestToken) {
      return
    }

    galleryPhotos.value = photos
    totalPhotos.value = totalCount
    galleryFirst.value = 0
    await loadMissingPhotoBlobs(galleryPagedPhotos.value, photoBlobContextToken)
  } catch (err) {
    if (requestToken !== galleryRequestToken) {
      return
    }

    photosError.value = formatApiErrorDetail(err, t('analytics.immichPhotos.galleryLoadFailed'))
    toast.add({
      severity: 'error',
      summary: t('analytics.immichPhotos.galleryLoadFailedSummary'),
      detail: photosError.value,
      life: 5000
    })
  } finally {
    if (requestToken === galleryRequestToken) {
      galleryLoading.value = false
    }
  }
}

const ensureImmichConfig = async () => {
  if (immichConfigChecked.value) {
    return
  }

  try {
    await immichStore.fetchConfig()
  } catch (err) {
    console.warn('Failed to fetch Immich config:', err)
  } finally {
    immichConfigChecked.value = true
    if (!immichStore.isConfigured) {
      emit('latest-photos-settled', [])
    }
  }
}

const handleLoadMore = async () => {
  if (latestPhotosLoading.value || latestPhotos.value.length >= totalPhotos.value) {
    return
  }

  currentLimit.value = Math.min(
    currentLimit.value + DEFAULT_LIMIT,
    safeLatestMaxOnPage.value
  )
  await fetchLatestPhotos({ append: true, mode: 'more' })
}

const showRandomMemories = async () => {
  if (!isRewind.value || rewindRandomizing.value || latestPhotos.value.length === 0) {
    return
  }
  rewindRandomizing.value = true
  const candidates = getCuratedPhotoMemories(latestPhotos.value)
  const previousIds = new Set(displayedPhotos.value.map((photo) => photo.id))
  const candidateIds = new Set(candidates.map((photo) => photo.id))
  let deck = rewindRandomPhotoDeck.value.filter((photo) => candidateIds.has(photo.id))
  const selectionSize = Math.min(6, candidates.length)

  if (deck.length < selectionSize) {
    const queuedIds = new Set(deck.map((photo) => photo.id))
    deck = [...deck, ...shufflePhotoMemories(candidates).filter((photo) => !queuedIds.has(photo.id) && !previousIds.has(photo.id))]
  }
  if (deck.length < selectionSize) {
    const queuedIds = new Set(deck.map((photo) => photo.id))
    deck = [...deck, ...shufflePhotoMemories(candidates).filter((photo) => !queuedIds.has(photo.id))]
  }

  rewindRandomPhotos.value = deck.slice(0, selectionSize)
  rewindRandomPhotoDeck.value = deck.slice(selectionSize)
  await nextTick()
  await loadMissingPhotoBlobs(displayedPhotos.value, photoBlobContextToken)
  rewindRandomizing.value = false
}

const handleLoadAll = async () => {
  galleryVisible.value = true
  if (galleryLoading.value) {
    return
  }

  if (galleryPhotos.value.length >= totalPhotos.value && galleryPhotos.value.length > 0) {
    await loadMissingPhotoBlobs(galleryPagedPhotos.value, photoBlobContextToken)
    return
  }

  await fetchAllPhotosForGallery()
}

const handleGalleryPage = async (event) => {
  galleryFirst.value = event.first
  galleryRows.value = event.rows
  await loadMissingPhotoBlobs(galleryPagedPhotos.value, photoBlobContextToken)
}

const openPhotoViewer = (photos = latestPhotos.value, initialIndex = 0) => {
  const normalizedPhotos = (Array.isArray(photos) ? photos : []).map(normalizePhoto)
  if (normalizedPhotos.length === 0) {
    return
  }

  const safeIndex = Math.min(Math.max(0, initialIndex || 0), normalizedPhotos.length - 1)
  photoViewerPhotos.value = normalizedPhotos
  photoViewerIndex.value = safeIndex
  photoViewerVisible.value = true
}

const openGalleryPhotoViewer = (pageIndex) => {
  openPhotoViewer(galleryPhotos.value, galleryFirst.value + pageIndex)
}

const closePhotoViewer = () => {
  photoViewerVisible.value = false
  photoViewerPhotos.value = []
}

const handleShowOnMap = async (photo) => {
  if (!props.showOnMapEnabled) {
    return
  }

  if (galleryVisible.value) {
    galleryVisible.value = false
    await nextTick()
  }
  emit('show-on-map', photo)
}

const loadPhotosForMarkerGroup = async (markerGroup) => {
  if (Array.isArray(markerGroup?.photos) && markerGroup.photos.length > 0) {
    return markerGroup.photos
  }

  const markerLatitude = Number(markerGroup?.latitude)
  const markerLongitude = Number(markerGroup?.longitude)
  if (!Number.isFinite(markerLatitude) || !Number.isFinite(markerLongitude)) {
    return []
  }

  const markerKey = markerGroup?.markerKey || buildMarkerKey(markerLatitude, markerLongitude)
  if (!markerKey) {
    return []
  }

  const cachedMarkerPhotos = mapMarkerPhotosCache.get(markerKey)
  if (Array.isArray(cachedMarkerPhotos) && cachedMarkerPhotos.length > 0) {
    return cachedMarkerPhotos
  }

  const existingInFlight = mapMarkerPhotosInFlight.get(markerKey)
  if (existingInFlight) {
    return await existingInFlight
  }

  const loadPromise = (async () => {
    const { photos } = await searchPhotosForMarker({
      markerLatitude,
      markerLongitude,
      limit: null
    })

    const knownPhotosById = getKnownPhotosById()
    const mergedPhotos = photos.map((photo) => knownPhotosById.get(photo.id) || photo)
    mapMarkerPhotosCache.set(markerKey, mergedPhotos)
    return mergedPhotos
  })()

  mapMarkerPhotosInFlight.set(markerKey, loadPromise)
  try {
    return await loadPromise
  } catch (err) {
    console.error('Failed to load marker photos:', err)
    toast.add({
      severity: 'error',
      summary: t('analytics.immichPhotos.mapPreviewFailedSummary'),
      detail: formatApiErrorDetail(err, t('analytics.immichPhotos.markerPhotosLoadFailed')),
      life: 4000
    })
    return []
  } finally {
    if (mapMarkerPhotosInFlight.get(markerKey) === loadPromise) {
      mapMarkerPhotosInFlight.delete(markerKey)
    }
  }
}

const openPhotoViewerForMarker = async (markerGroup) => {
  const childMarkerGroups = Array.isArray(markerGroup?.childMarkerGroups)
    ? markerGroup.childMarkerGroups
    : []

  if (childMarkerGroups.length > 1) {
    const photoCollections = await Promise.all(childMarkerGroups.map((childGroup) => loadPhotosForMarkerGroup(childGroup)))
    const photosById = new Map()
    photoCollections.flat().forEach((photo) => {
      if (photo?.id) {
        photosById.set(photo.id, photo)
      }
    })
    const photos = Array.from(photosById.values())
      .sort((a, b) => {
        if (!a.takenAt && !b.takenAt) return 0
        if (!a.takenAt) return 1
        if (!b.takenAt) return -1
        return a.takenAt < b.takenAt ? 1 : -1
      })

    if (photos.length > 0) {
      openPhotoViewer(photos, 0)
    }
    return
  }

  const photos = await loadPhotosForMarkerGroup(markerGroup)
  if (Array.isArray(photos) && photos.length > 0) {
    openPhotoViewer(photos, 0)
  }
}

const getPhotoBlobUrl = (photoId) => photoBlobUrls.value.get(photoId)

const formatPhotoDate = (dateValue) => {
  if (!dateValue) return t('analytics.immichPhotos.unknownDate')
  return `${timezone.formatDateDisplay(dateValue)} ${timezone.formatTime(dateValue)}`
}

const formatRewindPhotoDate = (dateValue) => dateValue ? timezone.formatDateShort(dateValue) : t('analytics.immichPhotos.unknownDate')

onMounted(async () => {
  await ensureImmichConfig()
  await nextTick()
  refreshRewindGridWidth()
  observeRewindGrid()
})

onBeforeUnmount(() => {
  rewindGridResizeObserver?.disconnect()
  photoBlobContextToken += 1
  clearPhotoBlobs()
})

// Synchronous, so a change is never reported after the settled event that follows it.
watch(latestPhotos, (photos) => {
  emit('latest-photos-change', photos)
}, { immediate: true, flush: 'sync' })

watch(mapMarkerGroups, (groups) => {
  emit('map-markers-change', groups)
}, { immediate: true })

watch(displayedPhotos, async () => {
  await nextTick()
  refreshRewindGridWidth()
  observeRewindGrid()
})

watch(
  [showSection, searchSignature, normalizedInMemoryFilterCacheKey, isRewind, () => props.loadMapMarkers],
  async ([visible]) => {
    resetPhotoState()
    if (!visible || !hasValidSearchParams.value) {
      if (immichConfigChecked.value) {
        emit('latest-photos-settled', [])
      }
      return
    }
    const requests = [fetchLatestPhotos({ append: false, mode: 'initial' })]
    if (props.loadMapMarkers) {
      requests.push(fetchMapMarkerGroups())
    }
    await Promise.all(requests)
  },
  { immediate: true }
)

watch(
  () => galleryPagedPhotos.value,
  (photos) => {
    if (!galleryVisible.value || photos.length === 0) {
      return
    }
    loadMissingPhotoBlobs(photos, photoBlobContextToken)
  }
)

watch(galleryVisible, (visible) => {
  if (!visible || galleryPagedPhotos.value.length === 0) {
    return
  }
  loadMissingPhotoBlobs(galleryPagedPhotos.value, photoBlobContextToken)
})

defineExpose({
  openPhotoViewer,
  openPhotoViewerForMarker
})
</script>

<style scoped>
.immich-photos-card {
  margin-bottom: var(--gp-spacing-xl);
}

.immich-photos-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: var(--gp-spacing-md);
}

.immich-photos-header .section-title {
  margin: 0;
}

.rewind-eyebrow {
  margin: 0 0 .35rem;
  color: var(--gp-secondary-dark);
  font-size: .72rem;
  font-weight: 800;
  letter-spacing: .09em;
  text-transform: uppercase;
}

.rewind-eyebrow i {
  margin-right: .3rem;
}

.rewind-description {
  margin: .3rem 0 0;
  color: var(--gp-text-secondary);
  font-size: .85rem;
}

.immich-photos-header-right {
  display: flex;
  align-items: center;
  gap: var(--gp-spacing-xs);
}

.immich-photos-count {
  background: var(--gp-surface-muted);
  color: var(--gp-text-secondary);
  border-radius: 999px;
  padding: 2px 10px;
  font-size: 0.8rem;
  font-weight: 600;
}

.immich-photos-coverage-hint {
  margin-bottom: var(--gp-spacing-sm);
  font-size: 0.82rem;
  color: var(--gp-text-secondary);
}

.immich-photos-loading,
.immich-photos-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--gp-spacing-sm);
  padding: var(--gp-spacing-lg);
  color: var(--gp-text-secondary);
}

.immich-photos-grid {
  display: grid;
  gap: var(--gp-spacing-sm);
  grid-template-columns: repeat(auto-fill, minmax(120px, 1fr));
}

.immich-photo-tile {
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-medium);
  background: var(--gp-surface-card);
  padding: var(--gp-spacing-xs);
  cursor: pointer;
  transition: all 0.2s ease;
}

.immich-photo-tile:hover {
  border-color: var(--gp-primary);
  transform: translateY(-1px);
}

.immich-photo-thumb {
  width: 100%;
  aspect-ratio: 1;
  border-radius: var(--gp-radius-small);
  overflow: hidden;
  background: var(--gp-surface-muted);
}

.immich-photo-thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.immich-photo-placeholder {
  width: 100%;
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--gp-text-secondary);
}

.immich-photo-date {
  margin-top: var(--gp-spacing-xs);
  font-size: 0.75rem;
  color: var(--gp-text-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.immich-photos-card--rewind {
  border-radius: 20px;
}

.rewind-justified-grid {
  display: flex;
  flex-direction: column;
  gap: .55rem;
}

.rewind-justified-row {
  display: flex;
  gap: .55rem;
  width: 100%;
}

.rewind-justified-tile {
  position: relative;
  flex: 0 0 auto;
  overflow: hidden;
  border: 0;
  border-radius: 12px;
  background: var(--gp-surface-muted);
  padding: 0;
}

.rewind-justified-tile img,
.rewind-justified-tile .immich-photo-placeholder {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: contain;
}

.immich-photo-date--overlay {
  position: absolute;
  right: .45rem;
  bottom: .45rem;
  margin: 0;
  border-radius: 5px;
  background: rgba(7, 20, 38, .72);
  color: #fff;
  padding: .15rem .35rem;
  font-size: .7rem;
  font-weight: 700;
}

.immich-photos-loading-inline {
  display: flex;
  align-items: center;
  gap: var(--gp-spacing-sm);
  margin-top: var(--gp-spacing-sm);
  color: var(--gp-text-secondary);
  font-size: 0.85rem;
}

.immich-photos-loading-inline :deep(.p-progress-spinner) {
  width: 20px;
  height: 20px;
}

.gallery-meta {
  display: flex;
  justify-content: flex-end;
  margin-bottom: var(--gp-spacing-sm);
  color: var(--gp-text-secondary);
  font-size: 0.85rem;
}

.gallery-grid {
  max-height: 65vh;
  overflow-y: auto;
  margin-bottom: var(--gp-spacing-md);
  padding-right: 2px;
}

.immich-photos-error {
  margin-top: var(--gp-spacing-sm);
  font-size: 0.85rem;
  color: var(--gp-danger);
}

@media (max-width: 768px) {
  .immich-photos-header {
    flex-direction: column;
    align-items: flex-start;
    gap: var(--gp-spacing-sm);
  }

  .immich-photos-header-right {
    width: 100%;
    flex-wrap: wrap;
  }

  .immich-photos-card--rewind {
    margin-bottom: var(--gp-spacing-lg);
  }

  /* Text buttons have side padding: pull the row out so its first icon lines up with the title. */
  .immich-photos-card--rewind .immich-photos-header-right {
    width: auto;
    margin-left: calc(-1 * var(--gp-spacing-sm));
  }

  .gallery-grid {
    max-height: 58vh;
  }
}
</style>
