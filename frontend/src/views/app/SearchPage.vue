<template>
  <div class="search-page">
    <header class="search-controls">
      <h1 class="sr-only">{{ t('nav.items.search') }}</h1>
      <div class="search-bar">
        <form class="search-form" role="search" @submit.prevent="applyText">
          <i class="pi pi-search" aria-hidden="true" />
          <LocationSearchBar ref="textField" v-model="text" filters-only @filter="applySuggestion" />
          <button v-if="text" type="button" class="search-form-button" :aria-label="t('search.clearText')" @click="clearText">
            <i class="pi pi-times" aria-hidden="true" />
          </button>
          <button type="submit" class="search-form-button search-submit" :class="{ 'search-submit--ready': textChanged }"
            :aria-label="t('search.submit')" :disabled="!textChanged">
            <i class="pi pi-arrow-right" aria-hidden="true" />
          </button>
        </form>
        <button v-if="!isPhone" type="button" class="search-link" @click="toggleMap">
          <i :class="mapHidden ? 'pi pi-map' : 'pi pi-eye-slash'" aria-hidden="true" />{{ mapHidden ? t('search.showMap') : t('search.hideMap') }}
        </button>
      </div>
      <div v-if="isPhone" class="search-phone-bar">
        <button ref="filtersButton" type="button" class="search-phone-filters" :class="{ 'search-phone-filters--active': hasFilters }"
          aria-haspopup="dialog" :aria-expanded="filterSheet" @click="filterSheet = true">
          <i class="pi pi-filter" aria-hidden="true" />{{ t('search.filtersButton') }}<template v-if="hasFilters"> · {{ activeKinds.length }}</template>
        </button>
        <div class="search-view" role="group" :aria-label="t('search.view.label')">
          <button v-for="view in ['list', 'map']" :key="view" type="button" :data-view="view" :aria-pressed="phoneView === view"
            @click="phoneView = view">
            <i :class="view === 'list' ? 'pi pi-list' : 'pi pi-map'" aria-hidden="true" />{{ t(`search.view.${view}`) }}
          </button>
        </div>
      </div>
      <div v-if="!isPhone || hasFilters" ref="filterBar" class="search-filters" :aria-label="t('search.filtersLabel')" role="group">
        <span v-for="kind in isPhone ? activeKinds : filterKinds" :key="kind" class="search-filter-chip" :class="{ 'search-filter-chip--active': chipByKind[kind] }">
          <button type="button" class="search-filter-button" :data-filter="kind" aria-haspopup="dialog" :aria-expanded="editing === kind"
            @click="editFilter(kind, $event.currentTarget)">
            <i :class="filterIcons[kind]" aria-hidden="true" />
            <span>{{ chipLabel(kind) }}</span>
            <i v-if="!chipByKind[kind]" class="pi pi-chevron-down search-filter-caret" aria-hidden="true" />
          </button>
          <button v-if="chipByKind[kind]" type="button" class="search-filter-remove"
            :aria-label="t('search.remove', { filter: filterName(kind) })" @click="removeFilter(kind)">
            <i class="pi pi-times" aria-hidden="true" />
          </button>
        </span>
        <button v-if="hasFilters" type="button" class="search-link" @click="clearFilters">{{ t('search.clearFilters') }}</button>
      </div>
      <p v-if="keywordSuggestions.length" class="search-filter-suggestions">
        <span>{{ t('search.textIsFilter', { text: query.text }) }}</span>
        <Button v-for="filter in keywordSuggestions" :key="filter.label" type="button" size="small" outlined rounded
          :icon="filter.icon" :label="filter.label" @click="applyKeywordFilter(filter)" />
      </p>
      <Message v-if="photoFilterProblem" severity="warn" :closable="false">{{ photoFilterProblem }}</Message>
      <Message v-if="decoded.invalid" severity="warn" :closable="false">{{ t('search.invalidLink') }}</Message>
      <Message v-if="sourceStatus?.weather === 'DISABLED' || (capabilities?.weather === false && query.weather)"
        severity="warn" :closable="false">{{ t('search.weatherDisabled') }}</Message>
      <Message v-if="capabilitiesError" severity="warn" :closable="false">{{ capabilitiesError }}</Message>
      <Message v-if="photoStatusMessage" severity="warn" :closable="false">{{ photoStatusMessage }}</Message>
      <Message v-if="approximate" severity="info" :closable="false">{{ t('search.photos.approximate') }}</Message>
      <!-- Outside the busy list so screen readers hear when results arrive. -->
      <p class="search-announcement sr-only" role="status" aria-live="polite">{{ announcement }}</p>
    </header>

    <!-- Not collapsible: phones switch between the list and the map instead of laying one over the other. -->
    <TimelineSplitLayout class="search-split" :class="{ 'search-split--list-only': !mapVisible, 'search-split--map-only': isPhone && mapVisible }"
      :collapsible="false" side-start :resizable="mapVisible" width-storage-key="gp.search.sideWidth"
      @layout-resize="mapView?.invalidateSize?.()">
      <template #side>
        <section ref="results" class="search-results timeline-content" :aria-label="resultsLabel" :aria-busy="loading">
          <div class="search-results-head">
            <h2>{{ resultsLabel }}</h2>
            <span v-if="shownLabel">{{ shownLabel }}</span>
          </div>
          <template v-for="group in months" :key="group.month">
            <h3 class="search-month">{{ formatSearchMonth(group.days[0].date) }}</h3>
            <SearchDayRow v-for="day in group.days" :key="day.date" :day="day" :selected="selectedDay === day" :map-link="!mapVisible"
              @select="selectDay(day, { remember: true })" @map="showMap" @focus="selectEvidence(day, $event)" @photo="openPhotoViewer"
              @timeline="openTimeline(day)" @hover="emphasizeDay($event ? day.date : null)" />
          </template>
          <div v-if="searchError || sourceLimitDay || retryCursor || photoRetry || loading || !days.length || nextCursor" class="search-results-foot">
            <Message v-if="searchError" severity="error" :closable="false">{{ searchError.text }}</Message>
            <Message v-if="sourceLimitDay" severity="warn" :closable="false">
              {{ t('search.photos.limitDay', { date: sourceLimitDay }) }}
            </Message>
            <Button v-if="retryCursor" type="button" outlined :disabled="loading" :label="t('search.photos.retry')"
              @click="loadPage(retryCursor)" />
            <Button v-else-if="photoRetry && !loading" type="button" outlined :label="t('search.retryPhotos')"
              @click="retryPhotos" />
            <Button v-else-if="searchError?.retry" type="button" outlined :label="t('common.tryAgain')" @click="loadPage()" />
            <p v-else-if="loading" role="status" class="search-state">{{ t('search.loadingDays') }}</p>
            <p v-else-if="!searchError && !sourceLimitDay && !days.length && !nextCursor" class="search-state">
              {{ chips.length ? t('search.noDays') : t('search.noHistory') }}
            </p>
            <Button v-if="nextCursor && !loading && !searchError" ref="moreButton" type="button" outlined
              :label="t('search.loadMore')" @click="loadPage()" />
          </div>
        </section>
      </template>

      <template #map>
        <section v-if="mapVisible" ref="mapSection" class="search-map" tabindex="-1" :aria-label="t(selectedDay ? 'search.dayMap' : 'search.matchesMap')" :aria-busy="mapLoading">
          <div v-if="selectedDay || centeredDay" class="search-map-toolbar">
            <template v-if="selectedDay">
              <strong class="search-map-day">{{ formatSearchDayWithYear(selectedDay.date) }}</strong>
              <button v-if="days.length > 1" type="button" class="search-link" @click="showAllMatches">{{ t('search.allMatches') }}</button>
              <button type="button" class="search-link" @click="openTimeline(selectedDay)">{{ t('search.openTimeline') }}</button>
              <button v-if="noteToRead && !noteVisible" type="button" class="search-link" @click="noteVisible = true">{{ t('search.readNote') }}</button>
            </template>
            <template v-else>
              <span>{{ t('search.centeredOn', { date: formatSearchDay(centeredDay.date) }) }}</span>
              <button type="button" class="search-link" @click="fitAllDays">{{ t('search.fitAll') }}</button>
            </template>
          </div>
          <div v-if="mapError || (photosOnMap && photosError)" class="search-map-messages">
            <Message v-if="mapError" severity="error" :closable="false">
              {{ mapError }}
              <Button type="button" text size="small" :label="t('common.tryAgain')" @click="loadDay(selectedDay)" />
            </Message>
            <Message v-if="photosOnMap && photosError" severity="warn" :closable="false">{{ photosError }}</Message>
          </div>
          <p v-if="mapLoading" role="status" class="search-state">{{ t('search.loadingMap') }}</p>
          <TimelineMap v-if="shownMap" ref="mapView" :key="selectedDay?.date || 'matches'" class="search-day-map"
            day-preview read-only show-notes-by-default :show-heatmap-control="false"
            :camera-items="selectedDay ? null : cameraItems" :emphasized-day="selectedDay ? null : emphasizedDay"
            :path-data="shownMap.path" :timeline-data="shownMap.timeline" :notes="shownMap.notes"
            :day-range="shownMap.dayRange" :map-render-mode="auth.mapRenderMode"
            :custom-tile-url="auth.customMapTileUrl" :custom-style-url="auth.customMapStyleUrl"
            :show-photos="Boolean(capabilities?.photos)" :show-immich-by-default="photosOnMap"
            :photos="photos" :photos-loading="photosLoading"
            @immich-visibility-change="photosOnMap = $event" @timeline-marker-click="openMatch" />
          <p v-else-if="!selectedDay && !loading" class="search-state">{{ t('search.selectDay') }}</p>
        </section>
      </template>
    </TimelineSplitLayout>

    <SearchFilterSheet v-if="isPhone" v-model:visible="filterSheet" :filters="sheetFilters"
      @edit="editFilter($event, null)" @clear="clearFilters" />
    <SearchFilterDialog v-if="editing" :key="editing" :kind="editing" :fields="chipByKind[editing]?.fields || {}"
      :title="filterName(editing)" :anchor="isPhone ? null : filterAnchor"
      :label-options="labelOptions" :label-error="labelError" :place-label="placeLabel"
      :photos-available="capabilities?.photos !== false" :photo-text-available="capabilities?.photoTextSearch !== false"
      :photo-problem="photoProblem"
      @close="editing = null" @apply="applyFilter(editing, $event)" />
    <NotesViewerDialog v-if="noteToRead" v-model:visible="noteVisible" :notes="[noteToRead]" :can-manage="false" />
    <!-- Keep the viewer mounted: it loads the photo when visible turns true, not when it mounts visible. -->
    <PhotoViewerDialog v-model:visible="photoViewerVisible" :photos="photoViewer.photos"
      :initial-photo-index="photoViewer.index" :allow-show-on-map="false" />
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import Button from 'primevue/button'
import Message from 'primevue/message'
import LocationSearchBar from '@/components/search/LocationSearchBar.vue'
import PhotoViewerDialog from '@/components/dialogs/PhotoViewerDialog.vue'
import SearchDayRow from '@/components/search/SearchDayRow.vue'
import SearchFilterDialog from '@/components/search/SearchFilterDialog.vue'
import SearchFilterSheet from '@/components/search/SearchFilterSheet.vue'
import TimelineMap from '@/components/maps/TimelineMap.vue'
import NotesViewerDialog from '@/components/timeline/NotesViewerDialog.vue'
import TimelineSplitLayout from '@/components/timeline/TimelineSplitLayout.vue'
import { useSearchMapPhotos } from '@/composables/useSearchMapPhotos'
import { MOBILE_MAP_MEDIA } from '@/maps/shared/mapCameraPadding'
import { useAuthStore } from '@/stores/auth'
import { useHighlightStore } from '@/stores/highlight'
import { useTimelineLabelsStore } from '@/stores/timelineLabels'
import apiService from '@/utils/apiService'
import { formatApiErrorDetail, normalizeApiError } from '@/utils/apiErrorDetail'
import { chipsToQuery, decodeSearchQuery, queryToChips, searchFilters, timelineSearchLocation, widenFilter } from '@/utils/timelineSearchQuery'
import { keywordFilters } from '@/utils/searchKeywordFilters'
import { filterLabel, filterParts, placeLabel } from '@/utils/searchFilterLabels'
import { buildSearchMatchesMap, locatedEvidence, matchKey } from '@/utils/searchMatchesMap'
import { formatSearchDay, formatSearchDayWithYear, formatSearchMonth, groupDaysByMonth } from '@/utils/searchDates'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const highlight = useHighlightStore()
const labels = useTimelineLabelsStore()
const decoded = computed(() => decodeSearchQuery(route.query.q))
const query = computed(() => decoded.value.query)
const chips = computed(() => queryToChips(query.value))
const chipByKind = computed(() => Object.fromEntries(chips.value.map(chip => [chip.kind, chip])))
const text = ref('')
const textField = ref(null)
const editing = ref(null)
const capabilities = ref(null)
const capabilitiesError = ref('')
const labelError = ref('')
const filterAnchor = shallowRef(null)
const filterBar = ref(null)
const filterIcons = {
  dates: 'pi pi-calendar', place: 'pi pi-map-marker', trip: 'pi pi-car', weather: 'pi pi-cloud',
  photos: 'pi pi-images', label: 'pi pi-tag', note: 'pi pi-file-edit'
}
// The text has its own field, which shows and clears it.
const filterKinds = computed(() => Object.keys(filterIcons)
  .filter(kind => kind !== 'weather' || capabilities.value?.weather !== false || chipByKind.value.weather))
