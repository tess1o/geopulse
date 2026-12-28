<template>
  <AppHandoffPage :title="t('connectApp.landing.title')">
    <p>{{ t('connectApp.landing.description', { server }) }}</p>
    <Button as="a" :label="t('connectApp.openApp')" :href="appConnectUrl(server, code)" data-testid="open-app" />
    <p v-if="!isIphone()">{{ t('connectApp.landing.notIphone') }}</p>
    <small>
      {{ t('connectApp.notInstalled') }}
      <a :href="IOS_APP_DOCS_URL" target="_blank" rel="noopener noreferrer">{{ t('connectApp.installGuide') }}</a>
      {{ t('connectApp.landing.afterInstall') }}
    </small>
  </AppHandoffPage>
</template>

<script setup>
/** What the QR code opens: starts the app with the one-time code, or explains how to get the app. Needs no sign-in. */
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from 'primevue/button'
import AppHandoffPage from '@/components/connect-app/AppHandoffPage.vue'
import { IOS_APP_DOCS_URL, appConnectUrl, codeFromFragment, isIphone } from '@/utils/iosAppLink'

const { t } = useI18n()
const server = window.location.origin + window.location.pathname.replace(/\/connect-ios\/?$/, '')
const code = ref(null)

// The code stays in this page only, not in the address bar or the browser's history.
const takeCode = () => {
  if (!window.location.hash) return
  code.value = codeFromFragment(window.location.hash)
  window.history.replaceState(window.history.state, '', window.location.pathname)
}

takeCode()
// Scanning a new QR code while this page is open changes only the fragment: the browser doesn't load the page again.
onMounted(() => window.addEventListener('hashchange', takeCode))
onBeforeUnmount(() => window.removeEventListener('hashchange', takeCode))
</script>
