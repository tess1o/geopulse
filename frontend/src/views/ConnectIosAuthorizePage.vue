<template>
  <AppHandoffPage :title="t('connectApp.authorize.title')">
    <p v-if="!authorization">{{ t('connectApp.authorize.notFromApp') }}</p>
    <p v-else-if="demoReadOnly">{{ t('connectApp.demoDisabled') }}</p>
    <template v-else>
      <p>{{ t('connectApp.authorize.description', { server: host, email: userEmail }) }}</p>
      <p v-if="failure" class="error-message" role="alert">{{ failure }}</p>
      <Button :label="t('connectApp.authorize.connect')" :loading="busy" data-testid="authorize" @click="connect" />
    </template>
    <Button
      v-if="authorization"
      :label="t('connectApp.authorize.cancel')"
      severity="secondary"
      text
      :disabled="busy"
      data-testid="cancel"
      @click="cancel"
    />
  </AppHandoffPage>
</template>

<script setup>
/**
 * Consent page the app opens in its sign-in window, in the browser session the user already has. Its code goes back to
 * that app only, and works only with the secret behind the challenge it sent.
 */
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { storeToRefs } from 'pinia'
import Button from 'primevue/button'
import AppHandoffPage from '@/components/connect-app/AppHandoffPage.vue'
import { useAuthStore } from '@/stores/auth'
import apiService from '@/utils/apiService'
import { formatApiErrorDetail } from '@/utils/apiErrorDetail'
import { appCallbackUrl, authorizationFromQuery } from '@/utils/iosAppLink'

const { t } = useI18n()
const { userEmail, demoReadOnly } = storeToRefs(useAuthStore())
const authorization = authorizationFromQuery(useRoute().query)
const host = window.location.host
const busy = ref(false)
const failure = ref('')

const connect = async () => {
  busy.value = true
  failure.value = ''
  try {
    const { code } = await apiService.post('/auth/app-connections/authorizations',
      { codeChallenge: authorization.codeChallenge }, { redirectOnServerError: false })
    window.location.assign(appCallbackUrl({ code, state: authorization.state }))
  } catch (error) {
    failure.value = formatApiErrorDetail(error, t('connectApp.failed'))
  } finally {
    busy.value = false
  }
}

const cancel = () => {
  window.location.assign(appCallbackUrl({ error: 'access_denied', state: authorization.state }))
}
</script>

<style scoped>
.error-message {
  color: var(--gp-danger);
}
</style>