const activeKinds = computed(() => filterKinds.value.filter(kind => chipByKind.value[kind]))
const hasFilters = computed(() => activeKinds.value.length > 0)
const filterSheet = ref(false)
const filtersButton = ref(null)
// The sheet has the filter's name on its own line, so an active one adds only what it is set to.
const sheetFilters = computed(() => filterKinds.value.map(kind => ({
  kind, icon: filterIcons[kind], name: filterName(kind),
  value: chipByKind.value[kind] && (filterParts(kind, chipByKind.value[kind].fields, labelNames.value)?.value || chipLabel(kind))
})))
const textChanged = computed(() => text.value.trim() !== (query.value.text || ''))
const photoProblem = computed(() => {
  if (capabilities.value?.photos === false) return t('search.photos.NOT_CONFIGURED')
  if (capabilities.value?.photoTextSearch === false) return t('search.photos.SMART_SEARCH_UNAVAILABLE')
  return ''
})
// With or without photos works without smart search, so that only matters to a search for what is in them.
const photoFilterProblem = computed(() =>
  (query.value.photos && (capabilities.value?.photos === false || query.value.photos.text) ? photoProblem.value : ''))
const labelOptions = computed(() => {
  const known = labels.timelineLabels || []
  const unknown = (query.value.labelIds || []).filter(id => !known.some(label => label.id === id))
  return [...known, ...unknown.map(id => ({ id, name: t('search.reference', { kind: t('search.filters.label'), id }) }))]
})

