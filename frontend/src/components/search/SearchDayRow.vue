<template>
  <article class="search-day" :class="{ 'search-day--selected': selected }"
    @mouseenter="emit('hover', true)" @mouseleave="emit('hover', false)"
    @focusin="emit('hover', true)" @focusout="emit('hover', false)">
    <div class="search-day-head">
      <h4>
        <!-- The button covers the whole card (::after); the other controls sit above it. -->
        <button type="button" class="search-day-date" :data-day="day.date" :aria-pressed="selected" @click="emit('select')">
          <time :datetime="day.date">{{ formatSearchDay(day.date) }}<span class="sr-only"> {{ day.date.slice(0, 4) }}</span></time>
        </button>
      </h4>
      <span v-if="weather" class="search-day-weather" :class="{ 'search-day-weather--matched': weather.matched }">
        <i :class="weather.icon" aria-hidden="true" />{{ weather.label }}
        <span v-if="weather.matched" class="search-match-mark">
          <i class="pi pi-check-circle" aria-hidden="true" /><span class="sr-only">{{ t('search.matchedMark') }}</span>
        </span>
      </span>
    </div>

    <div v-for="section in sections" :key="section.kind" class="search-day-section" :class="`search-day-section--${section.kind}`">
      <p v-if="section.heading" class="search-day-subheading">{{ section.heading }}</p>
      <ul class="search-day-evidence" :class="`search-day-evidence--${section.kind}`">
        <li v-for="group in section.groups" :key="group.key">
          <i :class="group.icon" aria-hidden="true" />
          <div class="search-evidence-body">
            <component :is="item.action ? 'button' : 'span'" v-for="(item, index) in group.items" :key="item.id"
              :type="item.action ? 'button' : undefined" class="search-evidence"
              :aria-label="index ? `${group.label} ${item.time}` : undefined"
              @click="item.action && emit('focus', item)">
              <strong v-if="!index">{{ group.label }}</strong>
              <span v-if="item.time" class="search-evidence-time">{{ item.time }}</span>
              <span v-if="item.snippet" class="search-evidence-snippet">{{ item.snippet }}</span>
            </component>
            <span v-if="group.matchDescription" class="search-match-mark" :title="group.matchDescription">
              <i class="pi pi-check-circle" aria-hidden="true" /><span class="sr-only">{{ group.matchDescription }}</span>
            </span>
          </div>
        </li>
      </ul>
    </div>

    <ul v-if="photos.length" class="search-day-photos">
      <li v-for="(photo, index) in shownPhotos" :key="photo.id">
        <button type="button" class="search-photo" :class="{ 'search-photo--matched': photo.matched }"
          :aria-label="photoLabel(photo, index)" @click="emit('photo', photos, index)">
          <img v-if="thumbnails[photo.id]" :src="thumbnails[photo.id]" alt="" />
          <i v-else class="pi pi-image" aria-hidden="true" />
          <span v-if="morePhotos && index === shownPhotos.length - 1" class="search-photo-more" aria-hidden="true">+{{ morePhotos }}</span>
          <!-- Not colour alone: a matched photo also carries a check mark. -->
          <i v-if="photo.matched" class="pi pi-check-circle search-match-mark" aria-hidden="true" />
        </button>
      </li>
    </ul>

    <div v-if="hiddenGroups || expanded || selected || moreInTimeline" class="search-day-footer">
      <button v-if="selected && mapLink" type="button" class="search-day-link" @click="emit('map')">
        <i class="pi pi-map" aria-hidden="true" />{{ t('search.showOnMap') }}
      </button>
      <button v-if="hiddenGroups || expanded" type="button" class="search-day-link" :aria-expanded="expanded" @click="expanded = !expanded">
        {{ expanded ? t('search.showLess') : t('search.showMore', { count: hiddenGroups }) }}
      </button>
      <button v-if="selected || moreInTimeline" type="button" class="search-day-link search-day-timeline" @click="emit('timeline')">
        <i class="pi pi-external-link" aria-hidden="true" />{{ selected ? t('search.openTimeline') : t('search.moreInTimeline') }}
      </button>
    </div>
  </article>
</template>

