<template>
  <section class="settings-group" aria-labelledby="connect-iphone-heading">
    <div class="settings-group-header has-action">
      <div>
        <h3 id="connect-iphone-heading">{{ t('connectApp.card.title') }}</h3>
        <p>{{ readOnly ? t('connectApp.demoDisabled') : t('connectApp.card.description') }}</p>
      </div>
      <div>
        <Button
          :label="t('connectApp.card.button')"
          icon="pi pi-mobile"
          size="small"
          :disabled="readOnly"
          data-testid="connect-iphone"
          @click="visible = true"
        />
      </div>
    </div>
    <ConnectIphoneDialog v-if="!readOnly" v-model:visible="visible" />
  </section>
</template>

<script setup>
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'
import ConnectIphoneDialog from './ConnectIphoneDialog.vue'

defineProps({
  readOnly: { type: Boolean, default: false }
})

const { t } = useI18n()
const visible = ref(false)
</script>