const days = shallowRef([])
const nextCursor = ref(null)
const retryCursor = ref(null)
const sourceLimitDay = ref(null)
const sourceStatus = ref(null)
const approximate = ref(false)
const photoStatusMessage = computed(() => {
  const status = sourceStatus.value?.photos
  if (status === 'NOT_CONFIGURED' && (!query.value.photos || capabilities.value?.photos === false)) return ''
  if (status === 'SMART_SEARCH_UNAVAILABLE' && capabilities.value?.photoTextSearch === false) return ''
  if (status === 'SOURCE_LIMIT' && sourceLimitDay.value) return ''
  return status && status !== 'OK' ? t(`search.photos.${status}`) : ''
})
const loading = ref(false)
const searchError = ref(null)
// The page boundary of a photo-filtered page Immich could not answer; Retry repeats exactly that request.
const photoRetry = ref(null)
const months = computed(() => groupDaysByMonth(days.value))
const resultsLabel = computed(() => {
  if (loading.value && !days.value.length) return t('search.loadingDays')
  if (!days.value.length) return t('search.noResults')
  if (!chips.value.length) return t('search.recentDays')
  // More pages may follow, so the number so far is not the number found.
  return nextCursor.value || loading.value ? t('search.foundMore') : t('search.found', { count: days.value.length }, days.value.length)
})
const shownLabel = computed(() => (days.value.length && (!chips.value.length || nextCursor.value || loading.value)
  ? t('search.shown', { count: days.value.length }, days.value.length) : ''))
