<template>
  <section class="settings-group" aria-labelledby="delete-account-heading">
    <div class="settings-group-header">
      <h3 id="delete-account-heading">{{ t('profile.security.deleteAccount.heading') }}</h3>
      <p>{{ t('profile.security.deleteAccount.description') }}</p>
    </div>
    <div>
      <Button
        data-testid="delete-account"
        :label="t('profile.security.deleteAccount.button')"
        icon="pi pi-trash"
        severity="danger"
        outlined
        :disabled="readOnly"
        @click="open"
      />
    </div>

    <Dialog
      v-model:visible="visible"
      :header="t('profile.security.deleteAccount.dialogTitle')"
      modal
      :closable="!deleting"
      :close-on-escape="!deleting"
      :style="{ width: '480px' }"
      :breakpoints="{ '560px': 'calc(100vw - 2rem)' }"
    >
      <form class="delete-account-form" @submit.prevent="submit">
        <p>{{ t('profile.security.deleteAccount.warning') }}</p>
        <div class="confirm-field">
          <template v-if="hasPassword">
            <label for="deleteAccountPassword">{{ t('profile.security.deleteAccount.passwordLabel') }}</label>
            <Password
              v-model="confirmation"
              input-id="deleteAccountPassword"
              :feedback="false"
              toggle-mask
              fluid
              :disabled="deleting"
              :invalid="!!failure"
              :input-props="{ autocomplete: 'current-password' }"
            />
          </template>
          <template v-else>
            <label for="deleteAccountEmail">{{ t('profile.security.deleteAccount.emailLabel', { email: authStore.userEmail }) }}</label>
            <InputText
              id="deleteAccountEmail"
              v-model="confirmation"
              type="email"
              autocomplete="off"
              fluid
              :disabled="deleting"
              :invalid="!!failure"
            />
          </template>
          <small v-if="failure" class="error-message" role="alert">{{ failure }}</small>
        </div>
        <div class="dialog-actions">
          <Button type="button" :label="t('profile.security.cancel')" outlined :disabled="deleting" @click="visible = false" />
          <Button
            type="submit"
            data-testid="confirm-delete-account"
            :label="t('profile.security.deleteAccount.confirm')"
            severity="danger"
            :loading="deleting"
            :disabled="!canDelete"
          />
        </div>
      </form>
    </Dialog>
  </section>
</template>

<script setup>
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useToast } from 'primevue/usetoast'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import InputText from 'primevue/inputtext'
import Password from 'primevue/password'
import { useAuthStore } from '@/stores/auth'
import { formatApiErrorDetail, normalizeApiError } from '@/utils/apiErrorDetail'

const props = defineProps({
  hasPassword: { type: Boolean, required: true },
  readOnly: { type: Boolean, default: false }
})

const { t } = useI18n()
const router = useRouter()
const toast = useToast()
const authStore = useAuthStore()

const visible = ref(false)
const confirmation = ref('')
const failure = ref('')
const deleting = ref(false)

// Without a password the user types their email, so a stray click can't delete the account
const canDelete = computed(() => props.hasPassword
  ? confirmation.value.length > 0
  : confirmation.value.trim().toLowerCase() === authStore.userEmail.toLowerCase())

const open = () => {
  confirmation.value = ''
  failure.value = ''
  visible.value = true
}

const submit = async () => {
  if (props.readOnly || deleting.value || !canDelete.value) return
  deleting.value = true
  failure.value = ''
  try {
    await authStore.deleteAccount(props.hasPassword
      ? { password: confirmation.value }
      : { email: confirmation.value.trim() })
  } catch (error) {
    const fallback = t('profile.security.deleteAccount.failed')
    failure.value = normalizeApiError(error, fallback).code === 'INVALID_PASSWORD'
      ? t('profile.security.deleteAccount.wrongPassword')
      : formatApiErrorDetail(error, fallback)
    return
  } finally {
    deleting.value = false
  }
  visible.value = false
  toast.add({
    severity: 'success',
    summary: t('profile.security.deleteAccount.done.title'),
    detail: t('profile.security.deleteAccount.done.detail'),
    life: 6000
  })
  await router.push('/')
}
</script>

<style scoped>
.delete-account-form,
.confirm-field {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.delete-account-form {
  gap: 1.25rem;
}

.delete-account-form p {
  margin: 0;
  line-height: 1.5;
}

.dialog-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 0.5rem;
}
</style>
