<template>
  <AppLayout variant="default">
    <PageContainer max-width="default">
      <div class="memories">
        <header class="memories-header">
          <div class="memories-heading">
            <p class="memories-kicker">{{ kicker }}</p>
            <h1>{{ heading }}</h1>
            <Button
              v-if="edition?.historyStart"
              :label="t('memories.page.chooseWeek')"
              icon="pi pi-calendar"
              text
              size="small"
              class="memories-choose-week"
              @click="openWeekPicker"
            />
            <p v-if="summary" class="memories-summary">{{ summary }}</p>
          </div>
          <div class="memories-header-actions">
            <RouterLink v-if="showGetWeekly" class="memories-get-weekly" :to="{ path: '/app/profile', query: { tab: 'notifications', setting: 'memoriesEnabled' } }">
              <i class="pi pi-bell" aria-hidden="true" />{{ t('memories.page.getWeekly') }}
            </RouterLink>
            <Button :label="t('memories.page.hiddenList')" icon="pi pi-eye-slash" text @click="hiddenVisible = true" />
          </div>
        </header>

        <div v-if="store.loading" class="memories-state" role="status">
          <ProgressSpinner style="width: 2.5rem; height: 2.5rem" />
          <p>{{ t('memories.page.loading') }}</p>
        </div>

        <BaseCard v-else-if="store.error" class="memories-state">
          <i class="pi pi-exclamation-triangle memories-state-icon" aria-hidden="true" />
          <h2>{{ t('memories.error.title') }}</h2>
          <Button :label="t('memories.error.retry')" icon="pi pi-refresh" @click="load" />
        </BaseCard>

        <template v-else-if="edition">
          <BaseCard v-if="!edition.historyStart" class="memories-state">
            <i class="pi pi-images memories-state-icon" aria-hidden="true" />
            <h2>{{ t('memories.empty.noHistoryTitle') }}</h2>
            <p>{{ t('memories.empty.noHistoryText') }}</p>
            <div class="memories-state-links">
              <RouterLink to="/app/data-export-import">{{ t('memories.empty.importData') }}</RouterLink>
              <RouterLink to="/app/location-sources">{{ t('memories.empty.setUpTracking') }}</RouterLink>
            </div>
          </BaseCard>

          <BaseCard v-else-if="firstMemories > edition.editionDate && visibleCards.length === 0" class="memories-state">
            <i class="pi pi-hourglass memories-state-icon" aria-hidden="true" />
            <h2>{{ t('memories.empty.firstYearTitle', { date: formatCalendarDate(firstMemories, locale) }) }}</h2>
            <p>{{ t('memories.empty.firstYearText') }}</p>
            <div class="memories-state-links">
              <RouterLink to="/app/timeline">{{ t('memories.empty.openTimeline') }}</RouterLink>
              <RouterLink to="/app/rewind">{{ t('memories.empty.openRewind') }}</RouterLink>
            </div>
          </BaseCard>

          <BaseCard v-else-if="visibleCards.length === 0 && edition.hiddenCount > 0 && undoable.length === 0" class="memories-state">
            <i class="pi pi-eye-slash memories-state-icon" aria-hidden="true" />
            <h2>{{ t('memories.empty.allHiddenTitle') }}</h2>
            <p>{{ t('memories.empty.allHiddenText') }}</p>
            <Button :label="t('memories.empty.manageHidden')" text @click="hiddenVisible = true" />
          </BaseCard>

          <BaseCard v-else-if="visibleCards.length === 0 && undoable.length === 0" class="memories-state">
            <i class="pi pi-sun memories-state-icon" aria-hidden="true" />
            <h2>{{ t('memories.empty.quietTitle') }}</h2>
            <p>{{ t('memories.empty.quietText', { date: formatCalendarDate(edition.nextEditionDate, locale) }) }}</p>
          </BaseCard>

          <div v-if="leadItem" class="memories-lead">
            <div v-if="leadItem.undo" class="memory-hidden-row" role="status">
                <span>{{ t('memories.hide.hidden') }}</span>
                <Button :label="t('memories.hide.undo')" text size="small" :loading="leadItem.undo.pending" @click="undo(leadItem.undo)" />
              </div>
              <MemoryCard
                v-else
                :card="leadItem.card"
                :current="edition.current"
                :today="today"
                :lead="true"
                @hide="hide(leadItem.card, $event)"
                @hide-dates="askDates(leadItem.card, $event)"
                @open-photos="openPhotos"
                @open-all-photos="openAllPhotos"
              />
          </div>

          <ol class="memories-list" :class="{ 'is-grid': useGrid }">
            <li v-for="item in otherItems" :key="item.card.key">
              <div v-if="item.undo" class="memory-hidden-row" role="status">
                <span>{{ t('memories.hide.hidden') }}</span>
                <Button :label="t('memories.hide.undo')" text size="small" :loading="item.undo.pending" @click="undo(item.undo)" />
              </div>
              <MemoryCard
                v-else
                :card="item.card"
                :current="edition.current"
                :today="today"
                :lead="false"
                @hide="hide(item.card, $event)"
                @hide-dates="askDates(item.card, $event)"
                @open-photos="openPhotos"
                @open-all-photos="openAllPhotos"
              />
            </li>
          </ol>

          <nav class="memories-weeks" :aria-label="t('memories.page.title')">
            <Button v-if="edition.historyStart" :label="t('memories.page.previousWeek')" icon="pi pi-arrow-left" text @click="goTo(shiftEdition(edition.editionDate, -1))" />
            <span class="memories-weeks-forward">
              <Button v-if="!edition.current" :label="t('memories.page.nextWeek')" icon="pi pi-arrow-right" icon-pos="right" text @click="goTo(nextIsCurrent ? null : edition.nextEditionDate)" />
              <Button v-if="!edition.current && !nextIsCurrent" :label="t('memories.page.thisWeek')" icon="pi pi-angle-double-right" icon-pos="right" text @click="goTo(null)" />
            </span>
          </nav>
        </template>
      </div>
    </PageContainer>

    <HiddenMemoriesDialog v-model:visible="hiddenVisible" @changed="hiddenChanged = true" />

    <Dialog v-model:visible="datesDialog.visible" modal :header="t('memories.hide.datesTitle')" :style="{ width: 'min(94vw, 26rem)' }">
      <p class="memories-dates-text">{{ t('memories.hide.datesText') }}</p>
      <DatePicker v-model="datesDialog.range" selection-mode="range" inline :manual-input="false" class="memories-dates-picker" />
      <template #footer>
        <Button :label="t('memories.hide.cancel')" text @click="datesDialog.visible = false" />
        <Button :label="t('memories.hide.datesConfirm')" :disabled="!datesRangeComplete" @click="confirmDates" />
      </template>
    </Dialog>

    <Dialog v-model:visible="weekPicker.visible" modal :header="t('memories.page.chooseWeekTitle')" :style="{ width: 'min(94vw, 24rem)' }">
      <p class="memories-dates-text">{{ t('memories.page.chooseWeekText') }}</p>
      <DatePicker
        :model-value="weekPicker.date"
        inline
        :min-date="weekPicker.min"
        :max-date="weekPicker.max"
        class="memories-dates-picker"
        @update:model-value="pickWeek"
      >
        <template #date="{ date }">
          <span :class="{ 'memories-in-week': inShownWeek(date) }">{{ date.day }}</span>
        </template>
      </DatePicker>
    </Dialog>

    <PhotoViewerDialog
      v-model:visible="viewer.visible"
      :photos="viewer.photos"
      :initial-photo-index="viewer.index"
      :allow-show-on-map="false"
      :preloaded-blob-url-resolver="(photoId) => viewer.urls.get(photoId)"
    />
  </AppLayout>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { useToast } from 'primevue/usetoast'