const announcement = computed(() => (loading.value ? t('search.loadingDays')
  : [resultsLabel.value, shownLabel.value].filter(Boolean).join(', ')))
const results = ref(null)
const moreButton = ref(null)
let searchGeneration = 0

const mapSection = ref(null)
const mapView = ref(null)
const mapData = shallowRef(null)
const selectedDay = shallowRef(null)
const selectedEvidence = shallowRef(null)
const mapLoading = ref(false)
const mapError = ref('')
const noteVisible = ref(false)
const photoViewer = shallowRef({ photos: [], index: 0 })
const photoViewerVisible = ref(false)
let dayGeneration = 0
// Without a selected day the map shows the matches of every listed day.
const matches = computed(() => buildSearchMatchesMap(days.value))
const shownMap = computed(() => {
  if (selectedDay.value) return mapData.value
  return matches.value.timeline.length || matches.value.notes.length ? matches.value : null
})

// The map can be put away on wide screens; phones show either the list or the map.
const MAP_HIDDEN_KEY = 'gp.search.mapHidden'
const phoneMedia = window.matchMedia?.(MOBILE_MAP_MEDIA)
const isPhone = ref(Boolean(phoneMedia?.matches))
const updateIsPhone = event => { isPhone.value = event.matches }
const readMapHidden = () => {
  try {
    return window.localStorage?.getItem(MAP_HIDDEN_KEY) === 'true'
  } catch {
    return false
  }
}
const mapHidden = ref(readMapHidden())
const phoneView = ref('list')
const mapVisible = computed(() => (isPhone.value ? phoneView.value === 'map' : !mapHidden.value))

function toggleMap() {
  mapHidden.value = !mapHidden.value
  try {
    window.localStorage?.setItem(MAP_HIDDEN_KEY, String(mapHidden.value))
  } catch {
    // Remembering the choice is a convenience; private windows may refuse storage.
  }
}

function showMap() {
  if (!isPhone.value) {
    if (mapHidden.value) toggleMap()
    return
  }
  phoneView.value = 'map'
  // What was tapped is out of sight now; keyboard and screen-reader users follow to the map.
  nextTick(() => mapSection.value?.focus())
}

// Without a search the map opens on the newest day with a place, not on everywhere the user has been lately.
// A search shows all it found. Either way the camera then stays put while more days load.
const newestLocatedDay = computed(() => days.value.find(day => locatedEvidence(day).length))
const foundItems = shallowRef(null)
const allDaysFitted = ref(false)
const cameraItems = computed(() => (chips.value.length ? foundItems.value
  : newestLocatedDay.value ? locatedEvidence(newestLocatedDay.value) : null))
const centeredDay = computed(() => (!chips.value.length && !allDaysFitted.value && shownMap.value &&
  matches.value.byKey.size > cameraItems.value?.length ? newestLocatedDay.value : null))

function fitAllDays() {
  mapView.value?.zoomToData?.()
  allDaysFitted.value = true
}

// Pointing at a day marks its places on the map. The short wait skips days the pointer only passes over.
const emphasizedDay = ref(null)
let emphasisTimer = null
function emphasizeDay(date) {
  clearTimeout(emphasisTimer)
  emphasisTimer = setTimeout(() => { emphasizedDay.value = date }, 120)
}

// On until switched off with the map's own control.
const photosOnMap = ref(true)
const { photos, photosLoading, photosError } = useSearchMapPhotos({
  days: computed(() => (selectedDay.value ? [selectedDay.value] : days.value)),
  enabled: computed(() => photosOnMap.value && mapVisible.value && Boolean(capabilities.value?.photos))
})
const noteToRead = computed(() => {
  const item = selectedEvidence.value
  if (item?.kind !== 'NOTE') return null
  return mapData.value?.notes.find(note => String(note.id) === String(item.id)) || {
    id: item.id,
    title: item.title,
    eventTime: item.startUtc,
    contentMarkdown: item.snippet
  }
})

