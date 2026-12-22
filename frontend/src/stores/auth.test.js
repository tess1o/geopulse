vi.hoisted(() => {
  const storage = new Map()
  const localStorageMock = {
    getItem: vi.fn((key) => storage.get(key) ?? null),
    setItem: vi.fn((key, value) => {
      storage.set(key, String(value))
    }),
    removeItem: vi.fn((key) => {
      storage.delete(key)
    }),
    clear: vi.fn(() => {
      storage.clear()
    })
  }

  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: localStorageMock
  })

  Object.defineProperty(window, 'localStorage', {
    configurable: true,
    value: localStorageMock
  })
})

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import apiService from '../utils/apiService'
import { useAuthStore } from './auth'
import { useDigestStore } from './digest'

vi.mock('../utils/apiService', () => ({
  default: {
    get: vi.fn(),
    post: vi.fn(),
    logout: vi.fn(),
    put: vi.fn(),
    patch: vi.fn(),
    clearAuthData: vi.fn(),
    handleError: vi.fn()
  }
}))

const user = (overrides = {}) => ({
  id: 'user-1',
  userId: 'user-1',
  fullName: 'Regular User',
  email: 'regular@example.com',
  avatar: null,
  timezone: 'UTC',
  createdAt: null,
  hasPassword: true,
  customMapTileUrl: '',
  customMapStyleUrl: '',
  mapRenderMode: 'VECTOR',
  distanceUnit: 'KILOMETERS',
  temperatureUnit: 'CELSIUS',
  defaultRedirectUrl: '',
  dateFormat: 'MDY',
  timeFormat: '24h',
  defaultDateRangePreset: '',
  enable3dBuildingsByDefault: false,
  mapMatchingEnabled: false,
  mapMatchingExcludedMovementTypes: [],
  mapMatchingAvailable: false,
  demoMode: false,
  canViewAdmin: false,
  adminReadOnly: false,
  role: 'USER',
  ...overrides
})

// /users/me and login payloads nest preferences; the store and cached profile keep them flat.
const serverUser = ({ uiPreferences = {}, preferences = {}, capabilities = {}, ...overrides } = {}) => ({
  userId: 'user-1',
  fullName: 'Regular User',
  email: 'regular@example.com',
  timezone: 'UTC',
  hasPassword: true,
  role: 'USER',
  uiPreferences: { distanceUnit: 'KILOMETERS', temperatureUnit: 'CELSIUS', timeFormat: '24h', language: 'en', ...uiPreferences },
  timelineDisplay: {
    preferences: { mapRenderMode: 'VECTOR', mapMatchingEnabled: false, mapMatchingExcludedMovementTypes: [], ...preferences },
    capabilities: { mapMatchingAvailable: false, panoramaxAvailable: false, ...capabilities }
  },
  ...overrides
})

const storeCachedProfile = (cachedProfile) => {
  localStorage.setItem('userInfo', JSON.stringify(cachedProfile))
}

const readCachedProfile = () => JSON.parse(localStorage.getItem('userInfo') || '{}')

