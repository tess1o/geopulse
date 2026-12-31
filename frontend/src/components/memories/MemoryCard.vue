<template>
  <article class="memory-card" :class="[`tone-${kind.tone}`, { 'is-lead': lead, 'has-media': hasMedia }]" :aria-labelledby="headlineId">
    <div v-if="hasMedia" class="memory-media" aria-hidden="true">
      <span v-if="flagClass" class="memory-media-flag flag" :class="flagClass" />
      <svg v-else class="memory-media-route" viewBox="0 0 400 120" preserveAspectRatio="xMidYMid meet">
        <path d="M70 88 Q 200 -6 330 50" fill="none" stroke="currentColor" stroke-width="3" stroke-dasharray="2 9" stroke-linecap="round" />
        <circle cx="70" cy="88" r="6" class="route-home" />
        <circle cx="330" cy="50" r="9" fill="currentColor" />
        <circle cx="330" cy="50" r="18" fill="currentColor" opacity="0.18" />
        <text x="70" y="114" text-anchor="middle" class="route-label">{{ t('memories.card.home') }}</text>
      </svg>
    </div>

    <div class="memory-body">
      <header class="memory-top">
        <span v-if="!lead" class="memory-icon" aria-hidden="true"><i :class="kind.icon" /></span>
        <p class="memory-eyebrow">
          <span class="memory-kind"><i v-if="lead" :class="kind.icon" aria-hidden="true" />{{ kindText }}</span>
          <span v-if="whenLine" class="memory-when">{{ whenLine }}</span>
          <time v-if="datesText" :datetime="card.localStart" :title="zoneText">{{ datesText }}</time>
        </p>
        <Button
          icon="pi pi-ellipsis-h"
          text
          rounded
          severity="secondary"
          class="memory-more"
          aria-haspopup="true"
          :aria-controls="menuId"
          :aria-label="t('memories.card.actions.more', { headline })"
          @click="menu.toggle($event)"
        />
        <Menu :id="menuId" ref="menu" :model="menuItems" popup />
      </header>

      <div class="memory-title">
        <span
          v-if="flagClass && !lead"
          class="memory-flag flag"
          :class="flagClass"
          role="img"
          :aria-label="t('memories.card.flag', { country: card.headline })"
        />
        <h3 :id="headlineId" class="memory-headline">{{ headline }}</h3>
      </div>
      <p v-if="card.addressLine" class="memory-address">{{ card.addressLine }}</p>

      <p v-if="story.length" class="memory-story">{{ story.join(' ') }}</p>
      <blockquote v-if="card.note?.snippet" class="memory-note">“{{ card.note.snippet }}”</blockquote>

      <ul v-if="card.facts?.places?.length" class="memory-places">
        <li v-for="place in card.facts.places" :key="place"><i class="pi pi-map-marker" aria-hidden="true" />{{ place }}</li>
      </ul>

      <MemoryPhotoStrip
        v-if="card.photoWindow"
        :window="card.photoWindow"
        :headline="headline"
        :limit="lead ? 6 : 3"
        @open="emit('open-photos', $event)"
        @open-all="emit('open-all-photos', $event)"
      />

      <ul v-if="badges.length" class="memory-badges">
        <li v-for="badge in badges" :key="badge.text">
          <span v-if="badgeFlag(badge)" class="flag" :class="badgeFlag(badge)" aria-hidden="true" />
          <i v-else class="pi pi-flag" aria-hidden="true" />{{ badge.text }}
        </li>
      </ul>

      <footer class="memory-actions">
        <Button
          :label="action.label"
          icon="pi pi-arrow-right"
          icon-pos="right"
          :text="!lead"
          :class="lead ? 'memory-primary' : 'memory-link'"
          @click="router.push(action.to)"
        />
      </footer>
    </div>
  </article>
</template>

<script setup>
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Button from 'primevue/button'
import Menu from 'primevue/menu'
import MemoryPhotoStrip from './MemoryPhotoStrip.vue'
import { useUnits } from '@/composables/useUnits'
import { getCountryFlagClass } from '@/utils/countryFlags'
import {
  badgeLines,
  formatDateRange,
  headlineOf,
  hideLabel,
  kindLabel,
  kindOf,
  primaryAction,
  storyLines,
  whenText
} from '@/utils/memoryText'