const labelNames = computed(() => ({ labelName: id => labelOptions.value.find(label => label.id === id)?.name }))
const filterName = kind => t(['place', 'note'].includes(kind) ? `search.buttons.${kind}` : `search.filters.${kind}`)

function chipLabel(kind) {
  if (!chipByKind.value[kind]) return filterName(kind)
  return filterLabel(kind, chipByKind.value[kind].fields, labelNames.value)
}

function editFilter(kind, button) {
  filterAnchor.value = button
  editing.value = editing.value === kind ? null : kind
  if (editing.value === 'label') loadLabels()
}

// The editor or the remove button is gone afterwards, so focus returns to the filter itself.
function applyFilter(kind, fields) {
  setFilter(kind, fields)
  // On phones that may be in the open sheet, which keeps its own focus, or gone with the last filter.
  if (filterSheet.value) return
  nextTick(() => (filterBar.value?.querySelector(`[data-filter="${kind}"]`) || filtersButton.value)?.focus())
}

const removeFilter = kind => applyFilter(kind, {})

function clearFilters() {
  const draft = text.value.trim()
  pushChips(draft ? [{ kind: 'text', fields: { text: draft } }] : [])
  if (filterSheet.value) return
  nextTick(() => (filterBar.value?.querySelector('button') || filtersButton.value)?.focus())
}

function clearText() {
  text.value = ''
  if (textChanged.value) applyText()
  textField.value?.focus()
}

function setFilter(kind, fields) {
  let updated = chips.value.filter(chip => chip.kind !== kind)
  if (Object.keys(fields).length) updated.push({ kind, fields })
  if (kind !== 'text') {
    // Text typed but not yet submitted goes along with the filter instead of being overwritten by the old query.
    const draft = text.value.trim()
    updated = updated.filter(chip => chip.kind !== 'text')
    if (draft) updated.push({ kind: 'text', fields: { text: draft } })
  }
  pushChips(updated)
}

function pushChips(updated) {
  // Suggestions still on their way must not open over the results.
  textField.value?.close()
  editing.value = null
  const ordered = Object.keys(searchFilters).flatMap(key => updated.filter(chip => chip.kind === key))
  router.push(timelineSearchLocation(chipsToQuery(ordered)))
}

// Typed words like "rain" or "walk" rarely appear in names or notes, but they are filters.
const keywordSuggestions = computed(() => query.value.text
  ? keywordFilters(query.value.text).filter(filter => !['weather', 'photos'].includes(filter.kind) || capabilities.value?.[filter.kind])
  : [])

// Replace the text with the filter it stands for, widening an existing filter of the same kind.
function applyKeywordFilter({ kind, fields }) {
  text.value = ''
  pushChips([...chips.value.filter(chip => chip.kind !== 'text' && chip.kind !== kind),
    { kind, fields: widenFilter(chipByKind.value[kind]?.fields || {}, fields) }])
}

function applySuggestion({ kind, fields }) {
  if (kind !== 'text') {
    applyKeywordFilter({ kind, fields })
    return
  }
  text.value = fields.text
  applyText()
}

function applyText() {
  const trimmed = text.value.trim()
  setFilter('text', trimmed ? { text: trimmed } : {})
}

async function loadLabels() {
  labelError.value = ''
  try {
    await labels.fetchTimelineLabels()
  } catch (error) {
    labelError.value = formatApiErrorDetail(error, t('search.loadLabelsFailed'))
  }
}

async function loadCapabilities() {
  try {
    capabilities.value = await apiService.get('/timeline/search/capabilities', {}, { redirectOnServerError: false })
  } catch (error) {
    capabilitiesError.value = formatApiErrorDetail(error, t('search.capabilitiesFailed'))
  }
}

async function loadPage(manualCursor) {
  if (loading.value || (sourceLimitDay.value && !manualCursor)) return
  const generation = searchGeneration
  const fields = query.value
  const seen = new Set()
  loading.value = true
  searchError.value = null
  try {
    let page
    let cursor = manualCursor || nextCursor.value
    do {
      seen.add(cursor)
      const requested = cursor
      page = await apiService.post('/timeline/search', { query: fields, ...(cursor ? { cursor } : {}) }, { redirectOnServerError: false })
      if (generation !== searchGeneration) return
      sourceStatus.value = page.sourceStatus
      approximate.value = page.approximate
      days.value = [...days.value, ...page.days]
      if (!selectedDay.value) selectRememberedDay()
      retryCursor.value = page.retryCursor || null
      sourceLimitDay.value = page.sourceLimitDay || null
      if (page.sourceStatus?.photos === 'SOURCE_LIMIT' && (sourceLimitDay.value || retryCursor.value)) {
        nextCursor.value = null
        break
      }
      if (fields.photos && page.sourceStatus?.photos === 'UNAVAILABLE') {
        // Not "no matches": Immich did not answer. Keep the days so far and offer the same request again.
        photoRetry.value = { cursor: requested }
        nextCursor.value = null
        break
      }
      nextCursor.value = page.nextCursor || null
      if (nextCursor.value && seen.has(nextCursor.value)) {
        nextCursor.value = null
        searchError.value = { text: t('search.loadFailed'), retry: false }
      }
      cursor = nextCursor.value
    } while (page.complete === false && nextCursor.value)
    // One result has nothing to compare, so show that day in full.
    if (!selectedDay.value && days.value.length === 1 && !nextCursor.value) selectDay(days.value[0])
  } catch (error) {
    if (generation !== searchGeneration) return
    const problem = normalizeApiError(error, t('search.loadFailed'))
    searchError.value = { text: formatApiErrorDetail(problem), retry: problem.status !== 400 }
  } finally {
    if (generation === searchGeneration) {
      loading.value = false
      if (!foundItems.value && days.value.length) foundItems.value = [...matches.value.byKey.values()].map(match => match.item)
    }
  }
}