import Button from 'primevue/button'
import DatePicker from 'primevue/datepicker'
import Dialog from 'primevue/dialog'
import ProgressSpinner from 'primevue/progressspinner'
import AppLayout from '@/components/ui/layout/AppLayout.vue'
import PageContainer from '@/components/ui/layout/PageContainer.vue'
import BaseCard from '@/components/ui/base/BaseCard.vue'
import PhotoViewerDialog from '@/components/dialogs/PhotoViewerDialog.vue'
import MemoryCard from '@/components/memories/MemoryCard.vue'
import HiddenMemoriesDialog from '@/components/memories/HiddenMemoriesDialog.vue'
import { useMemoriesStore } from '@/stores/memories'
import { useNotificationsStore } from '@/stores/notifications'
import { useTimezone } from '@/composables/useTimezone'
import { editionOf, firstMemoriesDate, formatCalendarDate, formatDateRange, shiftEdition, todayIn, yearsSpan } from '@/utils/memoryText'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const toast = useToast()
const store = useMemoriesStore()
const notificationsStore = useNotificationsStore()
const timezone = useTimezone()

const hiddenVisible = ref(false)
const hiddenChanged = ref(false)
const showGetWeekly = ref(false)
/** Cards hidden on this page, by key, with what is needed to undo it. */
const undone = ref(new Map())
const viewer = reactive({ visible: false, photos: [], index: 0, urls: new Map() })
const datesDialog = reactive({ visible: false, card: null, range: null })

