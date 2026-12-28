import { beforeEach, describe, expect, it, vi } from 'vitest'

const calls = []
vi.mock('@/utils/apiService', () => ({ default: { logoutStrict: vi.fn(async () => calls.push('logout')) } }))
vi.mock('@/utils/oidcAutoLaunch', () => ({ markSignedOut: vi.fn(() => calls.push('markSignedOut')) }))
vi.mock('@/stores/maintenance', () => ({ acknowledgeActivation: vi.fn(() => calls.push('acknowledge')) }))

const { signOutAfterRestore } = await import('./restoreSignOut')

describe('signOutAfterRestore', () => {
  let replace
  const authStore = { clearUser: vi.fn(() => calls.push('clearUser')) }

  beforeEach(() => {
    calls.length = 0
    replace = vi.fn()
  })

  const at = (pathname, search = '') => ({ pathname, search, replace })

  it('signs out on the server, then opens the login page', async () => {
    await signOutAfterRestore(authStore, at('/app/timeline'))
    expect(calls).toEqual(['markSignedOut', 'logout', 'clearUser', 'acknowledge'])
    expect(replace).toHaveBeenCalledOnce()
  })

  it('returns to the page that was open after signing in again', async () => {
    // e.g. the iOS app's sign-in window on /app/mobile, opened on a server that once completed a restore
    await signOutAfterRestore(authStore, at('/app/mobile'))
    expect(replace).toHaveBeenCalledWith('/login?redirect=%2Fapp%2Fmobile')
  })

  it('keeps the query of the page that was open', async () => {
    await signOutAfterRestore(authStore, at('/app/timeline', '?start=2026-12-01'))
    expect(replace).toHaveBeenCalledWith('/login?redirect=%2Fapp%2Ftimeline%3Fstart%3D2026-12-01')
  })

  it('opens the plain login page from a page outside the app', async () => {
    await signOutAfterRestore(authStore, at('/'))
    expect(replace).toHaveBeenCalledWith('/login')
  })
})