function retryPhotos() {
  const { cursor } = photoRetry.value
  photoRetry.value = null
  loadPage(cursor || undefined)
}

// The day kept in the link (day=YYYY-MM-DD) survives Open in Timeline and Back.
function selectRememberedDay() {
  const remembered = days.value.find(day => day.date === route.query.day)
  if (!remembered) return
  selectDay(remembered)
  nextTick(() => results.value?.querySelector(`[data-day="${remembered.date}"]`)?.scrollIntoView?.({ block: 'nearest' }))
}

function openPhotoViewer(photos, index) {
  photoViewer.value = { photos, index }
  photoViewerVisible.value = true
}

function selectDay(day, { remember = false } = {}) {
  selectedEvidence.value = null
  noteVisible.value = false
  highlight.clearAllHighlights()
  clearTimeout(emphasisTimer)
  emphasizedDay.value = null
  if (day !== selectedDay.value) {
    allDaysFitted.value = false
    selectedDay.value = day
    dayGeneration++
    mapData.value = null
    mapError.value = ''
    mapLoading.value = false
    if (day && mapVisible.value) loadDay(day)
  }
  if (remember && day && route.query.day !== day.date) router.replace({ query: { ...route.query, day: day.date } })
}

// A day picked while the map was away is loaded once there is a map to show it on, or a note of it to read.
function ensureDayLoaded() {
  if (selectedDay.value && !mapData.value && !mapLoading.value) loadDay(selectedDay.value)
}
watch(mapVisible, visible => { if (visible) ensureDayLoaded() })

function showAllMatches() {
  selectDay(null)
  const { day, ...rest } = route.query
  if (day) router.replace({ query: rest })
}

// A marker among all matches opens its day; on a day's own map the marker only shows its popup.
function openMatch(event) {
  const match = selectedDay.value ? null : matches.value.byKey.get(matchKey(event))
  if (match) selectEvidence(match.day, match.item)
}

async function loadDay(day) {
  const generation = ++dayGeneration
  mapData.value = null
  mapError.value = ''
  mapLoading.value = true

  const range = { from: day.startUtc, to: day.endUtc }
  const options = { redirectOnServerError: false }
  try {
    const [movement, path, localNotes] = await Promise.all([
      apiService.get('/timeline', range, options),
      apiService.get('/gps/points/path', range, options),
      day.counts.notes ? apiService.get('/notes/search', { ...range, includeExternal: false }, options) : null
    ])
    if (generation !== dayGeneration) return
    // These endpoints include the upper bound. Search days end just before that midnight.
    const end = Date.parse(day.endUtc)
    const beforeMidnight = item => Date.parse(item.timestamp) < end
    const timeline = [
      ...movement.stays.map(stay => ({ ...stay, type: 'stay' })),
      ...movement.trips.map(trip => ({ ...trip, type: 'trip' })),
      ...(movement.dataGaps || []).map(gap => ({ ...gap, type: 'dataGap', timestamp: gap.startTime }))
    ].filter(beforeMidnight).sort((a, b) => Date.parse(a.timestamp) - Date.parse(b.timestamp))
    const notes = (localNotes?.notes || []).filter(note => Date.parse(note.eventTime) < end)
    mapData.value = {
      timeline,
      path: path && {
        ...path,
        points: path.points?.filter(beforeMidnight),
        segments: path.segments?.map(segment => segment.filter(beforeMidnight))
      },
      notes,
      // The search day ends at the next midnight; the map's range includes its end, which would add that next day.
      dayRange: [day.startUtc, new Date(end - 1).toISOString()]
    }
  } catch (error) {
    if (generation === dayGeneration) mapError.value = formatApiErrorDetail(error, t('search.mapFailed'))
  } finally {
    if (generation === dayGeneration) mapLoading.value = false
  }
}

function selectEvidence(day, item) {
  const onlyText = item.kind === 'NOTE' && (item.latitude == null || item.longitude == null)
  if (isPhone.value && !onlyText) showMap()
  selectDay(day, { remember: true })
  selectedEvidence.value = item
  // Nothing to look at on the map: read the note instead, in full rather than as the result's snippet.
  if (item.kind === 'NOTE' && (onlyText || !mapVisible.value)) {
    noteVisible.value = true
    ensureDayLoaded()
  }
}

watch([selectedEvidence, mapData, () => mapView.value?.map], async ([item, data, ready], _, onCleanup) => {
  if (!item || !data) return
  const target = data.timeline.find(event => event.type === item.kind.toLowerCase() && String(event.id) === String(item.id))
  if (target) highlight.setHighlightedItem(target)
  else if (ready && item.latitude != null && item.longitude != null) {
    let cancelled = false
    onCleanup(() => { cancelled = true })
    await nextTick()
    if (!cancelled) mapView.value?.setView([item.latitude, item.longitude], 16, { animate: true })
  }
}, { flush: 'post' })

