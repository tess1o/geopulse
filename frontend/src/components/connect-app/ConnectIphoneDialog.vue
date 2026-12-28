<template>
  <Dialog
    :visible="visible"
    :header="t('connectApp.dialog.title')"
    modal
    :style="{ width: '480px' }"
    :breakpoints="{ '560px': 'calc(100vw - 2rem)' }"
    @update:visible="emit('update:visible', $event)"
  >
    <!-- In the phone's own browser there is nothing to scan: the app signs in through this browser. -->
    <div v-if="onPhone" class="connect-body" data-testid="connect-on-phone">
      <p>{{ t('connectApp.phone.description') }}</p>
      <Button
        as="a"
        class="open-app"
        :label="t('connectApp.openApp')"
        :href="appConnectUrl(browserAddress)"
        data-testid="open-app"
      />
      <small class="hint">
        {{ t('connectApp.notInstalled') }}
        <a :href="IOS_APP_DOCS_URL" target="_blank" rel="noopener noreferrer">{{ t('connectApp.installGuide') }}</a>
      </small>
    </div>

    <div v-else class="connect-body">
      <template v-if="status === 'WAITING'">
        <p>
          {{ t('connectApp.scan.description') }}
          <a :href="IOS_APP_DOCS_URL" target="_blank" rel="noopener noreferrer">{{ t('connectApp.installGuide') }}</a>
        </p>
        <div class="qr-holder">
          <QrCode v-if="link" :text="link" :label="t('connectApp.scan.qrLabel')" data-testid="connect-qr" />
          <p v-else class="hint">{{ t('connectApp.scan.enterAddress') }}</p>
        </div>
        <div class="field">
          <label for="connect-address">{{ t('connectApp.scan.addressLabel') }}</label>
          <InputText id="connect-address" v-model="typedAddress" type="url" autocomplete="off" fluid :invalid="!address" />
          <small v-if="!address" class="error-message" role="alert">{{ t('connectApp.scan.addressInvalid') }}</small>
          <small v-else class="hint">{{ t('connectApp.scan.addressHint') }}</small>
        </div>
        <Message v-if="address && isLoopbackAddress(address)" severity="warn" :closable="false" data-testid="loopback-warning">
          {{ t('connectApp.scan.loopback') }}
        </Message>
        <Message v-else-if="address && isUnencryptedAddress(address)" severity="warn" :closable="false" data-testid="http-warning">
          {{ t('connectApp.scan.unencrypted') }}
        </Message>
        <div class="actions">
          <Button :label="t('connectApp.scan.copyLink')" icon="pi pi-copy" outlined :disabled="!link" @click="copyLink" />
        </div>
      </template>

      <template v-else-if="status === 'CLAIMED'">
        <p>{{ t('connectApp.confirm.question') }}</p>
        <div class="number" data-testid="confirmation-number">{{ groupedNumber }}</div>
        <small class="hint">{{ t('connectApp.confirm.hint') }}</small>
        <div class="actions">
          <Button :label="t('connectApp.confirm.deny')" severity="secondary" outlined :disabled="busy" data-testid="deny" @click="deny" />
          <Button :label="t('connectApp.confirm.allow')" :loading="busy" data-testid="allow" @click="allow" />
        </div>
      </template>

      <div v-else-if="status === 'APPROVED'" class="result" role="status">
        <i class="pi pi-spin pi-spinner" aria-hidden="true"></i>
        <p>{{ t('connectApp.approved') }}</p>
      </div>

      <div v-else-if="status === 'COMPLETED'" class="result" role="status" data-testid="connected">
        <i class="pi pi-check-circle success" aria-hidden="true"></i>
        <p>{{ t('connectApp.completed', { email: authStore.userEmail }) }}</p>
        <Button :label="t('connectApp.done')" @click="emit('update:visible', false)" />
      </div>

      <div v-else-if="status" class="result" role="status">
        <p>{{ status === 'CANCELLED' ? t('connectApp.denied') : t('connectApp.expired') }}</p>
        <Button :label="t('connectApp.newCode')" icon="pi pi-refresh" data-testid="new-code" @click="begin" />
      </div>

      <div v-else-if="busy" class="result">
        <i class="pi pi-spin pi-spinner" aria-hidden="true"></i>
      </div>

      <p v-if="error" class="error-message" role="alert">{{ formatApiErrorDetail(error, t('connectApp.failed')) }}</p>
      <Button v-if="error && !status" :label="t('connectApp.tryAgain')" outlined @click="begin" />
    </div>
  </Dialog>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useToast } from 'primevue/usetoast'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import InputText from 'primevue/inputtext'
import Message from 'primevue/message'
import QrCode from './QrCode.vue'
import { useAppConnection } from '@/composables/useAppConnection'
import { useAuthStore } from '@/stores/auth'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'
import { copyToClipboard } from '@/utils/clipboardUtils'
import {
  IOS_APP_DOCS_URL, appConnectUrl, connectPageUrl, isIphone, isLoopbackAddress, isUnencryptedAddress, normalizeServerAddress
} from '@/utils/iosAppLink'

const props = defineProps({
  visible: { type: Boolean, default: false }
})
const emit = defineEmits(['update:visible'])

const { t } = useI18n()
const toast = useToast()
const authStore = useAuthStore()
const { code, publicBaseUrl, status, confirmationNumber, busy, error, start, allow, deny, close } = useAppConnection()

const onPhone = isIphone()
const browserAddress = window.location.origin
const typedAddress = ref('')
const address = computed(() => normalizeServerAddress(typedAddress.value))
const link = computed(() => (address.value && code.value ? connectPageUrl(address.value, code.value) : null))
const groupedNumber = computed(() => (confirmationNumber.value || '').replace(/^(\d{3})(\d{3})$/, '$1 $2'))

const begin = async () => {
  await start()
  // An address the user typed stays for the next code.
  if (!typedAddress.value) typedAddress.value = publicBaseUrl.value || browserAddress
}

watch(() => props.visible, (visible) => {
  if (onPhone) return
  if (visible) {
    typedAddress.value = ''
    begin()
  } else {
    close()
  }
}, { immediate: true })

const copyLink = async () => {
  const copied = await copyToClipboard(link.value)
  toast.add({
    severity: copied ? 'success' : 'error',
    summary: copied ? t('connectApp.scan.linkCopied') : t('connectApp.scan.copyFailed'),
    life: 3000
  })
}
</script>

<style scoped>
.connect-body,
.field {
  display: flex;
  flex-direction: column;
  gap: 1rem;
}

.field {
  gap: 0.35rem;
}

.connect-body p {
  margin: 0;
  line-height: 1.5;
}

.connect-body a:not(.p-button) {
  color: var(--gp-primary);
  font-weight: 600;
  text-decoration: underline;
  text-underline-offset: .18em;
}

.open-app {
  justify-content: center;
  text-decoration: none;
}

.qr-holder {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 15rem;
}

.number {
  text-align: center;
  font-size: 2.5rem;
  font-weight: 700;
  letter-spacing: 0.08em;
  font-variant-numeric: tabular-nums;
  color: var(--gp-text-primary);
}

.actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 0.5rem;
}

.result {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 1rem;
  padding: 1rem 0;
  text-align: center;
}

.result .pi {
  font-size: 2.5rem;
}

.success {
  color: var(--gp-success);
}

.hint {
  color: var(--gp-text-secondary);
}

.error-message {
  color: var(--gp-danger);
}
</style>
