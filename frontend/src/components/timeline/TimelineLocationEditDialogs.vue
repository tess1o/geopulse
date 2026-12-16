<template>
  <EditFavoriteDialog
    v-if="selectedFavorite"
    :visible="favoriteVisible"
    :header="t('timeline.locationEdit.editFavoriteHeader')"
    :favorite-location="selectedFavorite"
    :visit="renameVisit"
    @edit-favorite="$emit('save-favorite', $event)"
    @open-history="openHistory"
    @close="$emit('close-favorite')"
  />

  <FavoriteHistoryDialog
    :visible="historyVisible"
    :history-id="historyTarget?.historyId"
    :focus-version-id="historyTarget?.id"
    :initial-action="historyTarget?.action || null"
    @edit="editVersion"
    @changed="$emit('history-changed', $event)"
    @close="historyVisible = false"
  />

  <GeocodingEditDialog
    :visible="geocodingVisible"
    :geocoding-result="editGeocodingData"
    @save="$emit('save-geocoding', $event)"
    @close="$emit('close-geocoding')"
  />

  <TimelineRegenerationModal
    :visible="regenerationVisible"
    :type="regenerationType"
    :job-id="currentJobId"
    :job-progress="jobProgress"
    @update:visible="$emit('update:regenerationVisible', $event)"
  />
</template>

<script setup>
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import EditFavoriteDialog from '@/components/dialogs/EditFavoriteDialog.vue'
import FavoriteHistoryDialog from '@/components/favorites/FavoriteHistoryDialog.vue'
import GeocodingEditDialog from '@/components/dialogs/GeocodingEditDialog.vue'
import TimelineRegenerationModal from '@/components/dialogs/TimelineRegenerationModal.vue'

const { t } = useI18n()

// The history of the stay's place, opened from the favorite editor on the stay's version
const historyVisible = ref(false)
const historyTarget = ref(null)

const openHistory = (favorite, action = null) => {
  historyTarget.value = { historyId: favorite.historyId, id: favorite.id, action }
  emit('close-favorite')
  historyVisible.value = true
}

defineExpose({ openHistory })

const editVersion = (version) => {
  historyVisible.value = false
  emit('edit-favorite-version', version)
}

defineProps({
  /** The stay the favorite editor was opened from, { start, end }: offers to rename only that visit. */
  renameVisit: {
    type: Object,
    default: null
  },
  favoriteVisible: {
    type: Boolean,
    default: false
  },
  selectedFavorite: {
    type: Object,
    default: null
  },
  geocodingVisible: {
    type: Boolean,
    default: false
  },
  editGeocodingData: {
    type: Object,
    default: null
  },
  regenerationVisible: {
    type: Boolean,
    default: false
  },
  regenerationType: {
    type: String,
    default: 'general'
  },
  currentJobId: {
    type: String,
    default: null
  },
  jobProgress: {
    type: Object,
    default: null
  }
})

const emit = defineEmits([
  'save-favorite',
  'close-favorite',
  'save-geocoding',
  'close-geocoding',
  'update:regenerationVisible',
  'edit-favorite-version',
  'history-changed'
])
</script>