const edition = computed(() => store.edition)
const today = computed(() => todayIn(timezone.getTimezone()))
/** Whether the week after this one is the current edition: then "Next week" goes there and "This week" is not needed. */
const nextIsCurrent = computed(() => !!edition.value?.nextEditionDate
  && edition.value.nextEditionDate >= editionOf(today.value))
const firstMemories = computed(() => edition.value?.historyStart ? firstMemoriesDate(edition.value.historyStart) : '')
const weekOf = (withYear) => edition.value
  ? t('memories.page.weekOf', {
    date: formatCalendarDate(edition.value.editionDate, locale.value,
      withYear ? { day: 'numeric', month: 'long', year: 'numeric' } : { day: 'numeric', month: 'long' })
  })
  : ''
const isCurrent = computed(() => !edition.value || edition.value.current)
const kicker = computed(() => isCurrent.value && edition.value
  ? `${t('memories.page.title')} · ${weekOf(false)}`
  : t('memories.page.title'))
const heading = computed(() => isCurrent.value ? t('memories.page.headline') : weekOf(true))

const listItems = computed(() => (edition.value?.cards || []).map(card => ({ card, undo: undone.value.get(card.key) })))
const visibleCards = computed(() => listItems.value.filter(item => !item.undo))
/** The first memory is shown large only when it has a story of its own. */
const leadItem = computed(() => listItems.value[0]?.card.lead ? listItems.value[0] : null)
const otherItems = computed(() => leadItem.value ? listItems.value.slice(1) : listItems.value)
/** Two columns only for three to five memories; one or two read better as a list. */
const useGrid = computed(() => listItems.value.length >= 3 && otherItems.value.length >= 2)
const summary = computed(() => {
  const count = visibleCards.value.length
  const years = yearsSpan(visibleCards.value.map(item => item.card), edition.value?.editionDate)
  return count > 0 && years ? t('memories.page.summary', { count, years }, count) : ''
})
const undoable = computed(() => listItems.value.filter(item => item.undo))
const datesRangeComplete = computed(() => Array.isArray(datesDialog.range) && datesDialog.range[0] && datesDialog.range[1])

const requestedEdition = () => (typeof route.query.edition === 'string' ? route.query.edition : null)

const load = async () => {
  undone.value = new Map()
  await store.fetchEdition(requestedEdition())
}

const goTo = (editionDate) => {
  router.push({ path: '/app/memories', query: editionDate ? { edition: editionDate } : {} })
}

const setUndo = (key, value) => {
  const next = new Map(undone.value)
  if (value) next.set(key, value)
  else next.delete(key)
  undone.value = next
}

const hide = async (card, target) => {
  setUndo(card.key, { pending: true, rule: null })
  try {
    const rule = await store.hide(target)
    setUndo(card.key, { pending: false, rule, key: card.key })
  } catch {
    setUndo(card.key, null)
    toast.add({ severity: 'error', summary: t('memories.hide.failed'), life: 5000 })
  }
}

const undo = async (entry) => {
  if (!entry.rule) return
  setUndo(entry.key, { ...entry, pending: true })
  try {
    await store.unhide(entry.rule.id)
    setUndo(entry.key, null)
  } catch {
    setUndo(entry.key, { ...entry, pending: false })
    toast.add({ severity: 'error', summary: t('memories.hiddenList.failed'), life: 5000 })
  }
}

const parseLocal = (iso) => {
  const [year, month, day] = iso.split('-').map(Number)
  return new Date(year, month - 1, day)
}
const toIso = (date) => `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`

const askDates = (card, target) => {
  datesDialog.card = card
  datesDialog.range = [parseLocal(target.dateFrom), parseLocal(target.dateTo)]
  datesDialog.visible = true
}

const confirmDates = () => {
  const [from, to] = datesDialog.range.map(toIso)
  datesDialog.visible = false
  hide(datesDialog.card, {
    kind: 'DATES',
    subjectKey: `dates:${from}/${to}`,
    label: formatDateRange(from, to, locale.value),
    dateFrom: from,
    dateTo: to
  })
}

const weekPicker = reactive({ visible: false, date: null, min: null, max: null })

const openWeekPicker = () => {
  weekPicker.date = parseLocal(edition.value.editionDate)
  weekPicker.min = firstMemories.value ? parseLocal(firstMemories.value) : null
  weekPicker.max = parseLocal(today.value)
  weekPicker.visible = true
}

/** Goes to the week holding the picked day; the current week has no edition in its address. */
const pickWeek = (date) => {
  if (!date) return
  weekPicker.visible = false
  const week = editionOf(toIso(date))
  goTo(week === editionOf(today.value) ? null : week)
}