const props = defineProps({
  card: { type: Object, required: true },
  current: { type: Boolean, default: true },
  today: { type: String, default: null },
  lead: { type: Boolean, default: false }
})
const emit = defineEmits(['hide', 'hide-dates', 'open-photos', 'open-all-photos'])
const { t, locale } = useI18n()
const router = useRouter()
const { getDistanceUnit } = useUnits()
const menu = ref(null)

const safeKey = computed(() => String(props.card.key).replace(/[^A-Za-z0-9_-]/g, '-').slice(0, 80))
const headlineId = computed(() => `memory-${safeKey.value}`)
const menuId = computed(() => `memory-menu-${safeKey.value}`)

const kind = computed(() => kindOf(props.card))
const headline = computed(() => headlineOf(props.card, { current: props.current }))
const kindText = computed(() => kindLabel(props.card))
const whenLine = computed(() => whenText(props.card, { current: props.current, today: props.today }))
const datesText = computed(() => props.card.type === 'REDISCOVER'
  ? ''
  : formatDateRange(props.card.localStart, props.card.localEnd, locale.value))
const zoneText = computed(() => props.card.timezoneFallback
  ? t('memories.card.zoneFallback', { zone: props.card.timezone })
  : t('memories.card.zone', { zone: props.card.timezone }))
const story = computed(() => storyLines(props.card, { locale: locale.value, unit: getDistanceUnit() }))
const badges = computed(() => badgeLines(props.card))
const action = computed(() => primaryAction(props.card))
const flagClass = computed(() => props.card.subject === 'FIRST_COUNTRY' ? getCountryFlagClass(props.card.headline) : null)
/** A week went to several places, not one. */
const drawsRoute = computed(() => props.card.subject !== 'WEEK' && props.card.facts?.distanceFromHomeKm > 0)
/** Only a lead with something to draw has a picture on top; an icon alone would repeat the one beside the kind. */
const hasMedia = computed(() => props.lead && Boolean(flagClass.value || drawsRoute.value))
const badgeFlag = (badge) => badge.type === 'FIRST_COUNTRY' ? getCountryFlagClass(badge.name) : null

const menuItems = computed(() => (props.card.hideTargets || []).map(target => ({
  label: hideLabel(target),
  icon: target.kind === 'DATES' ? 'pi pi-calendar-minus' : target.kind === 'MEMORY' || target.kind === 'EVENT'
    ? 'pi pi-eye-slash' : 'pi pi-map-marker',
  command: () => emit(target.kind === 'DATES' ? 'hide-dates' : 'hide', target)
})))
</script>

<style scoped>
/* One colour family per kind of memory, from the theme tokens, so both themes keep their contrast. The colour
   marks icons and media only; text keeps the regular text colours. */
.tone-journey { --memory-accent: var(--gp-primary-text); --memory-soft: var(--gp-primary-soft); }
.tone-city { --memory-accent: var(--gp-info-text); --memory-soft: var(--gp-info-soft); }
.tone-first { --memory-accent: var(--gp-warning-text); --memory-soft: var(--gp-warning-soft); }
.tone-personal { --memory-accent: var(--gp-timeline-purple-text); --memory-soft: var(--gp-timeline-purple-light); }
.tone-rediscover { --memory-accent: var(--gp-success-text); --memory-soft: var(--gp-success-soft); }

.memory-card {
  display: flex;
  flex-direction: column;
  background: var(--gp-surface-card);
  border: 1px solid var(--gp-border);
  border-top: 3px solid var(--memory-accent);
  border-radius: 16px;
  overflow: hidden;
  min-width: 0;
}

.memory-card.has-media {
  border-top-width: 1px;
}

