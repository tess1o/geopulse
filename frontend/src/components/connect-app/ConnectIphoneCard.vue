<template>
  <Card class="connect-iphone-card">
    <template #content>
      <div class="connect-iphone">
        <i class="pi pi-mobile" aria-hidden="true"></i>
        <div class="connect-iphone-text">
          <h2>{{ t('connectApp.card.title') }}</h2>
          <p v-if="demoReadOnly">{{ t('connectApp.demoDisabled') }}</p>
          <template v-else-if="connected">
            <p class="connection" :class="`connection--${connection.state}`" data-testid="iphone-status">
              <i :class="connection.state === 'silent' ? 'pi pi-exclamation-triangle' : 'pi pi-check-circle'" aria-hidden="true"></i>
              {{ statusText }}
            </p>
            <router-link :to="tokensRoute">{{ t('connectApp.card.manage') }}</router-link>
          </template>
          <p v-else-if="connection">{{ t('connectApp.card.description') }}</p>
        </div>
        <Button
          :label="connected ? t('connectApp.card.another') : t('connectApp.card.button')"
          :disabled="demoReadOnly"
          :outlined="connected"
          :size="connected ? 'small' : undefined"
          data-testid="connect-iphone"
          @click="visible = true"
        />
      </div>
      <ConnectIphoneDialog v-if="!demoReadOnly" v-model:visible="visible" />
    </template>
  </Card>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { storeToRefs } from 'pinia'
import Button from 'primevue/button'
import Card from 'primevue/card'
import ConnectIphoneDialog from './ConnectIphoneDialog.vue'
import { describeIphoneConnection } from './iphoneConnection'
import { useTimezone } from '@/composables/useTimezone'
import { useAuthStore } from '@/stores/auth'

const { t } = useI18n()
const timezone = useTimezone()
const authStore = useAuthStore()
const { demoReadOnly } = storeToRefs(authStore)
const visible = ref(false)
// Null until the tokens are loaded, so a connected phone doesn't see the invitation first.
const connection = ref(null)
const connected = computed(() => !!connection.value && connection.value.state !== 'none')
const tokensRoute = { path: '/app/profile', query: { tab: 'security', setting: 'api-tokens-heading' } }

const statusText = computed(() => {
  const { state, phones, lastContactAt } = connection.value
  if (state === 'waiting') return t('connectApp.card.waiting')
  const time = timezone.timeAgo(lastContactAt)
  if (state === 'silent') return t('connectApp.card.silent', { time })
  return phones > 1 ? t('connectApp.card.connectedMany', { count: phones, time }) : t('connectApp.card.connected', { time })
})

const refresh = async () => {
  if (demoReadOnly.value) return
  try {
    connection.value = describeIphoneConnection(await authStore.listApiTokens('gps:ingest'))
  } catch (error) {
    // The card still connects a phone; what was known before stays.
    console.warn('Failed to load the iPhone connection', error)
    connection.value ||= describeIphoneConnection([])
  }
}

// The app makes its token right after the dialog's last step, and in the phone's own browser while this page is hidden.
watch(visible, (open) => { if (!open) refresh() })
const refreshWhenShown = () => { if (document.visibilityState === 'visible') refresh() }

onMounted(() => {
  refresh()
  document.addEventListener('visibilitychange', refreshWhenShown)
})
onBeforeUnmount(() => document.removeEventListener('visibilitychange', refreshWhenShown))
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

.connect-iphone-text a {
  display: inline-block;
  margin-top: 0.25rem;
  color: var(--gp-primary);
  font-size: 0.9rem;
}

.connect-iphone-text .connection--active,
.connect-iphone-text .connection--waiting {
  color: var(--gp-success-text);
}

.connect-iphone-text .connection--silent {
  color: var(--gp-warning-text);
}
</style>
