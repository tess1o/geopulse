<template>
  <div ref="root" class="location-search" :class="{ 'location-search--inline': inline, 'location-search--field': filtersOnly }"
    :style="heldHeight ? { minHeight: `${heldHeight}px` } : undefined" @keydown.capture="handleKeydown">
    <i v-if="inline" class="pi pi-search location-search-icon" aria-hidden="true" />
    <AutoComplete
      ref="autocomplete"
      v-model="searchQuery"
      :suggestions="sections"
      option-group-label="label"
      option-group-children="items"
      :placeholder="filtersOnly ? t('search.textPlaceholder') : t('ui.globalSearch.bar.placeholder')"
      :aria-label="filtersOnly ? t('search.textPlaceholder') : t('ui.globalSearch.bar.placeholder')"
      :loading="isSearching"
      :min-length="1"
      :delay="250"
      :scroll-height="inline ? inlineListHeight : 'min(60dvh, 24rem)'"
      auto-option-focus
      :complete-on-focus="!filtersOnly || Boolean(searchQuery)"
      append-to="self"
      option-label="displayName"
      @complete="handleSearch"
      @blur="dismissedQuery = null"
      @item-select="handleSelect"
    >
      <template #empty>{{ t(filtersOnly ? 'search.launcher.noMention' : 'search.launcher.nothing', { text: searchQuery?.trim?.() }) }}</template>
      <template #optiongroup="{ option }">
        <div class="search-section-label">{{ option.label }}</div>
      </template>
      <template #option="{ option }">
        <div class="search-result-item" :data-result-type="option.resultType">
          <i :class="getIconClass(option)" class="result-icon" aria-hidden="true"></i>
          <div class="result-content">
            <div class="result-name">
              <!-- The same words as the filter on the search page, with the part that differs standing out. -->
              <I18nT v-if="option.parts" keypath="search.chip" scope="global" tag="span" class="result-filter">
                <template #filter>{{ option.parts.filter }}</template>
                <template #value><strong>{{ option.parts.value }}</strong></template>
              </I18nT>
              <template v-else>{{ option.displayName }}</template>
            </div>
            <div v-if="option.metaLine" class="result-meta">{{ option.metaLine }}</div>
          </div>
          <span v-if="option.typeLabel" class="result-type">{{ option.typeLabel }}</span>
          <span class="result-enter" aria-hidden="true" />
        </div>
      </template>
    </AutoComplete>
    <p v-if="!filtersOnly && isSearching && !sections.length" class="location-search-status" role="status">{{ t('search.launcher.searching') }}</p>
    <slot name="end" />
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { I18nT, useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AutoComplete from 'primevue/autocomplete'
import { useLocationAnalyticsStore } from '@/stores/locationAnalytics'
import { useTimelineLabelsStore } from '@/stores/timelineLabels'
import { useImmichStore } from '@/stores/immich'
import { useAuthStore } from '@/stores/auth'
import { useTimezone } from '@/composables/useTimezone'
import { buildPageIndex, buildSettingsIndex } from '@/constants/globalSearchRegistry'
import { searchAndRankItems } from '@/utils/globalSearchScoring'
import apiService from '@/utils/apiService'
import { searchPlaceFromLocation, timelineSearchLocation } from '@/utils/timelineSearchQuery'
import { keywordFilters } from '@/utils/searchKeywordFilters'
import { filterLabel, filterParts } from '@/utils/searchFilterLabels'

const { t } = useI18n()
const router = useRouter()
const store = useLocationAnalyticsStore()
const tagsStore = useTimelineLabelsStore()
const authStore = useAuthStore()
const immichStore = useImmichStore()
const timezone = useTimezone()

const autocomplete = ref(null)
const searchQuery = ref('')
const sections = ref([])
const requestToken = ref(0)
const tagsLoaded = ref(false)
// The text whose list was closed on purpose; a lookup still waiting to start must not open it again.
const dismissedQuery = ref(null)

const isSearching = ref(false)
// Answer of the last text check, so Enter does not open a search that is known to find nothing.
const lastTextMatch = ref({ text: null, matches: null })

const pageItems = computed(() => {
  return buildPageIndex(router.getRoutes(), authStore.canViewAdmin).map((item) => ({
    id: `page:${item.id}`,
    resultType: 'page',
    displayName: item.title,
    metaLine: item.subtitle,
    typeLabel: t('ui.globalSearch.bar.groupPages'),
    icon: item.icon || 'pi pi-compass',
    to: item.to,
    tab: item.tab,
    setting: item.setting,
    keywords: item.keywords || []
  }))
})

const settingItems = computed(() => {
  return buildSettingsIndex(authStore.canViewAdmin).map((item) => ({
    id: `setting:${item.id}`,
    resultType: 'setting',
    displayName: item.title,
    metaLine: item.subtitle,
    typeLabel: t('ui.globalSearch.bar.groupSettings'),
    icon: item.icon || 'pi pi-sliders-h',
    to: item.to,
    tab: item.tab,
    setting: item.setting,
    keywords: item.keywords || []
  }))
})

const ensureTagsLoaded = async () => {
  if (tagsLoaded.value) return
  await tagsStore.fetchTimelineLabels()
  tagsLoaded.value = true
}

const formatDateForUrl = (dateString) => timezone.formatUrlDate(dateString)

const formatTagDate = (tag) => {
  const formatDate = (dateString) => timezone.formatDateDisplay(dateString)

  if (tag.endTime) {
    return `${formatDate(tag.startTime)} - ${formatDate(tag.endTime)}`
  }

  return t('ui.globalSearch.bar.sinceDate', { date: formatDate(tag.startTime) })
}

const toLocationSuggestion = (result) => {
  const displayName = result.displayName || result.name || ''
  const typeLabel = t(`search.types.${result.type}`)
  let metaLine = ''

  switch (result.type) {
    case 'tag':
      metaLine = formatTagDate(result)
      break
    case 'place':
    case 'city':
    case 'country':
      metaLine = t('ui.globalSearch.bar.visitsCount', { count: result.visitCount || 0 }, result.visitCount || 0)
      // "Paris, France" already says the country.
      if (result.country && !displayName.includes(result.country)) metaLine = `${result.country} · ${metaLine}`
      break
    default:
      metaLine = ''
  }

  const place = searchPlaceFromLocation(result)
  let findDays = null
  if (result.type === 'tag') {
    findDays = { kind: 'label', fields: { labelIds: [result.id] }, typeLabel }
  } else if (place) {
    findDays = { kind: 'place', fields: { places: [place] }, typeLabel }
  }
  return {
    id: `location:${result.type}:${result.category || result.country || ''}:${result.id ?? result.name}`,
    resultType: result.type,
    displayName,
    metaLine,
    typeLabel,
    icon: result.type === 'tag'
      ? 'pi pi-tag'
      : result.type === 'city'
        ? 'pi pi-building'
        : result.type === 'country'
          ? 'pi pi-globe'
          : result.category === 'favorite'
            ? 'pi pi-heart'
            : 'pi pi-map-marker',
    name: result.name,
    country: result.country,
    category: result.category,
    idValue: result.id,
    visitCount: Number(result.visitCount || 0),
    startTime: result.startTime,
    endTime: result.endTime,
    findDays,
    keywords: [result.country, result.category, result.type, result.name].filter(Boolean)
  }
}

const dedupeResults = (items) => {
  const seen = new Set()
  const unique = []

  for (const item of items) {
    const key = `${item.resultType}|${item.id}|${item.displayName}|${item.to || ''}|${item.setting || ''}`
    if (seen.has(key)) continue
    seen.add(key)
    unique.push(item)
  }

  return unique
}

const findDaysItem = (id, displayName, icon, fields) => ({ id: `find:${id}`, resultType: 'findDays', displayName, icon, fields })
const filterItem = (id, kind, icon, fields, labelName) => ({
  ...findDaysItem(id, filterLabel(kind, fields, { labelName }), icon, fields),
  kind,
  parts: filterParts(kind, fields, { labelName })
})

// Same rule as the backend's photo capability: enabled, with a server URL and an API key (masked here).
const immichConfigured = () => immichStore.fetchConfig()
  .then(config => Boolean(config?.enabled && config.serverUrl && config.apiKey), () => false)

// Asked once per launcher, only when a weather word was typed; on failure the search page explains instead.
let weatherStatus = null
const weatherEnabled = () => (weatherStatus ||= apiService.get('/weather/status', {}, { redirectOnServerError: false })
  .then((status) => status?.enabled !== false, () => true))

const keywordItems = async (query) => {
  let filters = keywordFilters(query)
  if (filters.some((filter) => filter.kind === 'photos') && !(await immichConfigured())) {
    filters = filters.filter((filter) => filter.kind !== 'photos')
  }
  if (filters.some((filter) => filter.kind === 'weather') && !(await weatherEnabled())) {
    filters = filters.filter((filter) => filter.kind !== 'weather')
  }
  return filters.map((filter) => filterItem(filter.label, filter.kind, filter.icon, filter.fields))
}

// null means the check failed: keep offering the text search rather than hiding it.
const textMatches = async (query) => {
  try {
    const result = await apiService.get('/timeline/search/text-match', { text: query }, { redirectOnServerError: false })
    return result.matches
  } catch {
    return null
  }
}

const locationItems = async (query, token) => {
  try {
    const matches = await store.searchLocations(query)
    await ensureTagsLoaded()
    if (token !== requestToken.value) return []

    const apiLocationItems = (matches || []).map(toLocationSuggestion)
    const tagItems = (tagsStore.timelineLabels || [])
      .filter((tag) => tag.name?.toLowerCase().includes(query.toLowerCase()))
      .map((tag) => toLocationSuggestion({ ...tag, type: 'tag' }))

    return searchAndRankItems(query, [...tagItems, ...apiLocationItems], { minScore: 90 })
      .sort((a, b) => {
        // Primary sort for locations: most visited first
        const visitsDiff = (b.item.visitCount || 0) - (a.item.visitCount || 0)
        if (visitsDiff !== 0) return visitsDiff

        // Tie-break with relevance score
        const scoreDiff = b.score - a.score
        if (scoreDiff !== 0) return scoreDiff

        return (a.item.displayName || '').localeCompare(b.item.displayName || '')
      })
      .map((entry) => entry.item)
      .slice(0, 12)
  } catch (error) {
    console.error('Unified search failed:', error)
    return []
  }
}

// Two intents, one action per row: "Find days" rows (resultType findDays) open the day search with a filter,
// "Go to" rows open a page. The "Mentions" row is only offered when the text search would find a day.
const buildSections = ({ query, textMatch, keywords, locations, pages, settings }) => {
  // With "Go to" rows below, the best two are enough here.
  const typedFilters = locations.filter((location) => location.findDays).slice(0, props.filtersOnly ? 8 : 2)
    .map(({ id, icon, displayName, findDays: { kind, fields, typeLabel } }) => ({
      ...filterItem(id, kind, icon, fields, () => displayName), typeLabel
    }))
  const findDays = [
    ...(textMatch === false ? [] : [filterItem('text', 'text', 'pi pi-search', { text: query })]),
    ...keywords,
    ...typedFilters
  ]
  if (props.filtersOnly) return findDays.length ? [{ label: t('search.launcher.searchTimeline'), items: findDays }] : []
  // Not a dead end: a text no day mentions still leads to the filters.
  if (!findDays.length && textMatch === false) {
    findDays.push({ ...findDaysItem('browse', t('search.launcher.browse'), 'pi pi-filter', {}),
      metaLine: t('search.launcher.noMention', { text: query }) })
  }
  const goTo = dedupeResults([...locations, ...pages, ...settings]).slice(0, 24)
  return [
    ...(findDays.length ? [{ label: t('search.launcher.searchTimeline'), items: findDays }] : []),
    ...(goTo.length ? [{ label: t('search.launcher.goTo'), items: goTo }] : [])
  ]
}

const isCurrent = (token, query) => token === requestToken.value && query === searchQuery.value?.trim?.()

// Rows belong to the text they were found for. Once the text changes they are dropped and the list closes,
// so a click or Enter can never act on the previous text's rows; it reopens when the new rows arrive.
const sectionsQuery = ref('')
// The dialog keeps its height until the new rows arrive instead of collapsing on every keystroke.
const root = ref(null)
const heldHeight = ref(0)
watch(searchQuery, (value) => {
  if (typeof value !== 'string' || value.trim() === sectionsQuery.value) return
  heldHeight.value = props.inline && value.trim() ? Math.max(heldHeight.value, root.value?.offsetHeight || 0) : 0
  requestToken.value++
  isSearching.value = false
  dismissedQuery.value = null
  sectionsQuery.value = value.trim()
  // Replacing an empty list would make PrimeVue open it to say that it is empty.
  if (sections.value.length) sections.value = []
  autocomplete.value?.hide()
})

const hasFocus = () => Boolean(autocomplete.value?.$el?.contains(document.activeElement))

const handleSearch = async (event) => {
  const query = event.query.trim()
  // PrimeVue starts the lookup after a typing pause; if focus left meanwhile (Tab), nobody is waiting for it.
  if (query !== searchQuery.value?.trim?.() || query === dismissedQuery.value || !hasFocus()) return
  const token = ++requestToken.value

  if (!query) {
    // An empty, focused field still offers the way to the filters.
    sectionsQuery.value = ''
    sections.value = [{ label: t('search.launcher.searchTimeline'),
      items: [findDaysItem('browse', t('search.launcher.browse'), 'pi pi-filter', {})] }]
    return
  }

  const pages = props.filtersOnly ? [] : searchAndRankItems(query, pageItems.value, { minScore: 120 })
    .map((entry) => entry.item)
    .slice(0, 8)

  const settings = props.filtersOnly ? [] : searchAndRankItems(query, settingItems.value, { minScore: 120 })
    .map((entry) => entry.item)
    .slice(0, 12)

  // One update once everything is known, so rows do not jump as answers arrive.
  isSearching.value = true
  const [textMatch, keywords, locations] = await Promise.all([
    textMatches(query),
    keywordItems(query),
    query.length < 2 ? [] : locationItems(query, token)
  ])
  if (token === requestToken.value) isSearching.value = false
  if (!isCurrent(token, query)) return
  sectionsQuery.value = query
  lastTextMatch.value = { text: query, matches: textMatch }
  heldHeight.value = 0
  sections.value = buildSections({ query, textMatch, keywords, locations, pages, settings })
}

const props = defineProps({
  /** Results flow below the input instead of floating, for the search dialog. */
  inline: Boolean,
  autofocus: Boolean,
  /** The search page's own field: suggests only filters and hands them to the page, which owns the text (v-model). */
  filtersOnly: Boolean,
  modelValue: { type: String, default: '' }
})
const emit = defineEmits(['select', 'filter', 'update:modelValue'])

if (props.filtersOnly) {
  watch(() => props.modelValue, (value) => { searchQuery.value = value }, { immediate: true, flush: 'sync' })
  // While a row is being chosen PrimeVue puts the row itself in the field; that is not text.
  watch(searchQuery, (value) => {
    if (typeof value !== 'object' || value === null) emit('update:modelValue', value || '')
  }, { flush: 'sync' })
}

/** Closes the list and gives up lookups for the current text. */
const close = () => {
  requestToken.value++
  isSearching.value = false
  heldHeight.value = 0
  // Coming back to the field later may show the suggestions again.
  dismissedQuery.value = hasFocus() ? searchQuery.value?.trim?.() ?? null : null
  autocomplete.value?.hide()
}

defineExpose({ close, focus: () => autocomplete.value?.$el?.querySelector('input')?.focus() })

// Inline results end where the on-screen keyboard starts: dvh ignores the keyboard, the visual viewport does not.
const INLINE_MARGIN = 24
const MIN_INLINE_HEIGHT = 96
const MAX_INLINE_HEIGHT = 512
const inlineListHeight = ref('min(60dvh, 32rem)')

const fitInlineList = () => {
  const viewport = window.visualViewport
  const input = autocomplete.value?.$el?.querySelector('input')
  if (!viewport || !input) return
  const visibleBottom = viewport.offsetTop + viewport.height
  const height = Math.floor(visibleBottom - input.getBoundingClientRect().bottom - INLINE_MARGIN)
  inlineListHeight.value = `${Math.min(MAX_INLINE_HEIGHT, Math.max(MIN_INLINE_HEIGHT, height))}px`
}

onMounted(async () => {
  if (props.autofocus) {
    await nextTick()
    const input = autocomplete.value?.$el?.querySelector('input')
    // PrimeVue's Dialog moves focus after its open animation to an [autofocus] element, else its close button.
    input?.setAttribute('autofocus', '')
    input?.focus()
  }
  if (!props.inline) return
  fitInlineList()
  window.visualViewport?.addEventListener('resize', fitInlineList)
})

onBeforeUnmount(() => window.visualViewport?.removeEventListener('resize', fitInlineList))

const resetSearch = (result) => {
  requestToken.value++
  isSearching.value = false
  autocomplete.value?.hide()
  searchQuery.value = ''
  sections.value = []
  store.clearSearchResults()
  emit('select', result)
}

const openSearch = (fields, result) => {
  router.push(timelineSearchLocation(fields))
  resetSearch(result)
}

const handleKeydown = (event) => {
  if (event.target.tagName !== 'INPUT') return
  if (event.key === 'Escape') {
    // The first Escape closes the list and keeps the text; only a second one reaches the dialog.
    if (event.target.getAttribute('aria-expanded') === 'true') {
      event.preventDefault()
      event.stopPropagation()
      close()
    }
    return
  }
  if (event.key === 'Tab') {
    // PrimeVue selects the highlighted row on Tab; leaving the field should only close the list, and a lookup
    // still running must not reopen it.
    event.stopPropagation()
    close()
    return
  }
  if (event.key !== 'Enter') return
  if (event.isComposing || event.repeat) {
    event.stopPropagation()
    return
  }
  if (event.target.getAttribute('aria-expanded') === 'true' && event.target.hasAttribute('aria-activedescendant')) return
  if (props.filtersOnly) {
    // Without a highlighted row Enter belongs to the form around the field, which also accepts an empty text.
    event.stopPropagation()
    close()
    return
  }
  // Suggestions have not arrived yet: Enter searches the typed text, like the highlighted first row would.
  const text = event.target.value.trim()
  if (!text) return
  event.preventDefault()
  event.stopPropagation()
  if (lastTextMatch.value.text === text && lastTextMatch.value.matches === false) {
    // No day mentions it, but the closed list may still hold something to choose.
    if (sections.value.length) autocomplete.value?.show()
    return
  }
  openSearch({ text }, { resultType: 'findDays', fields: { text } })
}

const chooseFilter = async ({ kind, fields }) => {
  // Let the field render the chosen row before putting text back, or it keeps showing the row.
  await nextTick()
  searchQuery.value = kind === 'text' ? fields.text : ''
  close()
  emit('filter', { kind, fields })
}

const handleSelect = (event) => {
  const result = event.value
  if (!result || !sections.value.some((section) => section.items.includes(result))) return
  if (props.filtersOnly) {
    chooseFilter(result)
    return
  }

  switch (result.resultType) {
    case 'findDays':
      openSearch(result.fields, result)
      return
    case 'tag': {
      const startDate = formatDateForUrl(result.startTime)
      const endDate = result.endTime ? formatDateForUrl(result.endTime) : formatDateForUrl(new Date())
      router.push({
        path: '/app/timeline',
        query: {
          start: startDate,
          end: endDate
        }
      })
      break
    }
    case 'place':
      router.push(`/app/place-details/${result.category}/${result.idValue}`)
      break
    case 'city':
      router.push(`/app/location-analytics/city/${encodeURIComponent(result.name)}`)
      break
    case 'country':
      router.push(`/app/location-analytics/country/${encodeURIComponent(result.name)}`)
      break
    case 'page':
      router.push(result.to)
      break
    case 'setting': {
      const query = {}
      if (result.tab) query.tab = result.tab
      if (result.setting) query.setting = result.setting
      router.push({ path: result.to, query })
      break
    }
    default:
      break
  }

  resetSearch(result)
}

const getIconClass = (result) => {
  return result.icon || 'pi pi-search'
}
</script>

<style scoped>
.location-search {
  width: 100%;
  max-width: 680px;
  margin: 0 auto;
}

.location-search :deep(.p-autocomplete) {
  width: 100%;
}

.location-search :deep(.p-autocomplete-input) {
  width: 100%;
  padding: 0.75rem 1rem;
  font-size: 1rem;
}

.location-search :deep(.p-autocomplete-overlay) {
  width: 100%;
}

/* In a dialog the field is its top row and the results are the rest of it, all on one surface. */
.location-search--inline {
  position: relative;
  max-width: none;
}

.location-search-icon {
  position: absolute;
  top: 1.2rem;
  left: 1.1rem;
  z-index: 1;
  color: var(--gp-text-secondary);
}

.location-search--inline :deep(.p-autocomplete) {
  flex-direction: column;
  align-items: stretch;
}

.location-search--inline :deep(.p-autocomplete-input) {
  height: 3.5rem;
  padding: 0 5rem 0 3rem;
  border: 0;
  border-radius: 0;
  border-bottom: 1px solid var(--gp-border);
  background: transparent;
  box-shadow: none;
  outline: none;
  font-size: 1.05rem;
}

.location-search--inline :deep(.p-autocomplete-loader) {
  top: 1.75rem;
  right: 3.5rem;
}

/* A floating overlay inside a modal is clipped by it and fights the on-screen keyboard. */
.location-search--inline :deep(.p-autocomplete-overlay) {
  position: static !important;
  border: 0;
  background: transparent;
  box-shadow: none;
}

/* The field is part of the box around it, which shows the border and the focus, and the list is as wide as that box.
   PrimeVue positions the list with inline styles, hence !important. */
.location-search--field {
  flex: 1;
  min-width: 0;
  max-width: none;
  height: 100%;
}

.location-search--field :deep(.p-autocomplete) {
  position: static !important;
  height: 100%;
}

.location-search--field :deep(.p-autocomplete-input) {
  height: 100%;
  padding: 0 0.25rem;
  border: 0;
  background: transparent;
  box-shadow: none;
  outline: none;
}

.location-search--field :deep(.p-autocomplete-loader) { right: 5.25rem; }

.location-search--field :deep(.p-autocomplete-overlay) {
  top: calc(100% + 0.35rem) !important;
  right: -1px;
  left: -1px !important;
  width: auto;
  margin: 0 !important;
  border-radius: var(--gp-radius-large);
}

.location-search :deep(.p-autocomplete-list) { padding: 0.25rem 0.4rem 0.5rem; }

.location-search :deep(.p-autocomplete-option-group) { padding: 0.7rem 0.75rem 0.25rem; background: transparent; }

.location-search :deep(.p-autocomplete-option-group:not(:first-child)) {
  margin-top: 0.4rem;
  border-top: 1px solid var(--gp-border);
}

.location-search :deep(.p-autocomplete-option) {
  min-height: 3rem;
  padding: 0.35rem 0.75rem;
  border-radius: var(--gp-radius-medium);
}

.location-search :deep(.p-autocomplete-option.p-focus) { background: var(--gp-primary-soft); }

.location-search-status {
  margin: 0;
  padding: 1rem 1.15rem;
  font-size: 0.875rem;
  color: var(--gp-text-secondary);
}

.search-section-label {
  font-size: 0.8rem;
  font-weight: 600;
  color: var(--gp-text-secondary);
}

/* PrimeVue options are nowrap flex rows that clip overflow; let the row shrink and wrap instead. */
.search-result-item {
  flex: 1;
  min-width: 0;
  white-space: normal;
  display: flex;
  align-items: center;
  gap: 0.8rem;
}

.result-icon {
  flex: none;
  width: 1.25rem;
  font-size: 1.05rem;
  text-align: center;
  color: var(--gp-text-secondary);
}

.p-autocomplete-option.p-focus .result-icon { color: var(--gp-primary-text); }

.result-content {
  flex: 1;
  min-width: 0;
}

.result-name {
  font-weight: 600;
  color: var(--gp-text-primary);
  overflow-wrap: anywhere;
}

.result-filter { font-weight: 400; color: var(--gp-text-secondary); }
.result-filter strong { font-weight: 600; color: var(--gp-text-primary); }

.result-meta, .result-type {
  font-size: 0.8rem;
  color: var(--gp-text-secondary);
}

.result-type { flex: none; }

/* What Enter would open; pointless where there is no keyboard. */
.result-enter {
  display: none;
  flex: none;
  padding: 0 0.45rem;
  border: 1px solid var(--gp-primary-soft-border);
  border-radius: var(--gp-radius-small);
  font-size: 0.85rem;
  color: var(--gp-primary-text);
}

.result-enter::before { content: '↵'; }

@media (hover: hover) and (pointer: fine) {
  /* The field itself carries p-focus too, so name the row. */
  .p-autocomplete-option.p-focus .result-enter { display: block; }
}

@media (max-width: 768px) {
  .location-search {
    max-width: 100%;
  }
}
</style>