.memory-media {
  position: relative;
  height: 150px;
  display: grid;
  place-items: center;
  color: var(--memory-accent);
  background:
    radial-gradient(circle at 78% 40%, var(--memory-soft), transparent 60%),
    radial-gradient(circle at 18% 75%, var(--memory-soft), transparent 55%),
    var(--gp-surface-ground);
  border-bottom: 1px solid var(--gp-border);
}

.memory-media-route {
  width: min(100%, 420px);
  height: 100%;
}

.route-home {
  fill: var(--gp-text-secondary);
}

.route-label {
  fill: var(--gp-text-secondary);
  font-size: 13px;
}

.memory-media-flag {
  /* The sprite keeps its 44:30 flags only at that aspect ratio. */
  width: 88px;
  height: 60px;
  border-radius: 8px;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.25);
}

.memory-body {
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
  padding: var(--gp-spacing-lg) var(--gp-spacing-lg) var(--gp-spacing-md);
  flex: 1;
}

.memory-top {
  display: flex;
  align-items: flex-start;
  gap: 0.75rem;
}

.memory-icon {
  flex-shrink: 0;
  width: 2.5rem;
  height: 2.5rem;
  border-radius: 12px;
  display: grid;
  place-items: center;
  background: var(--memory-soft);
  color: var(--memory-accent);
  font-size: 1.1rem;
}

.memory-eyebrow {
  flex: 1;
  min-width: 0;
  margin: 0;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  column-gap: 0.5rem;
  row-gap: 0.15rem;
  font-size: 0.8rem;
  color: var(--gp-text-secondary);
}

.memory-kind {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  font-weight: 700;
  letter-spacing: 0.03em;
  text-transform: uppercase;
  color: var(--gp-text-primary);
}

.memory-kind i {
  color: var(--memory-accent);
}

.memory-when::before,
.memory-eyebrow time::before {
  content: '·';
  margin-right: 0.5rem;
  color: var(--gp-text-muted);
}

.memory-more {
  flex-shrink: 0;
  margin: -0.35rem -0.5rem 0 0;
}

.memory-title {
  display: flex;
  align-items: center;
  gap: 0.6rem;
}

.memory-flag {
  flex-shrink: 0;
  width: 2.2rem;
  height: 1.5rem;
  border-radius: 3px;
}

.memory-headline {
  margin: 0;
  font-size: 1.3rem;
  line-height: 1.25;
  color: var(--gp-text-primary);
  overflow-wrap: anywhere;
}

.is-lead .memory-headline {
  font-size: 1.75rem;
}

.memory-address {
  margin: -0.35rem 0 0;
  font-size: 0.85rem;
  color: var(--gp-text-secondary);
}

.memory-story {
  margin: 0;
  color: var(--gp-text-primary);
  line-height: 1.55;
}

.is-lead .memory-story {
  font-size: 1.05rem;
}

.memory-note {
  margin: 0;
  padding: 0.6rem 0.9rem;
  border-radius: 12px;
  border-left: 3px solid var(--memory-accent);
  background: var(--gp-surface-ground);
  color: var(--gp-text-primary);
  font-style: italic;
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.memory-places,
.memory-badges {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-wrap: wrap;
  gap: 0.4rem;
}

.memory-places li,
.memory-badges li {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  padding: 0.25rem 0.65rem;
  border-radius: 999px;
  font-size: 0.8rem;
  color: var(--gp-text-primary);
  background: var(--gp-surface-ground);
  border: 1px solid var(--gp-border);
}

.memory-places i {
  color: var(--memory-accent);
  font-size: 0.75rem;
}

.memory-badges li {
  background: var(--gp-warning-soft);
  border-color: var(--gp-warning-border);
}

.memory-badges .flag {
  width: 1.1rem;
  height: 0.75rem;
  border-radius: 2px;
}

.memory-actions {
  margin-top: auto;
  padding-top: 0.25rem;
}

.memory-link {
  padding-left: 0;
}

@media (max-width: 640px) {
  .memory-media {
    height: 120px;
  }

  .is-lead .memory-headline {
    font-size: 1.45rem;
  }

  .memory-primary {
    width: 100%;
  }

  .memory-body {
    padding: var(--gp-spacing-md);
  }
}
</style>