function openTimeline({ date }) {
  router.push({ path: '/app/timeline', query: { start: date, end: date } })
}

watch(() => route.query.q, () => {
  if (route.path !== '/app/search') return
  searchGeneration++
  text.value = query.value.text || ''
  editing.value = null
  days.value = []
  nextCursor.value = null
  retryCursor.value = null
  photoRetry.value = null
  sourceLimitDay.value = null
  sourceStatus.value = null
  approximate.value = false
  foundItems.value = null
  allDaysFitted.value = false
  photoViewerVisible.value = false
  loading.value = false
  selectDay(null)
  phoneView.value = 'list'
  if (results.value) results.value.scrollTop = 0
  if (query.value.labelIds?.length) loadLabels()
  loadPage()
}, { immediate: true })

watch(moreButton, (button, _, onCleanup) => {
  if (!button?.$el || !results.value || typeof IntersectionObserver === 'undefined') return
  const observer = new IntersectionObserver(entries => {
    if (entries.some(entry => entry.isIntersecting)) loadPage()
  }, { root: results.value, rootMargin: '0px 0px 180px 0px' })
  observer.observe(button.$el)
  onCleanup(() => observer.disconnect())
}, { flush: 'post' })

onMounted(() => {
  loadCapabilities()
  phoneMedia?.addEventListener?.('change', updateIsPhone)
})
onBeforeUnmount(() => {
  phoneMedia?.removeEventListener?.('change', updateIsPhone)
  clearTimeout(emphasisTimer)
  searchGeneration++
  dayGeneration++
  highlight.clearAllHighlights()
})
</script>

<style scoped>
.search-page, .search-map {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-height: 0;
  overflow: hidden;
}

.search-page { background: var(--gp-surface-ground); }
.search-map { position: relative; }
.search-map:focus { outline: none; }

.search-controls {
  display: grid;
  gap: 0.65rem;
  padding: 0.85rem 1rem 0.8rem;
  z-index: 1;
  border-bottom: 1px solid var(--gp-border);
}

.search-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
}

.search-form {
  flex: 1;
  position: relative;
  display: flex;
  align-items: center;
  gap: 0.35rem;
  min-width: 0;
  max-width: 40rem;
  height: 2.875rem;
  padding: 0 0.35rem 0 0.9rem;
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-large);
  background: var(--gp-surface-card);
  color: var(--gp-text-secondary);
}

.search-form:focus-within { border-color: var(--gp-primary); }

.search-form-button {
  flex: none;
  display: grid;
  place-items: center;
  width: 2.25rem;
  height: 2.25rem;
  padding: 0;
  border: 0;
  border-radius: var(--gp-radius-medium);
  background: transparent;
  color: var(--gp-text-secondary);
  cursor: pointer;
}

.search-form-button:hover { background: var(--gp-surface-hover); }
.search-submit:disabled { background: var(--gp-surface-hover); cursor: default; }
.search-submit--ready { background: var(--gp-primary); color: var(--gp-primary-contrast); }
.search-submit--ready:hover { background: var(--gp-primary-hover); }

.search-filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.4rem;
}

.search-filter-chip {
  display: inline-flex;
  min-width: 0;
  max-width: 100%;
  height: 2.125rem;
  border: 1px solid transparent;
  border-radius: 10px;
  background: var(--gp-surface-hover);
  color: var(--gp-text-primary);
}

.search-filter-button, .search-filter-remove, .search-link {
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  font-size: 0.875rem;
  font-weight: 500;
  cursor: pointer;
}

.search-filter-button {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  min-width: 0;
  padding: 0 0.65rem;
  border-radius: inherit;
}

.search-filter-button span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.search-filter-button i { font-size: 0.9rem; color: var(--gp-text-secondary); }
.search-filter-button .search-filter-caret { font-size: 0.65rem; }
.search-filter-chip:hover, .search-filter-chip:has([aria-expanded="true"]) { border-color: var(--gp-border-medium); }

.search-filter-chip--active, .search-filter-chip--active:hover {
  border-color: var(--gp-primary-soft-border);
  background: var(--gp-primary-soft);
  color: var(--gp-primary-text);
}

.search-filter-chip--active i { color: inherit; }

.search-filter-remove {
  display: grid;
  place-items: center;
  width: 2rem;
  padding: 0;
  border-inline-start: 1px solid var(--gp-primary-soft-border);
}

.search-filter-remove i { font-size: 0.75rem; }

.search-link {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.25rem 0.5rem;
  color: var(--gp-primary-text);
  white-space: nowrap;
}

.search-link:hover { text-decoration: underline; text-underline-offset: 0.2em; }

.search-form-button:focus-visible, .search-filter-button:focus-visible, .search-filter-remove:focus-visible, .search-link:focus-visible {
  outline: 2px solid var(--gp-primary);
  outline-offset: 1px;
  border-radius: var(--gp-radius-medium);
}

.search-filter-suggestions { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin: 0; color: var(--gp-text-secondary); font-size: 0.875rem; }

