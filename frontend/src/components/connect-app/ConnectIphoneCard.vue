<template>
  <Card class="connect-iphone-card">
    <template #content>
      <div class="connect-iphone">
        <i class="pi pi-mobile" aria-hidden="true"></i>
        <div class="connect-iphone-text">
          <h2>{{ t('connectApp.card.title') }}</h2>
          <p>{{ demoReadOnly ? t('connectApp.demoDisabled') : t('connectApp.card.description') }}</p>
        </div>
        <Button
          :label="t('connectApp.card.button')"
          :disabled="demoReadOnly"
          data-testid="connect-iphone"
          @click="visible = true"
        />
      </div>
      <ConnectIphoneDialog v-if="!demoReadOnly" v-model:visible="visible" />
    </template>
  </Card>
</template>

<script setup>
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { storeToRefs } from 'pinia'
import Button from 'primevue/button'
import Card from 'primevue/card'
import ConnectIphoneDialog from './ConnectIphoneDialog.vue'
import { useAuthStore } from '@/stores/auth'

const { t } = useI18n()
const { demoReadOnly } = storeToRefs(useAuthStore())
const visible = ref(false)
</script>

<style scoped>
.connect-iphone-card {
  margin-bottom: 1.5rem;
}

.connect-iphone {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 1rem;
}

.connect-iphone > .pi {
  font-size: 1.75rem;
  color: var(--gp-primary);
}

.connect-iphone-text {
  flex: 1 1 16rem;
}

.connect-iphone-text h2 {
  margin: 0 0 0.25rem;
  font-size: 1.1rem;
  font-weight: 600;
  color: var(--gp-text-primary);
}

.connect-iphone-text p {
  margin: 0;
  color: var(--gp-text-secondary);
  line-height: 1.4;
}
</style>
