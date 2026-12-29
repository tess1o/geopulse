<template>
  <div ref="root" class="memory-photos" :class="{ 'is-empty': state === 'done' && photos.length === 0 }">
    <div v-if="state === 'loading' || state === 'idle'" class="memory-photos-row" aria-hidden="true">
      <span v-for="index in placeholders" :key="index" class="memory-photo memory-photo-placeholder" />
    </div>
    <div v-else-if="state === 'failed'" class="memory-photos-failed">
      <span>{{ t('memories.card.photosFailed') }}</span>
      <Button :label="t('memories.card.retryPhotos')" icon="pi pi-refresh" text size="small" @click="load" />
    </div>
    <template v-else-if="photos.length > 0">
      <div class="memory-photos-row" :class="{ 'is-collage': collage }" :data-count="photos.length">
        <button
          v-for="(photo, index) in photos"
          :key="photo.id"
          type="button"
          class="memory-photo"
          :aria-label="t('memories.card.photoAlt', { headline })"
          @click="emit('open', { photos, index, urls })"
        >
          <img v-if="urls.get(photo.id)" :src="urls.get(photo.id)" alt="" loading="lazy" />
        </button>
      </div>
      <Button
        :label="seeAllLabel"
        icon="pi pi-images"
        text
        size="small"
        class="memory-photos-all"
        @click="emit('open-all', window)"
      />
    </template>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'
import { photoLimiter, useMemoriesStore } from '@/stores/memories'
import { imageService } from '@/utils/imageService'

/** Each card gives its photos this long once it comes into view; after that it offers a retry. */
const DEADLINE_MS = 6000

const props = defineProps({
  window: { type: Object, required: true },
  headline: { type: String, default: '' },
  /** How many photos to show: 3 on a card, up to 6 on the lead. */
  limit: { type: Number, default: 3 }
})
const emit = defineEmits(['open', 'open-all'])
const { t } = useI18n()
const store = useMemoriesStore()

const root = ref(null)
const state = ref('idle')
const photos = ref([])
const urls = ref(new Map())
const found = ref(0)
const complete = ref(true)
let observer = null
let attempt = 0
let disposed = false

const placeholders = computed(() => Math.min(props.limit, 3))
/** One large photo and smaller ones beside it, once there are enough photos for it. */
const collage = computed(() => props.limit > 3 && photos.value.length >= 4)
const seeAllLabel = computed(() => complete.value
  ? t('memories.card.seeAllPhotos', { count: found.value }, found.value)
  : t('memories.card.seeManyPhotos', { count: found.value }))

const withDeadline = (promise) => new Promise((resolve, reject) => {
  const timer = setTimeout(() => reject(new Error('deadline')), DEADLINE_MS)
  promise.then(value => { clearTimeout(timer); resolve(value) }, error => { clearTimeout(timer); reject(error) })
})

const revoke = () => {
  urls.value.forEach(url => imageService.revokeBlobUrl(url))
  urls.value = new Map()
}

const load = async () => {
  const current = ++attempt
  state.value = 'loading'
  revoke()
  try {
    const result = await withDeadline((async () => {
      const preview = await store.fetchPhotos(props.window, props.limit)
      const list = preview.photos.slice(0, props.limit)
      const loaded = await Promise.all(list.map(photo => photoLimiter(() =>
        imageService.loadAuthenticatedImage(photo.thumbnailUrl)).then(url => [photo.id, url], () => [photo.id, null])))
      return { preview, list, loaded }
    })())
    if (disposed || current !== attempt) {
      result.loaded.forEach(([, url]) => imageService.revokeBlobUrl(url))
      return
    }
    urls.value = new Map(result.loaded.filter(([, url]) => url))
    photos.value = result.list.filter(photo => urls.value.has(photo.id))
    found.value = Math.max(result.preview.found, photos.value.length)
    complete.value = result.preview.complete
    state.value = 'done'
  } catch {
    if (!disposed && current === attempt) {
      state.value = 'failed'
    }
  }
}