/** Whether a calendar day is in the week shown, so the picker marks the whole week. */
const inShownWeek = ({ year, month, day }) => {
  if (!edition.value) return false
  const iso = toIso(new Date(year, month, day))
  return iso >= edition.value.editionDate && iso < shiftEdition(edition.value.editionDate, 1)
}

/** Every photo of a memory in the viewer; only loaded when asked for. */
const openAllPhotos = async (window) => {
  try {
    const photos = await store.fetchAllPhotos(window)
    if (photos.length === 0) return
    viewer.photos = photos
    viewer.index = 0
    viewer.urls = new Map()
    viewer.visible = true
  } catch {
    toast.add({ severity: 'error', summary: t('memories.card.photosFailed'), life: 5000 })
  }
}

const openPhotos = ({ photos, index, urls }) => {
  viewer.photos = photos
  viewer.index = index
  viewer.urls = urls
  viewer.visible = true
}

watch(() => route.query.edition, load)
watch(hiddenVisible, (visible) => {
  if (!visible && hiddenChanged.value) {
    hiddenChanged.value = false
    load()
  }
})

onMounted(async () => {
  load()
  try {
    const preferences = await notificationsStore.fetchPreferences()
    showGetWeekly.value = preferences?.memoriesEnabled === false
  } catch {
    showGetWeekly.value = false
  }
})
</script>

<style scoped>
/* One column for the header and every card, so they share an axis. */
.memories {
  display: flex;
  flex-direction: column;
  gap: var(--gp-spacing-lg);
  max-width: 960px;
  margin: 0 auto;
  width: 100%;
}

.memories-header {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  justify-content: space-between;
  gap: var(--gp-spacing-md);
}

.memories-heading {
  min-width: 0;
}

.memories-kicker {
  margin: 0;
  font-size: 0.8rem;
  font-weight: 700;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--gp-primary-text);
}

/* Text buttons aligned with the text above them: no left padding, rather than a negative margin that can push the
   icon past the edge of a narrow screen. */
.memories-choose-week {
  margin-top: 0.15rem;
  padding-left: 0;
}

:deep(.memories-in-week) {
  display: grid;
  place-items: center;
  width: 100%;
  height: 100%;
  border-radius: 6px;
  background: var(--gp-primary-soft);
  color: var(--gp-primary-text);
  font-weight: 700;
}

.memories-heading h1 {
  margin: 0.2rem 0 0;
  font-size: 1.9rem;
  line-height: 1.15;
  color: var(--gp-text-primary);
}

.memories-summary {
  margin: 0.35rem 0 0;
  color: var(--gp-text-secondary);
}

.memories-header-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--gp-spacing-sm);
}

.memories-get-weekly {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  font-size: 0.875rem;
  color: var(--gp-primary);
  text-decoration: none;
}

.memories-get-weekly:hover {
  text-decoration: underline;
}

.memories-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--gp-spacing-sm);
  text-align: center;
  padding: var(--gp-spacing-xl) var(--gp-spacing-lg);
  color: var(--gp-text-secondary);
}

.memories-state h2 {
  margin: 0;
  font-size: 1.15rem;
  color: var(--gp-text-primary);
}

.memories-state p {
  margin: 0;
  max-width: 32rem;
}

.memories-state-icon {
  font-size: 2rem;
  color: var(--gp-primary);
}

.memories-state-links {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: var(--gp-spacing-lg);
  margin-top: var(--gp-spacing-xs);
}

.memories-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--gp-spacing-lg);
}

.memories-list:empty {
  display: none;
}

.memories-list.is-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 22rem), 1fr));
  align-items: stretch;
}

.memories-list.is-grid > li {
  display: flex;
}

.memories-list.is-grid > li > * {
  flex: 1;
}

.memory-hidden-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--gp-spacing-md);
  padding: var(--gp-spacing-sm) var(--gp-spacing-md);
  border: 1px dashed var(--gp-border);
  border-radius: 12px;
  color: var(--gp-text-secondary);
}

@media (max-width: 640px) {
  .memories-heading h1 {
    font-size: 1.5rem;
  }
}

.memories-weeks-forward {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: var(--gp-spacing-sm);
  margin-left: auto;
}

.memories-weeks {
  display: flex;
  justify-content: space-between;
  gap: var(--gp-spacing-md);
}

.memories-dates-text {
  margin: 0 0 var(--gp-spacing-md);
  color: var(--gp-text-secondary);
}

.memories-dates-picker {
  width: 100%;
}
</style>