describe('auth store cached profile reconciliation', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
    vi.clearAllMocks()
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it.each(['account', 'timezone', 'logout'])('clears digest data on %s changes', (change) => {
    const auth = useAuthStore()
    auth.setUser(user())
    const digest = useDigestStore()
    digest.replays['2026'] = { trips: [{ id: 1 }] }
    digest.currentDigest = { metrics: {} }
    digest.monthlyDigests['2026-01'] = {}
    digest.heatmapData['2026'] = [1]

    if (change === 'logout') auth.clearUser()
    else auth.setUser(user(change === 'account' ? { id: 'user-2', userId: 'user-2' } : { timezone: 'Europe/Kyiv' }))

    expect(digest.replays).toEqual({})
    expect(digest.currentDigest).toBeNull()
    expect(digest.monthlyDigests).toEqual({})
    expect(digest.heatmapData).toEqual({})
  })

  it('retains digest caches when refreshing the same account and timezone', () => {
    const auth = useAuthStore()
    auth.setUser(user())
    const digest = useDigestStore()
    digest.replays['2026'] = { trips: [{ id: 1 }] }

    auth.setUser(user({ fullName: 'Updated name' }))

    expect(digest.replays['2026'].trips).toEqual([{ id: 1 }])
  })

  it('replaces stale cached demo mode with the current server user', async () => {
    storeCachedProfile(user({
      fullName: 'Demo User',
      email: 'demo@example.com',
      demoMode: true
    }))
    apiService.get.mockResolvedValue(serverUser({ demoMode: false }))

    const authStore = useAuthStore()
    await authStore.checkAuth()

    expect(apiService.get).toHaveBeenCalledWith('/users/me')
    expect(authStore.isAuthenticated).toBe(true)
    expect(authStore.demoModeEnabled).toBe(false)
    expect(readCachedProfile().demoMode).toBe(false)
  })

  it('replaces stale cached preferences with the current server user', async () => {
    storeCachedProfile(user({
      timezone: 'America/New_York',
      mapRenderMode: 'RASTER',
      mapMatchingAvailable: false
    }))
    apiService.get.mockResolvedValue(serverUser({
      timezone: 'Europe/London',
      preferences: { mapRenderMode: 'VECTOR', mapMatchingExcludedMovementTypes: ['WALK'] },
      capabilities: { mapMatchingAvailable: true }
    }))

    const authStore = useAuthStore()
    await authStore.checkAuth()

    expect(authStore.userTimezone).toBe('Europe/London')
    expect(authStore.mapRenderMode).toBe('VECTOR')
    expect(authStore.mapMatchingAvailable).toBe(true)
    expect(authStore.mapMatchingExcludedMovementTypes).toEqual(['WALK'])
    expect(readCachedProfile()).toMatchObject({
      timezone: 'Europe/London',
      mapRenderMode: 'VECTOR',
      mapMatchingExcludedMovementTypes: ['WALK'],
      mapMatchingAvailable: true
    })
  })

  it('patches and caches map matching movement exclusions after saving display preferences', async () => {
    const authStore = useAuthStore()
    authStore.setUser(user())
    apiService.put.mockResolvedValue({
      preferences: {
        mapMatchingEnabled: true,
        mapMatchingExcludedMovementTypes: ['WALK', 'BICYCLE']
      },
      capabilities: { mapMatchingAvailable: true, panoramaxAvailable: false }
    })

    const saved = await authStore.updateTimelineDisplayPreferences({
      mapMatchingEnabled: true,
      mapMatchingExcludedMovementTypes: ['WALK', 'BICYCLE']
    })

    expect(saved).toMatchObject({
      mapMatchingEnabled: true,
      mapMatchingExcludedMovementTypes: ['WALK', 'BICYCLE'],
      mapMatchingAvailable: true
    })
    expect(authStore.mapMatchingExcludedMovementTypes).toEqual(['WALK', 'BICYCLE'])
    expect(readCachedProfile().mapMatchingExcludedMovementTypes).toEqual(['WALK', 'BICYCLE'])
  })

  it('resets a display preference the server no longer returns back to its default', async () => {
    const authStore = useAuthStore()
    authStore.setUser(user({ defaultPathColor: '#112233' }))
    // Unset values are omitted from the response, so an absent key means "back to default".
    apiService.put.mockResolvedValue({ preferences: { mapRenderMode: 'VECTOR' }, capabilities: {} })

    await authStore.updateTimelineDisplayPreferences({ defaultPathColor: '' })

    expect(authStore.defaultPathColor).toBe('')
  })

  it('keeps appearance preferences on the user and resolves unset ones to follow the color scheme', async () => {
    const authStore = useAuthStore()
    authStore.setUser(user({ defaultPathColor: '#112233', speedBandPalette: 'OFF' }))
    apiService.put.mockResolvedValue({
      preferences: { colorScheme: 'RED_GREEN_SAFE', pathOutlineEnabled: true, pathWidth: 6 },
      capabilities: {}
    })

    await authStore.updateTimelineDisplayPreferences({ colorScheme: 'RED_GREEN_SAFE', defaultPathColor: '', speedBandPalette: '' })

    expect(authStore.user).toMatchObject({
      colorScheme: 'RED_GREEN_SAFE',
      defaultPathColor: '',
      speedBandPalette: '',
      heatmapGradient: '',
      pathOutlineEnabled: true,
      pathWidth: 6
    })
    expect(readCachedProfile()).toMatchObject({ colorScheme: 'RED_GREEN_SAFE', pathWidth: 6 })
  })

  it('defaults Unknown Activity to shown and caches an explicit hidden preference', async () => {
    const authStore = useAuthStore()
    authStore.setUser(serverUser())
    expect(authStore.user.showUnknownActivity).toBe(true)
    apiService.get.mockResolvedValue({ preferences: { showUnknownActivity: false }, capabilities: {} })
    expect(await authStore.fetchTimelineDisplayPreferences()).toMatchObject({ showUnknownActivity: false })
    expect(authStore.user.showUnknownActivity).toBe(false)
    expect(readCachedProfile().showUnknownActivity).toBe(false)
  })

  it('refreshes the in-memory user when timeline display preferences are fetched', async () => {
    const authStore = useAuthStore()
    authStore.setUser(user())
    apiService.get.mockResolvedValue({
      preferences: { colorScheme: 'HIGH_CONTRAST', activePathColor: '#ffcc00' },
      capabilities: {}
    })

    await authStore.fetchTimelineDisplayPreferences()

    expect(authStore.user).toMatchObject({ colorScheme: 'HIGH_CONTRAST', activePathColor: '#ffcc00' })
  })

  it.each(['MDY', 'DMY', 'DMY_DOT', 'YMD'])('sends and caches the %s date preference', async (dateFormat) => {
    const authStore = useAuthStore()
    authStore.setUser(user())
    apiService.patch.mockResolvedValue(serverUser({
      fullName: 'Renamed',
      uiPreferences: { distanceUnit: 'MILES', dateFormat }
    }))

    await authStore.updateProfile({
      fullName: 'Renamed',
      avatar: null,
      timezone: 'UTC',
      distanceUnit: 'MILES',
      dateFormat
    })

    expect(apiService.patch).toHaveBeenCalledWith('/users/me', {
      fullName: 'Renamed',
      avatar: null,
      timezone: 'UTC',
      uiPreferences: { distanceUnit: 'MILES', dateFormat }
    })
    expect(authStore.userName).toBe('Renamed')
    expect(authStore.distanceUnit).toBe('MILES')
    expect(authStore.dateFormat).toBe(dateFormat)
    expect(readCachedProfile()).toMatchObject({ distanceUnit: 'MILES', dateFormat })
  })

  it('flattens fetched timeline display settings for callers', async () => {
    const authStore = useAuthStore()
    apiService.get.mockResolvedValue({
      preferences: { pathSimplificationTolerance: 15 },
      capabilities: { panoramaxAvailable: true, panoramaxEndpoint: 'https://example.com/api' }
    })

    await expect(authStore.fetchTimelineDisplayPreferences()).resolves.toEqual({
      pathSimplificationTolerance: 15,
      panoramaxAvailable: true,
      panoramaxEndpoint: 'https://example.com/api'
    })
  })

  it('reconciles the cached profile with the server session', async () => {
    storeCachedProfile(user({ demoMode: true }))
    apiService.get.mockResolvedValue(user({ demoMode: false }))

    const authStore = useAuthStore()
    await authStore.checkAuth()

    expect(apiService.get).toHaveBeenCalledWith('/users/me')
    expect(authStore.demoModeEnabled).toBe(false)
  })

  it('returns the identity provider logout URL from logout and clears the user', async () => {
    storeCachedProfile(user())
    apiService.logout.mockResolvedValue('https://idp.example.com/end-session?client_id=geopulse')

    const authStore = useAuthStore()
    authStore.hydrateUserFromCachedProfile(readCachedProfile())
    const idpLogoutUrl = await authStore.logout()

    expect(idpLogoutUrl).toBe('https://idp.example.com/end-session?client_id=geopulse')
    expect(authStore.isAuthenticated).toBe(false)
  })

  it('marks a logout as deliberate even when the request fails, and a sign-in clears it', async () => {
    apiService.logout.mockRejectedValue(new Error('network down'))

    const authStore = useAuthStore()
    await expect(authStore.logout()).rejects.toThrow('network down')
    expect(localStorage.getItem('oidcAutoLaunchSignedOut')).toBe('1')

    authStore.consumeBrowserAuthResponse({ user: user() })
    expect(localStorage.getItem('oidcAutoLaunchSignedOut')).toBeNull()
  })

  it('returns null from logout when there is nothing to do at a provider', async () => {
    apiService.logout.mockResolvedValue(null)

    const authStore = useAuthStore()
    await expect(authStore.logout()).resolves.toBeNull()
  })

  it('clears stale browser auth state when backend rejects the session', async () => {
    storeCachedProfile(user({ demoMode: true }))
    apiService.get.mockRejectedValue({ response: { status: 401 } })
    vi.spyOn(console, 'error').mockImplementation(() => {})

    const authStore = useAuthStore()
    const result = await authStore.checkAuth()

    expect(result).toBeNull()
    expect(authStore.isAuthenticated).toBe(false)
    expect(localStorage.getItem('userInfo')).toBeNull()
    expect(apiService.clearAuthData).toHaveBeenCalledTimes(1)
  })

  it('preserves the hydrated cached profile when backend reconciliation has a server failure', async () => {
    const cachedProfile = user({ demoMode: true })
    storeCachedProfile(cachedProfile)
    apiService.get.mockRejectedValue({ response: { status: 500 }, message: 'Server error' })
    vi.spyOn(console, 'error').mockImplementation(() => {})

    const authStore = useAuthStore()
    const result = await authStore.checkAuth()

    expect(result).toMatchObject({ id: cachedProfile.id, demoMode: true })
    expect(authStore.isAuthenticated).toBe(true)
    expect(authStore.demoModeEnabled).toBe(true)
    expect(readCachedProfile().demoMode).toBe(true)
    expect(apiService.clearAuthData).not.toHaveBeenCalled()
  })

  // Regression test: clearUser() used to hardcode the locale back to English on sign-out, which
  // wiped a Ukrainian-speaking user's language on every public page the moment they logged out.
  it('falls back to the guest locale choice on sign-out, not hardcoded English', async () => {
    storeCachedProfile(user({ language: 'uk' }))
    localStorage.setItem('guestLocale', 'uk')
    apiService.get.mockResolvedValue(serverUser({ uiPreferences: { language: 'uk' } }))

    const { i18n } = await import('@/locales')

    const authStore = useAuthStore()
    await authStore.checkAuth()
    await vi.waitFor(() => expect(i18n.global.locale.value).toBe('uk'))

    // Force a distinguishable starting point so the assertion below proves clearUser() actively
    // re-applies 'uk' (via resolvePreferredLocale), rather than trivially observing a value that
    // was already correct before clearUser() ran.
    i18n.global.locale.value = 'en'

    authStore.clearUser()

    // Applying the fallback locale is fire-and-forget (see _applyUserState/clearUser), so poll
    // rather than assume it has landed synchronously.
    await vi.waitFor(() => expect(i18n.global.locale.value).toBe('uk'))
    expect(authStore.isAuthenticated).toBe(false)
  })
})

describe('auth store OIDC account linking', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
    vi.clearAllMocks()
  })

  const linking = {
    email: 'regular@example.com',
    newProvider: 'other',
    linkingToken: 'linking-token',
    verificationMethods: { password: true, oidcProviders: ['corp'] }
  }

  const linkingRequired = (body) => Object.assign(new Error('Account linking required'), {
    response: { status: 409, data: { code: 'OIDC_ACCOUNT_LINKING_REQUIRED', ...body } }
  })

  it('reads the linking details from the error parameters', async () => {
    apiService.post.mockRejectedValue(linkingRequired({ parameters: { linking } }))
    const authStore = useAuthStore()

    await expect(authStore.handleOidcCallback('code', 'state')).rejects.toMatchObject({
      code: 'OIDC_ACCOUNT_LINKING_REQUIRED'
    })

    expect(authStore.accountLinking).toEqual(linking)
  })

  it('still reads linking details sent at the top level', async () => {
    apiService.post.mockRejectedValue(linkingRequired({ linking }))
    const authStore = useAuthStore()

    await expect(authStore.handleOidcCallback('code', 'state')).rejects.toBeTruthy()

    expect(authStore.accountLinking).toEqual(linking)
  })
})