/* Its own stacking context, so that the suggestions of the header open above the map's controls. */
.search-split { flex: 1; min-height: 0; isolation: isolate; }

.search-results {
  flex: 1;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
  overscroll-behavior: contain;
  /* A slim bar in the theme's colours; the browser's own is a thick light one, also on dark. */
  scrollbar-width: thin;
  scrollbar-color: var(--gp-border-medium) transparent;
}

/* Rows keep their height; the list scrolls instead. */
.search-results > * { flex: none; }

.search-results-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 1rem;
  padding: 0.85rem 1rem 0.35rem;
}

.search-results-head h2 { margin: 0; font-size: 1.05rem; font-weight: 700; color: var(--gp-text-primary); }
.search-results-head span { font-size: 0.875rem; color: var(--gp-text-secondary); }

.search-month {
  position: sticky;
  top: 0;
  z-index: 2;
  margin: 0;
  padding: 0.45rem 1rem;
  border-bottom: 1px solid var(--gp-border);
  background: var(--gp-surface-ground);
  font-size: 0.8rem;
  font-weight: 600;
  color: var(--gp-text-secondary);
}

.search-results-foot { display: grid; gap: 0.6rem; padding: 0.75rem 1rem; }
.search-state { margin: 0; padding: 1rem; text-align: center; color: var(--gp-text-secondary); }
.search-day-map { flex: 1; min-height: 0; }

.search-map-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 0.25rem 0.5rem;
  padding: 0.4rem 0.75rem;
  font-size: 0.875rem;
  color: var(--gp-text-primary);
}

@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .search-controls { gap: 0.6rem; padding: 0.7rem 1rem; }
  .search-form { height: 3.25rem; }
  .search-form-button { width: 2.75rem; height: 2.75rem; }
  .search-link { min-height: 2.75rem; }

  /* Only the active filters, in one row that scrolls when they do not fit. */
  .search-filters { flex-wrap: nowrap; overflow-x: auto; scrollbar-width: none; }
  .search-filter-chip { flex: 0 0 auto; max-width: 80vw; height: 2.5rem; }
  .search-filter-remove { width: 2.75rem; }

  /* The list and the map each take the whole pane. The hidden one keeps its place, so the list stays where it was. */
  .search-split :deep(.timeline-split-side-pane) {
    position: absolute;
    inset: 0;
    height: 100%;
    max-height: none;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: var(--gp-surface-ground);
    box-shadow: none;
  }
  .search-split--map-only :deep(.timeline-split-side-pane) { visibility: hidden; }
  .search-split :deep(.timeline-split-side-pane .timeline-content) { padding: 0 0 calc(1rem + env(safe-area-inset-bottom)); }

  .search-map-toolbar {
    flex-wrap: nowrap;
    overflow-x: auto;
    white-space: nowrap;
    scrollbar-width: none;
    border-bottom: 1px solid var(--gp-border);
  }
}

.search-phone-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
}

.search-phone-filters, .search-view button {
  display: inline-flex;
  align-items: center;
  gap: 0.45rem;
  min-height: 2.75rem;
  padding: 0 0.9rem;
  border: 1px solid transparent;
  border-radius: 10px;
  background: var(--gp-surface-hover);
  color: var(--gp-text-primary);
  font: inherit;
  font-size: 1rem;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
}

.search-phone-filters--active, .search-view button[aria-pressed="true"] {
  border-color: var(--gp-primary-soft-border);
  background: var(--gp-primary-soft);
  color: var(--gp-primary-text);
}

.search-view {
  display: flex;
  border-radius: 10px;
  background: var(--gp-surface-hover);
}

.search-phone-filters:focus-visible, .search-view button:focus-visible { outline: 2px solid var(--gp-primary); outline-offset: 1px; }

@media (min-width: 769px) and (min-height: 521px), (min-width: 769px) and (pointer: fine) {
  .search-split { --timeline-split-side-width: clamp(27.5rem, 44vw, 40rem); }
  /* Leaves the pane's edge to its resize handle, clear of the scrollbar. */
  .search-results { margin-inline-end: 6px; }
  .search-split :deep(.timeline-split-map-pane) { margin: 0; border-inline-start: 1px solid var(--gp-border); }
  .search-split :deep(.timeline-split-side-pane) { border-radius: 0; }

  .search-split--list-only :deep(.timeline-split-main) { grid-template-columns: minmax(0, 1fr); }
  .search-split--list-only :deep(.timeline-split-map-pane) { display: none; }
  .search-split--list-only :deep(.timeline-split-side-pane) { width: 100%; max-width: 56rem; margin: 0 auto; }

  /* Over the map, beside its zoom buttons, so choosing a day does not move the map. */
  .search-map-toolbar, .search-map-messages {
    position: absolute;
    left: 3.75rem;
    z-index: 900;
    max-width: calc(100% - 9rem);
  }

  .search-map-toolbar {
    top: 0.75rem;
    border: 1px solid var(--gp-border);
    border-radius: var(--gp-radius-large);
    background: var(--gp-surface-card);
    box-shadow: 0 4px 12px rgba(15, 23, 42, 0.18);
  }

  .search-map-messages { top: 4.25rem; }
}
</style>
