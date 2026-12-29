import { defineStore } from 'pinia'
import apiService from '@/utils/apiService'
import router from '@/router'
import { readCachedUserProfile } from '@/utils/userProfileCache'
import { resolveNotificationDisplay, resolveNotificationRoute } from '@/utils/notificationDisplay'
import { interruptsApplicationRequests, isMaintenanceInterruption } from '@/stores/maintenance'
import { normalizeApiError } from '@/utils/apiErrorDetail'
import { t } from '@/locales'

const BROWSER_PREF_KEY = 'gp.notifications.browser.enabled'
const BACKLOG_WATERMARK_PREFIX = 'gp.notifications.backlog.watermark.'
const POLL_INTERVAL_MS = 10000
const MAX_BACKOFF_MS = 60000
const MAX_TRACKED_IDS = 2000

function canUseBrowserNotifications() {
  return typeof window !== 'undefined' && 'Notification' in window
}

function shouldEmitInAppToasts() {
  if (typeof document === 'undefined') {
    return true
  }
  const hasFocus = typeof document.hasFocus === 'function' ? document.hasFocus() : false
  return !document.hidden && hasFocus
}

export const useNotificationsStore = defineStore('notifications', {
  state: () => ({
    items: [],
    unreadCount: 0,
    latestUnreadId: null,
    isPolling: false,
    initialized: false,
    knownIds: [],
    pollTimerId: null,
    pollBackoffMs: POLL_INTERVAL_MS,
    visibilityListenerAttached: false,
    browserNotificationsEnabled: false,
    browserNotificationsSupported: canUseBrowserNotifications(),
    browserNotificationWarningShown: false,
    _onVisibilityChange: null,
    _onWindowFocus: null,
    currentUserId: null,
    backlogWatermark: null,
    _toastHandler: null,
    preferences: null,
    error: null
  }),

  getters: {
    unreadItems: (state) => state.items.filter(item => !item.seen),
    hasUnread: (state) => state.unreadCount > 0
  },

  actions: {
    fail(error, fallback) {
      this.error = normalizeApiError(error, fallback)
      return this.error
    },

    initPreferences() {
      if (typeof window === 'undefined') {
        return
      }
      const stored = window.localStorage.getItem(BROWSER_PREF_KEY)
      if (stored === '1') {
        if (!this.browserNotificationsSupported || typeof Notification === 'undefined') {
          this.browserNotificationsEnabled = false
          this.persistBrowserPreference(false)
          return
        }

        if (Notification.permission === 'granted') {
          this.browserNotificationsEnabled = true
          return
        }

        this.browserNotificationsEnabled = false
        this.persistBrowserPreference(false)
      } else if (stored === '0') {
        this.browserNotificationsEnabled = false
      }
    },

    setToastHandler(handler) {
      this._toastHandler = handler
    },

    clearToastHandler() {
      this._toastHandler = null
    },

    resolveCurrentUserId() {
      return readCachedUserProfile()?.id || null
    },

    getBacklogWatermarkKey(userId) {
      if (!userId) {
        return null
      }
      return `${BACKLOG_WATERMARK_PREFIX}${userId}`
    },

    loadBacklogWatermark() {
      this.currentUserId = this.resolveCurrentUserId()
      this.backlogWatermark = null

      if (typeof window === 'undefined' || !this.currentUserId) {
        return
      }

      const key = this.getBacklogWatermarkKey(this.currentUserId)
      const raw = key ? window.localStorage.getItem(key) : null
      if (!raw) {
        return
      }

      const parsed = Number(raw)
      if (Number.isFinite(parsed) && parsed > 0) {
        this.backlogWatermark = parsed
      }
    },

    advanceBacklogWatermark(candidateId) {
      const parsed = Number(candidateId)
      if (!Number.isFinite(parsed) || parsed <= 0) {
        return
      }

      const nextValue = this.backlogWatermark && this.backlogWatermark > parsed
        ? this.backlogWatermark
        : parsed

      this.backlogWatermark = nextValue

      if (typeof window === 'undefined' || !this.currentUserId) {
        return
      }

      const key = this.getBacklogWatermarkKey(this.currentUserId)
      if (key) {
        window.localStorage.setItem(key, String(nextValue))
      }
    },

    clearBacklogWatermarkForCurrentUser() {
      if (typeof window === 'undefined') {
        this.backlogWatermark = null
        this.currentUserId = null
        return
      }

      const userId = this.currentUserId || this.resolveCurrentUserId()
      const key = this.getBacklogWatermarkKey(userId)
      if (key) {
        window.localStorage.removeItem(key)
      }

      this.backlogWatermark = null
      this.currentUserId = null
    },

    startPolling() {
      if (this.isPolling || interruptsApplicationRequests()) {
        return
      }

      this.initPreferences()
      this.loadBacklogWatermark()
      this.isPolling = true
      this.pollBackoffMs = POLL_INTERVAL_MS
      this.ensureVisibilityListeners()

      this.refresh({
        emitToasts: false,
        emitStartupSummary: true
      }).finally(() => {
        this.scheduleNextPoll(POLL_INTERVAL_MS)
      })
    },

    stopPolling() {
      this.isPolling = false
      if (this.pollTimerId && typeof window !== 'undefined') {
        window.clearTimeout(this.pollTimerId)
        this.pollTimerId = null
      }
      this.detachVisibilityListeners()
    },

    resetSessionState({ clearBacklogWatermark = false } = {}) {
      this.stopPolling()

      if (clearBacklogWatermark) {
        this.clearBacklogWatermarkForCurrentUser()
      }

      this.items = []
      this.unreadCount = 0
      this.latestUnreadId = null
      this.initialized = false
      this.knownIds = []
      this.pollBackoffMs = POLL_INTERVAL_MS
      this.browserNotificationWarningShown = false
    },

    // Background tabs only need to keep polling when they can raise browser notifications.
    shouldPauseWhileHidden() {
      return typeof document !== 'undefined' && document.hidden && !this.browserNotificationsEnabled
    },

    scheduleNextPoll(delayMs = POLL_INTERVAL_MS) {
      if (!this.isPolling || interruptsApplicationRequests() || typeof window === 'undefined') {
        return
      }

      if (this.pollTimerId) {
        window.clearTimeout(this.pollTimerId)
        this.pollTimerId = null
      }

      if (this.shouldPauseWhileHidden()) {
        return
      }

      this.pollTimerId = window.setTimeout(async () => {
        this.pollTimerId = null
        if (this.shouldPauseWhileHidden()) {
          return
        }
        try {
          await this.poll({
            emitToasts: shouldEmitInAppToasts(),
            emitBrowser: true
          })
          this.pollBackoffMs = POLL_INTERVAL_MS
          this.scheduleNextPoll(POLL_INTERVAL_MS)
        } catch (error) {
          if (isMaintenanceInterruption(error) || interruptsApplicationRequests()) {
            this.stopPolling()
            return
          }
          this.pollBackoffMs = Math.min(this.pollBackoffMs * 2, MAX_BACKOFF_MS)
          this.scheduleNextPoll(this.pollBackoffMs)
        }
      }, delayMs)
    },

    ensureVisibilityListeners() {
      if (this.visibilityListenerAttached || typeof window === 'undefined') {
        return
      }

      this._onVisibilityChange = () => {
        if (typeof document !== 'undefined' && !document.hidden && !interruptsApplicationRequests()) {
          this.refresh({
            emitToasts: false,
            emitBrowser: false,
            emitStartupSummary: false
          }).catch(() => {})
          if (this.isPolling && !this.pollTimerId) {
            this.scheduleNextPoll(this.pollBackoffMs)
          }
        } else if (this.shouldPauseWhileHidden() && this.pollTimerId) {
          window.clearTimeout(this.pollTimerId)
          this.pollTimerId = null
        }
      }

      this._onWindowFocus = () => {
        if (interruptsApplicationRequests()) return
        this.refresh({
          emitToasts: false,
          emitBrowser: false,
          emitStartupSummary: false
        }).catch(() => {})
      }

      document.addEventListener('visibilitychange', this._onVisibilityChange)
      window.addEventListener('focus', this._onWindowFocus)
      this.visibilityListenerAttached = true
    },

    detachVisibilityListeners() {
      if (!this.visibilityListenerAttached || typeof window === 'undefined') {
        return
      }

      if (this._onVisibilityChange) {
        document.removeEventListener('visibilitychange', this._onVisibilityChange)
      }
      if (this._onWindowFocus) {
        window.removeEventListener('focus', this._onWindowFocus)
      }
      this._onVisibilityChange = null
      this._onWindowFocus = null
      this.visibilityListenerAttached = false
    },

    async fetchNotifications({ limit = 100 } = {}) {
      try {
        const response = await apiService.get('/notifications', { page: 0, size: limit })
        this.error = null
        return Array.isArray(response?.items) ? response.items : []
      } catch (error) {
        throw this.fail(error, t('notifications.toast.loadFailed'))
      }
    },

    async fetchNotificationsPage({
      page = 0,
      pageSize = 25,
      seen = null,
      source = null,
      type = null
    } = {}) {
      const params = {
        page,
        size: pageSize
      }
      if (seen !== null && seen !== undefined) {
        params.seen = seen
      }
      if (source) {
        params.source = source
      }
      if (type) {
        params.type = type
      }
      try {
        const response = await apiService.get('/notifications', params)
        this.error = null
        return response || { items: [], totalElements: 0, page, size: pageSize, totalPages: 0 }
      } catch (error) {
        throw this.fail(error, t('notifications.toast.loadFailed'))
      }
    },

    async fetchUnreadCount() {
      try {
        const response = await apiService.get('/notifications/unread-count')
        this.error = null
        const count = Number(response?.count || 0)
        const latestUnreadIdRaw = response?.latestUnreadId
        const latestUnreadId = Number.isFinite(Number(latestUnreadIdRaw))
          ? Number(latestUnreadIdRaw)
          : null
        return { count, latestUnreadId }
      } catch (error) {
        throw this.fail(error, t('notifications.store.loadUnreadCountFailed'))
      }
    },

    async fetchPreferences() {
      try {
        this.preferences = await apiService.get('/notifications/preferences')
        this.error = null
        return this.preferences
      } catch (error) {
        throw this.fail(error, t('notifications.store.loadPreferencesFailed'))
      }
    },

    async updatePreferences(preferences) {
      try {
        this.preferences = await apiService.put('/notifications/preferences', preferences)
        this.error = null
        return this.preferences
      } catch (error) {
        throw this.fail(error, t('notifications.store.savePreferencesFailed'))
      }
    },

    async fetchCurrentReleaseAnnouncement() {
      try {
        const announcement = await apiService.post('/notifications/release/current')
        this.error = null
        return announcement
      } catch (error) {
        throw this.fail(error, t('notifications.store.loadReleaseAnnouncementFailed'))
      }
    },

    // Cheap periodic check: the notification list is only reloaded when the unread state moved.
    async poll({ emitToasts = false, emitBrowser = false } = {}) {
      const countInfo = await this.fetchUnreadCount()
      const latestUnreadId = Number.isFinite(Number(countInfo?.latestUnreadId))
        ? Number(countInfo.latestUnreadId)
        : null
      if (this.initialized
        && Number(countInfo?.count || 0) === this.unreadCount
        && latestUnreadId === this.latestUnreadId) {
        return
      }
      await this.refresh({ emitToasts, emitBrowser, emitStartupSummary: false, countInfo })
    },

    async refresh({
      emitToasts = false,
      emitBrowser = false,
      emitStartupSummary = false,
      countInfo: knownCountInfo = null
    } = {}) {
      const [events, countInfo] = await Promise.all([
        this.fetchNotifications({ limit: 100 }),
        knownCountInfo ? Promise.resolve(knownCountInfo) : this.fetchUnreadCount()
      ])

      const unreadCount = Number(countInfo?.count || 0)
      const latestUnreadId = Number.isFinite(Number(countInfo?.latestUnreadId))
        ? Number(countInfo.latestUnreadId)
        : null

      const incomingIds = events
        .map(event => Number(event.id))
        .filter(Number.isFinite)

      const knownIdsSet = new Set(this.knownIds)
      const nextKnownIdsSet = new Set(knownIdsSet)
      incomingIds.forEach(id => nextKnownIdsSet.add(id))
      this.latestUnreadId = latestUnreadId

      if (!this.initialized) {
        this.initialized = true
        this.knownIds = Array.from(nextKnownIdsSet).slice(-MAX_TRACKED_IDS)
        this.items = events
        this.unreadCount = unreadCount

        const startupBaselineId = latestUnreadId
          || (incomingIds.length > 0 ? Math.max(...incomingIds) : null)

        if (emitStartupSummary && unreadCount > 0 && Number.isFinite(startupBaselineId)) {
          const shouldShowSummary = this.backlogWatermark == null || startupBaselineId > this.backlogWatermark
          if (shouldShowSummary) {
            const latestUnreadEvent = events.find(event => Number(event.id) === startupBaselineId)
              || events.find(event => !event.seen)
            this.emitToast({
              summary: t('notifications.store.unreadToastSummary'),
              detail: t('notifications.store.unreadToastDetail', { count: unreadCount }, unreadCount),
              life: 6500,
              data: latestUnreadEvent
                ? {
                    action: 'open-notification',
                    notification: latestUnreadEvent,
                    notificationId: latestUnreadEvent.id,
                    actionLabel: this.notificationActionLabel(latestUnreadEvent)
                  }
                : {
                    action: 'open-notification-center',
                    actionLabel: t('notifications.store.viewAllNotifications')
                  }
            })
            this.advanceBacklogWatermark(startupBaselineId)
          }
        }

        return
      }

      const newEvents = events
        .filter(event => Number.isFinite(Number(event.id)) && !knownIdsSet.has(Number(event.id)))
        .sort((a, b) => {
          const aTs = new Date(a.occurredAt || 0).getTime()
          const bTs = new Date(b.occurredAt || 0).getTime()
          return aTs - bTs
        })

      this.items = events
      this.unreadCount = unreadCount
      this.knownIds = Array.from(nextKnownIdsSet).slice(-MAX_TRACKED_IDS)

      for (const event of newEvents) {
        if (emitToasts) {
          this.emitToast({
            summary: resolveNotificationDisplay(event).title || this.fallbackTitle(event),
            detail: resolveNotificationDisplay(event).message || t('notifications.newNotification'),
            life: 7000,
            data: {
              action: 'open-notification',
              notification: event,
              notificationId: event.id,
              actionLabel: this.notificationActionLabel(event)
            }
          })
          this.advanceBacklogWatermark(event.id)
        }

        if (emitBrowser) {
          this.emitBrowserNotification(event)
        }
      }
    },

    fallbackTitle(event) {
      if (event?.source && event?.type) {
        return `${event.source}: ${event.type}`
      }
      if (event?.source) {
        return t('notifications.sourceNotificationSuffix', { source: event.source })
      }
      return t('notifications.newNotification')
    },

    notificationActionLabel(event) {
      return resolveNotificationDisplay(event).actionLabel
    },

    notificationDisplay(event) {
      return resolveNotificationDisplay(event)
    },

    async markSeen(notificationId) {
      try {
        const normalizedId = Number(notificationId)
        const existing = this.items.find(item => Number(item.id) === normalizedId)
        const wasUnread = existing ? !existing.seen : false
        const updated = await apiService.patch(`/notifications/${notificationId}/read-status`, {})
        if (updated) {
          this.items = this.items.map(item => Number(item.id) === Number(updated.id) ? updated : item)
        }
        if (wasUnread && this.unreadCount > 0) {
          this.unreadCount = Math.max(0, this.unreadCount - 1)
        }
        this.error = null
        return updated
      } catch (error) {
        throw this.fail(error, t('notifications.toast.markSeenFailed'))
      }
    },

    async markAllSeen() {
      try {
        const result = await apiService.patch('/notifications/read-status', {})
        this.items = this.items.map(item => ({
          ...item,
          seen: true,
          seenAt: item.seenAt || new Date().toISOString()
        }))
        this.unreadCount = 0
        this.error = null
        return result
      } catch (error) {
        throw this.fail(error, t('notifications.toast.markAllSeenFailed'))
      }
    },

    async setBrowserNotificationsEnabled(enabled) {
      if (!this.browserNotificationsSupported) {
        this.browserNotificationsEnabled = false
        this.persistBrowserPreference(false)
        return false
      }

      if (!enabled) {
        this.browserNotificationsEnabled = false
        this.persistBrowserPreference(false)
        return true
      }

      try {
        if (Notification.permission === 'granted') {
          this.browserNotificationsEnabled = true
          this.persistBrowserPreference(true)
          return true
        }

        if (Notification.permission === 'denied') {
          this.browserNotificationsEnabled = false
          this.persistBrowserPreference(false)
          this.emitToast({
            summary: t('notifications.store.browserBlockedSummary'),
            detail: t('notifications.store.browserBlockedDetail'),
            life: 6000
          })
          return false
        }

        const permission = await Notification.requestPermission()
        const granted = permission === 'granted'
        this.browserNotificationsEnabled = granted
        this.browserNotificationWarningShown = false
        this.persistBrowserPreference(granted)
        return granted
      } catch (error) {
        this.browserNotificationsEnabled = false
        this.persistBrowserPreference(false)
        return false
      }
    },

    persistBrowserPreference(enabled) {
      if (typeof window === 'undefined') {
        return
      }
      window.localStorage.setItem(BROWSER_PREF_KEY, enabled ? '1' : '0')
    },

    emitToast(payload) {
      if (typeof this._toastHandler === 'function') {
        this._toastHandler(payload)
      }
    },

    emitBrowserNotification(event) {
      if (!this.browserNotificationsSupported || !this.browserNotificationsEnabled) {
        return
      }
      if (typeof Notification === 'undefined') {
        return
      }

      if (Notification.permission !== 'granted') {
        if (Notification.permission === 'denied') {
          this.browserNotificationsEnabled = false
          this.persistBrowserPreference(false)
        }

        if (!this.browserNotificationWarningShown) {
          this.browserNotificationWarningShown = true
          this.emitToast({
            summary: t('notifications.store.browserNotSentSummary'),
            detail: t('notifications.store.browserNotSentDetail'),
            life: 6500
          })
        }
        return
      }

      try {
        const display = resolveNotificationDisplay(event)
        const notification = new Notification(display.title || this.fallbackTitle(event), {
          body: display.message || t('notifications.newNotification'),
          tag: `notification-${event.id}`,
          renotify: false
        })

        notification.onclick = () => {
          window.focus()
          this.openNotification(event)
          notification.close()
        }
      } catch (error) {
        if (!this.browserNotificationWarningShown) {
          this.browserNotificationWarningShown = true
          this.emitToast({
            summary: t('notifications.store.browserFailedSummary'),
            detail: t('notifications.store.browserFailedDetail'),
            life: 6500
          })
        }
      }
    },

    handleToastClick(data) {
      if (data?.action === 'open-notification') {
        this.openNotification(data.notification)
        return
      }
      if (data?.action === 'open-events') {
        this.openNotificationCenter()
        return
      }
      if (data?.action === 'open-notification-center') {
        this.openNotificationCenter()
      }
    },

    openNotification(event) {
      const targetRoute = resolveNotificationRoute(event)
      if (typeof targetRoute === 'string' && targetRoute.startsWith('/app/')) {
        void router.push(targetRoute).catch(() => {})
        return
      }
      this.openNotificationCenter()
    },

    openNotificationCenter() {
      void router.push('/app/notifications').catch(() => {})
    }
  }
})
