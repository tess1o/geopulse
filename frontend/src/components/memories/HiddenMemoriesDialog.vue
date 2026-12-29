<template>
  <Dialog
    :visible="visible"
    modal
    :header="t('memories.hiddenList.title')"
    :style="{ width: 'min(94vw, 32rem)' }"
    @update:visible="emit('update:visible', $event)"
  >
    <p class="hidden-description">{{ t('memories.hiddenList.description') }}</p>
    <div v-if="store.hiddenLoading" class="hidden-loading"><ProgressSpinner style="width: 2rem; height: 2rem" /></div>
    <p v-else-if="store.hidden.length === 0" class="hidden-empty">{{ t('memories.hiddenList.empty') }}</p>
    <ul v-else class="hidden-list">
      <li v-for="rule in store.hidden" :key="rule.id" class="hidden-rule">
        <span class="hidden-rule-text">
          <small>{{ t(`memories.hiddenList.kinds.${rule.kind}`) }}</small>
          <span>{{ rule.label }}</span>
        </span>
        <Button :label="t('memories.hiddenList.unhide')" size="small" outlined :loading="removing === rule.id" @click="unhide(rule)" />
      </li>
    </ul>
    <template #footer>
      <Button :label="t('memories.hiddenList.close')" text @click="emit('update:visible', false)" />
    </template>
  </Dialog>
</template>

<script setup>
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useToast } from 'primevue/usetoast'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import ProgressSpinner from 'primevue/progressspinner'
import { useMemoriesStore } from '@/stores/memories'

const props = defineProps({ visible: { type: Boolean, default: false } })
const emit = defineEmits(['update:visible', 'changed'])
const { t } = useI18n()
const toast = useToast()
const store = useMemoriesStore()
const removing = ref(null)

watch(() => props.visible, (visible) => {
  if (visible) {
    store.fetchHidden().catch(() => {})
  }
}, { immediate: true })

const unhide = async (rule) => {
  removing.value = rule.id
  try {
    await store.unhide(rule.id)
    emit('changed')
  } catch {
    toast.add({ severity: 'error', summary: t('memories.hiddenList.failed'), life: 5000 })
  } finally {
    removing.value = null
  }
}
</script>

<style scoped>
.hidden-description {
  margin: 0 0 var(--gp-spacing-md);
  color: var(--gp-text-secondary);
}

.hidden-loading {
  display: flex;
  justify-content: center;
  padding: var(--gp-spacing-lg);
}

.hidden-empty {
  color: var(--gp-text-muted);
}

.hidden-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--gp-spacing-sm);
}

.hidden-rule {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--gp-spacing-md);
  padding: var(--gp-spacing-sm) 0;
  border-bottom: 1px solid var(--gp-border);
}

.hidden-rule-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.hidden-rule-text small {
  color: var(--gp-text-muted);
  text-transform: uppercase;
  font-size: 0.7rem;
  letter-spacing: 0.03em;
}

.hidden-rule-text span {
  overflow-wrap: anywhere;
}
</style>
