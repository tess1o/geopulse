import { computed, onScopeDispose, ref } from 'vue'
import apiService from '@/utils/apiService'

const POLL_INTERVAL_MS = 1500
const ENDPOINT = '/auth/app-connections'
// A failed step is shown in the dialog; it must not send the user to the error page.
const HERE = { redirectOnServerError: false }
const OPEN = ['WAITING', 'CLAIMED', 'APPROVED']
const CANCELLABLE = ['WAITING', 'CLAIMED']

/**
 * A request to connect the phone app: makes the one-time code and follows it until the phone is signed in.
 * `status` is the server's (WAITING, CLAIMED, APPROVED, COMPLETED, CANCELLED, EXPIRED), or null before the first one.
 */
export function useAppConnection() {
  const request = ref(null)
  const status = ref(null)
  const confirmationNumber = ref(null)
  const busy = ref(false)
  const error = ref(null)
  let timer = null
  // Answers of a request that was closed or replaced meanwhile are dropped.
  let generation = 0

  const stopPolling = () => {
    window.clearTimeout(timer)
    timer = null
  }

  const schedule = (current) => {
    stopPolling()
    if (current === generation && OPEN.includes(status.value)) {
      timer = window.setTimeout(() => poll(current), POLL_INTERVAL_MS)
    }
  }

  const poll = async (current) => {
    try {
      const answer = await apiService.get(`${ENDPOINT}/${request.value.id}`, {}, HERE)
      if (current !== generation) return
      status.value = answer.status
      confirmationNumber.value = answer.confirmationNumber
    } catch (failure) {
      if (current !== generation) return
      // Gone on the server (e.g. replaced in another tab): nothing left to follow. Anything else is tried again.
      if (failure?.response?.status === 404) status.value = 'EXPIRED'
    }
    schedule(current)
  }

  const cancelOnServer = async (id) => {
    try {
      await apiService.delete(`${ENDPOINT}/${id}`)
    } catch (failure) {
      // The code expires by itself.
      console.warn('Failed to cancel the app connection', failure)
    }
  }

  /** A new code. The server ends the previous one. */
  const start = async () => {
    const current = ++generation
    stopPolling()
    busy.value = true
    error.value = null
    request.value = null
    status.value = null
    confirmationNumber.value = null
    try {
      const created = await apiService.post(ENDPOINT, {}, HERE)
      if (current !== generation) {
        await cancelOnServer(created.id)
        return
      }
      request.value = created
      status.value = 'WAITING'
      schedule(current)
    } catch (failure) {
      if (current === generation) error.value = failure
    } finally {
      if (current === generation) busy.value = false
    }
  }

  const allow = async () => {
    const current = generation
    busy.value = true
    error.value = null
    try {
      await apiService.post(`${ENDPOINT}/${request.value.id}/approval`, {}, HERE)
      if (current === generation) status.value = 'APPROVED'
    } catch (failure) {
      if (current === generation) error.value = failure
    } finally {
      if (current === generation) {
        busy.value = false
        schedule(current)
      }
    }
  }

  const deny = async () => {
    const id = request.value.id
    generation++
    stopPolling()
    status.value = 'CANCELLED'
    await cancelOnServer(id)
  }

  /** Forgets the request, and ends it on the server unless the phone was already allowed. */
  const close = () => {
    const open = request.value && CANCELLABLE.includes(status.value) ? request.value.id : null
    generation++
    stopPolling()
    request.value = null
    status.value = null
    confirmationNumber.value = null
    busy.value = false
    error.value = null
    if (open) cancelOnServer(open)
  }

  onScopeDispose(close)

  return {
    code: computed(() => request.value?.code || null),
    publicBaseUrl: computed(() => request.value?.publicBaseUrl || null),
    status, confirmationNumber, busy, error, start, allow, deny, close
  }
}
