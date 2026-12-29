<template>
  <template v-if="available">
    <Button type="button" icon="pi pi-search" :label="t('nav.items.search')" :aria-label="t('nav.items.search')"
      outlined class="gp-global-search" @click="open = true" />
    <!-- The field is the dialog's header, so the dialog has none of its own. -->
    <Dialog v-model:visible="open" modal position="top" :show-header="false" :aria-label="t('nav.items.search')" :aria-labelledby="null"
      :draggable="false" dismissable-mask :content-style="{ padding: 0, borderRadius: 'inherit' }"
      :style="{ width: '37.5rem', maxWidth: 'calc(100vw - 2rem)', marginTop: 'clamp(0.5rem, 100vw - 48rem, min(10vh, 6rem))' }">
      <LocationSearchBar v-if="open" inline autofocus @select="open = false">
        <template #end>
          <button type="button" class="gp-global-search-close" :aria-label="t('common.close')" @click="open = false">
            <i class="pi pi-times" aria-hidden="true" />
          </button>
        </template>
      </LocationSearchBar>
    </Dialog>
  </template>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import LocationSearchBar from './LocationSearchBar.vue'
import { useAuthStore } from '@/stores/auth'

// The global search on every signed-in page. The search page has its own query field, so it is hidden there.
const { t } = useI18n()
const route = useRoute()
const auth = useAuthStore()
const open = ref(false)
const available = computed(() => auth.isAuthenticated && route.path !== '/app/search')

// Back/forward or a link elsewhere leaves the page the dialog was opened on.
watch(() => route.fullPath, () => {
  open.value = false
})
</script>

<style scoped>
.gp-global-search {
  flex-shrink: 0;
}

.gp-global-search-close {
  position: absolute;
  top: 0.375rem;
  right: 0.5rem;
  display: grid;
  place-items: center;
  width: 2.75rem;
  height: 2.75rem;
  padding: 0;
  border: 0;
  border-radius: var(--gp-radius-medium);
  background: transparent;
  color: var(--gp-text-secondary);
  cursor: pointer;
}

.gp-global-search-close:hover { background: var(--gp-surface-hover); }
.gp-global-search-close:focus-visible { outline: 2px solid var(--gp-primary); outline-offset: -2px; }

/* Icon only where the navbar is tight. */
@media (max-width: 971px), (max-height: 520px) and (pointer: coarse) {
  .gp-global-search {
    width: 2.25rem;
    height: 2.25rem;
    padding: 0;
  }

  .gp-global-search :deep(.p-button-label) {
    display: none;
  }
}

/* Phones: a full touch target, as the other navbar icons. */
@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .gp-global-search {
    width: 44px;
    height: 44px;
    flex: 0 0 44px;
  }
}
</style>