<script setup>
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useTimezone } from '@/composables/useTimezone'
import { getMovementTypeIcon, MOVEMENT_TYPES } from '@/constants/movementTypes'
import { useAuthStore } from '@/stores/auth'
import { formatDistance } from '@/utils/calculationsHelpers'
import { haversineDistanceMetersFromCoordinates } from '@/utils/geoDistance'
import { formatTemperature, getWeatherCodeInfo } from '@/utils/weatherDisplay'
import { imageService } from '@/utils/imageService'
import { formatSearchDay } from '@/utils/searchDates'
import { conditionCode, searchWeatherCondition, WEATHER_CONDITIONS } from '@/utils/searchFilterLabels'

const props = defineProps({
  day: { type: Object, required: true },
  selected: Boolean,
  /** The map is not on screen, so a selected day offers the way to it. */
  mapLink: Boolean
})
const emit = defineEmits(['select', 'focus', 'photo', 'timeline', 'map', 'hover'])
const { t } = useI18n()
const timezone = useTimezone()
const auth = useAuthStore()
const matchedFilters = { text: 'text', places: 'place', stay: 'place', trip: 'trip', labelIds: 'label', hasNote: 'note', weather: 'weather' }
// Where the day was says most about it, so stays lead.
const kindOrder = ['STAY', 'TRIP', 'NOTE', 'LABEL']
const kindIcons = { STAY: 'pi pi-map-marker', NOTE: 'pi pi-file-edit', LABEL: 'pi pi-tag' }
const MAX_ROWS = 4
const MAX_OTHER_ROWS = 3
const MAX_PHOTOS = 4
// Visits to one place differ by a few metres of GPS noise; the same name further apart is another place.
const SAME_PLACE_METERS = 200

const photos = computed(() => props.day.evidence.filter(item => item.kind === 'PHOTO' && item.assetId).map(item => {
  const path = `/integrations/immich/photos/${encodeURIComponent(item.assetId)}`
  return {
    id: item.assetId, originalFileName: item.title, takenAt: item.startUtc, matched: item.matched?.includes('photos'),
    thumbnailUrl: `${path}/thumbnail`, previewUrl: `${path}/preview`, downloadUrl: `${path}/download`
  }
}))
const shownPhotos = computed(() => photos.value.slice(0, MAX_PHOTOS))
// The day's photo count also covers photos the response does not list.
const morePhotos = computed(() => Math.max(props.day.counts.photos ?? 0, photos.value.length) - shownPhotos.value.length)
const thumbnails = shallowRef({})

function photoLabel(photo, index) {
  const name = photo.originalFileName || t('photoViewer.thumbnails.altFallback', { index: index + 1 })
  const more = morePhotos.value && index === shownPhotos.value.length - 1
  return [name, photo.matched && t('search.matchedMark'),
    more && t('search.morePhotos', { count: morePhotos.value }, morePhotos.value)].filter(Boolean).join(', ')
}

watch(shownPhotos, (items, _, onCleanup) => {
  let cancelled = false
  const urls = new Map()
  thumbnails.value = {}
  onCleanup(() => {
    cancelled = true
    urls.forEach(url => imageService.revokeBlobUrl(url))
  })
  for (const photo of items) {
    imageService.loadAuthenticatedImage(photo.thumbnailUrl).then(url => {
      if (cancelled) {
        imageService.revokeBlobUrl(url)
        return
      }
      urls.set(photo.id, url)
      thumbnails.value = Object.fromEntries(urls)
    }).catch(() => {
      // The thumbnail can fail independently of the preview.
    })
  }
}, { immediate: true })

const weather = computed(() => {
  const item = props.day.evidence.find(entry => entry.kind === 'WEATHER')
  if (!item) return null
  const metrics = item.metrics || {}
  // A matched sample comes with the condition it was counted for; otherwise name it the way search would count it.
  const condition = WEATHER_CONDITIONS.includes(item.title) ? item.title : searchWeatherCondition(metrics)
  const info = getWeatherCodeInfo(condition ? conditionCode(condition) : metrics.weatherCode)
  const name = condition ? t(`search.weatherConditions.${condition}`) : t(info.key)
  const temperature = metrics.temperatureC == null ? null : formatTemperature(metrics.temperatureC, auth.temperatureUnit)
  return { label: [name, temperature].filter(Boolean).join(' · '), icon: info.icon, matched: item.matched.length > 0 }
})

