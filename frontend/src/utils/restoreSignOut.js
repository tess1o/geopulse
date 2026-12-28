import apiService from '@/utils/apiService'
import { markSignedOut } from '@/utils/oidcAutoLaunch'
import { acknowledgeActivation } from '@/stores/maintenance'
import { buildLoginUrl } from '@/utils/loginRedirect'

/**
 * After a backup restore completed, sessions from before it must not continue: sign out on the server
 * and open the login page. The login page returns to the page that was open, so a deep link (such as the
 * iOS app's sign-in on /app/mobile) still works on a server that once completed a restore.
 */
export async function signOutAfterRestore(authStore, location = window.location) {
    // HttpOnly cookies require a server-confirmed logout, not just local cache removal.
    // Marked signed out so OIDC auto-launch on /login does not sign the user straight back in.
    markSignedOut()
    await apiService.logoutStrict()
    authStore.clearUser()
    acknowledgeActivation()
    location.replace(buildLoginUrl(location.pathname + location.search))
}