onMounted(() => {
  if (typeof IntersectionObserver === 'undefined') {
    load()
    return
  }
  observer = new IntersectionObserver((entries) => {
    if (entries.some(entry => entry.isIntersecting)) {
      observer.disconnect()
      observer = null
      load()
    }
  }, { rootMargin: '200px' })
  observer.observe(root.value)
})

onBeforeUnmount(() => {
  disposed = true
  observer?.disconnect()
  revoke()
})
</script>

<style scoped>
.memory-photos {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
}

.memory-photos.is-empty {
  display: none;
}

.memory-photos-row {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--gp-spacing-sm);
}

/* The first photo large, the others beside and under it. The collage has a shape of its own and every image
   fills its cell, so a photo's own size never stretches a row. */
.memory-photos-row.is-collage {
  aspect-ratio: 4 / 3;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  grid-template-rows: repeat(3, minmax(0, 1fr));
}

.memory-photos-row.is-collage .memory-photo {
  aspect-ratio: auto;
}

.is-collage .memory-photo:nth-child(1) { grid-column: 1 / 5; grid-row: 1 / 3; }
.is-collage .memory-photo:nth-child(2) { grid-column: 5 / 7; grid-row: 1; }
.is-collage .memory-photo:nth-child(3) { grid-column: 5 / 7; grid-row: 2; }
.is-collage[data-count='6'] .memory-photo:nth-child(4) { grid-column: 1 / 3; grid-row: 3; }
.is-collage[data-count='6'] .memory-photo:nth-child(5) { grid-column: 3 / 5; grid-row: 3; }
.is-collage[data-count='6'] .memory-photo:nth-child(6) { grid-column: 5 / 7; grid-row: 3; }
.is-collage[data-count='5'] .memory-photo:nth-child(4) { grid-column: 1 / 4; grid-row: 3; }
.is-collage[data-count='5'] .memory-photo:nth-child(5) { grid-column: 4 / 7; grid-row: 3; }

/* Four photos: an even two by two. */
.memory-photos-row.is-collage[data-count='4'] {
  grid-template-rows: repeat(2, minmax(0, 1fr));
}

.is-collage[data-count='4'] .memory-photo:nth-child(1) { grid-column: 1 / 4; grid-row: 1; }
.is-collage[data-count='4'] .memory-photo:nth-child(2) { grid-column: 4 / 7; grid-row: 1; }
.is-collage[data-count='4'] .memory-photo:nth-child(3) { grid-column: 1 / 4; grid-row: 2; }
.is-collage[data-count='4'] .memory-photo:nth-child(4) { grid-column: 4 / 7; grid-row: 2; }

.memory-photo {
  position: relative;
  aspect-ratio: 4 / 3;
  border: 0;
  padding: 0;
  border-radius: 10px;
  overflow: hidden;
  background: var(--gp-surface-ground);
  cursor: pointer;
}

.memory-photo:focus-visible {
  outline: 2px solid var(--gp-primary);
  outline-offset: 2px;
}

.memory-photo img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.memory-photo-placeholder {
  cursor: default;
  animation: memory-pulse 1.4s ease-in-out infinite;
}

.memory-photos-all {
  align-self: flex-start;
  padding-left: 0;
}

.memory-photos-failed {
  display: flex;
  align-items: center;
  gap: var(--gp-spacing-sm);
  color: var(--gp-text-secondary);
  font-size: 0.875rem;
}

@keyframes memory-pulse {
  50% { opacity: 0.55; }
}

@media (max-width: 640px) {
  .memory-photos-row,
  .memory-photos-row.is-collage {
    display: flex;
    overflow-x: auto;
    scroll-snap-type: x mandatory;
  }

  .memory-photos-row.is-collage {
    aspect-ratio: auto;
  }

  .memory-photo,
  .is-collage .memory-photo:nth-child(n) {
    flex: 0 0 72%;
    aspect-ratio: 4 / 3;
    grid-column: auto;
    grid-row: auto;
    scroll-snap-align: start;
  }
}

@media (prefers-reduced-motion: reduce) {
  .memory-photo-placeholder { animation: none; }
}
</style>