const evidence = computed(() => props.day.evidence.filter(item => kindOrder.includes(item.kind)).map(item => {
  let label = item.title || t(`search.evidence.${item.kind}`)
  let icon = kindIcons[item.kind]
  if (item.kind === 'TRIP') {
    if (MOVEMENT_TYPES.includes(item.title)) label = t(`movementTypes.${item.title}`)
    if (item.metrics?.distanceMeters) label = `${label} · ${formatDistance(item.metrics.distanceMeters)}`
    icon = getMovementTypeIcon(item.title)
  }
  const time = ['STAY', 'TRIP'].includes(item.kind) && item.startUtc
    ? [item.startUtc, item.endUtc].filter(Boolean).map(value => timezone.formatTime(value)).join(' – ')
    : ''
  return { ...item, label, icon, time, action: item.kind !== 'LABEL' }
}).sort((a, b) => kindOrder.indexOf(a.kind) - kindOrder.indexOf(b.kind)))

const samePlace = (a, b) => a.kind === 'STAY' && b.kind === 'STAY' && a.title && a.title === b.title &&
  haversineDistanceMetersFromCoordinates(a.latitude, a.longitude, b.latitude, b.longitude) <= SAME_PLACE_METERS

// Repeated visits to one place share a row; each time still leads to its own visit.
function groupEvidence(items) {
  const groups = []
  for (const item of items) {
    const group = groups.find(({ items: [first] }) => samePlace(first, item))
    if (group) group.items.push(item)
    else groups.push({ key: `${item.kind}:${item.id}`, icon: item.icon, label: item.label, items: [item] })
  }
  return groups.map(group => {
    const kinds = [...new Set(group.items.flatMap(item => item.matched).map(match => matchedFilters[match]).filter(Boolean))]
    return { ...group, matchDescription: kinds.length
      ? t('search.matched', { filters: kinds.map(kind => t(`search.filters.${kind}`)).join(', ') }) : '' }
  })
}

const expanded = ref(false)
// Events that satisfied a filter come first; the rest of the day is context, not a match.
const allSections = computed(() => {
  const matched = groupEvidence(evidence.value.filter(item => item.matched.length))
  const other = groupEvidence(evidence.value.filter(item => !item.matched.length))
  if (!matched.length) return other.length ? [{ kind: 'all', groups: other, max: MAX_ROWS }] : []
  return [
    { kind: 'matched', groups: matched, max: MAX_ROWS },
    ...(other.length ? [{ kind: 'other', groups: other, max: MAX_OTHER_ROWS, heading: t('search.alsoThatDay') }] : [])
  ]
})
const sections = computed(() => allSections.value.map(section => ({
  ...section, groups: expanded.value ? section.groups : section.groups.slice(0, section.max)
})))
const hiddenGroups = computed(() => (expanded.value ? 0
  : allSections.value.reduce((sum, { groups, max }) => sum + Math.max(0, groups.length - max), 0)))
// The response caps the events of a busy day. Once everything it holds is shown, the rest is only in the Timeline.
const moreInTimeline = computed(() => !hiddenGroups.value && kindOrder.some(kind => props.day.hasMore?.[kind]))
</script>

<style scoped>
.search-day {
  position: relative;
  display: grid;
  gap: 0.5rem;
  padding: 0.8rem 1rem 0.9rem;
  border-bottom: 1px solid var(--gp-border);
}

/* A touch leaves its hover behind, which would look like a selection. */
@media (hover: hover) {
  .search-day:hover { background: var(--gp-surface-hover); }
}

.search-day--selected, .search-day--selected:hover {
  background: var(--gp-primary-soft);
  box-shadow: inset 3px 0 0 var(--gp-primary);
}

.search-day-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
}

.search-day h4 {
  margin: 0;
  font-size: 1rem;
}

.search-day-date {
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--gp-text-primary);
  font: inherit;
  font-weight: 700;
  text-align: start;
  cursor: pointer;
}

.search-day-date::after {
  content: '';
  position: absolute;
  inset: 0;
}

.search-day-date:focus-visible { outline: none; }

.search-day-date:focus-visible::after {
  outline: 2px solid var(--gp-primary);
  outline-offset: -2px;
}

.search-day-weather {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  font-size: 0.875rem;
  color: var(--gp-text-secondary);
}

.search-day-weather--matched, .search-match-mark { color: var(--gp-primary-text); }

.search-day-section { min-width: 0; }

.search-day-subheading {
  margin: 0 0 0.2rem;
  font-size: 0.75rem;
  font-weight: 600;
  color: var(--gp-text-secondary);
}

.search-day-evidence, .search-day-photos {
  padding: 0;
  margin: 0;
  list-style: none;
}

.search-day-evidence { display: grid; gap: 0.3rem; }

.search-day-evidence li {
  display: flex;
  gap: 0.5rem;
  min-width: 0;
  font-size: 0.875rem;
  line-height: 1.4;
}

.search-day-evidence li > i {
  flex: none;
  width: 1rem;
  margin-top: 0.2rem;
  font-size: 0.875rem;
  text-align: center;
  color: var(--gp-primary-text);
}

.search-evidence-body {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 0.1rem 0.5rem;
  min-width: 0;
}

.search-evidence {
  max-width: 100%;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--gp-text-primary);
  font: inherit;
  text-align: start;
  overflow-wrap: anywhere;
}

.search-evidence strong { font-weight: 600; }
.search-evidence-time { color: var(--gp-text-secondary); white-space: nowrap; }
.search-evidence strong + .search-evidence-time { margin-inline-start: 0.5rem; }
/* Between the times of several visits, outside the button so that it is not underlined with it. */
.search-evidence + .search-evidence { margin-inline-start: 0.4rem; }
.search-evidence + .search-evidence::before { content: '·'; position: absolute; inset-inline-start: -0.65rem; color: var(--gp-text-secondary); }

.search-evidence-snippet {
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow: hidden;
  color: var(--gp-text-secondary);
}

/* Above the button that covers the card. */
button.search-evidence, .search-photo, .search-day-link { position: relative; z-index: 1; cursor: pointer; }

button.search-evidence:hover, button.search-evidence:hover .search-evidence-time, .search-day-link:hover {
  color: var(--gp-primary-text);
  text-decoration: underline;
  text-underline-offset: 0.2em;
}

button.search-evidence:focus-visible, .search-photo:focus-visible, .search-day-link:focus-visible {
  outline: 2px solid var(--gp-primary);
  outline-offset: 2px;
  border-radius: var(--gp-radius-small);
}

.search-day-evidence--other li, .search-day-evidence--other .search-evidence { color: var(--gp-text-secondary); }
.search-day-evidence--other li > i { color: var(--gp-text-secondary); }
.search-day-evidence--other .search-evidence strong { font-weight: 500; }

.search-day-photos {
  display: flex;
  flex-wrap: wrap;
  gap: 0.4rem;
}

.search-photo {
  display: grid;
  place-items: center;
  width: 4.75rem;
  aspect-ratio: 1;
  padding: 0;
  overflow: hidden;
  border: 0;
  border-radius: var(--gp-radius-medium);
  background: var(--gp-surface-muted);
  color: var(--gp-text-secondary);
}

.search-photo:hover { filter: brightness(1.08); }
.search-photo--matched { box-shadow: 0 0 0 2px var(--gp-primary); }
.search-photo img { width: 100%; height: 100%; object-fit: cover; }

.search-photo-more {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  background: rgba(15, 23, 42, 0.6);
  color: #fff;
  font-size: 1.05rem;
  font-weight: 600;
}

.search-photo .search-match-mark {
  position: absolute;
  right: 0.2rem;
  bottom: 0.2rem;
  padding: 0.1rem;
  border-radius: 50%;
  background: var(--gp-surface-card);
}

.search-day-footer {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 0.25rem 1rem;
}

.search-day-link {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--gp-primary-text);
  font: inherit;
  font-size: 0.875rem;
  font-weight: 500;
}

.search-day-timeline { margin-inline-start: auto; }

/* Comfortable touch targets: the area around the text grows, not the text's own box, so rows stay aligned. */
@media (max-width: 768px), (pointer: coarse) {
  .search-day-evidence { gap: 0.9rem; }
  .search-day-link { min-height: 2.75rem; }

  button.search-evidence::after {
    content: '';
    position: absolute;
    inset: -0.6rem -0.2rem;
  }
}

/* Four photos fill the width of a phone. */
@media (max-width: 768px) {
  .search-day-photos { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); }
  .search-photo { width: 100%; }
}
</style>
