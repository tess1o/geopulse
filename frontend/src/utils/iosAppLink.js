/**
 * Links that connect the GeoPulse iPhone app to this server (docs/design/ios-connect-from-web.md).
 *
 * The QR code opens CONNECT_PAGE_PATH on the user's own server; the one-time code travels in the fragment, which is
 * not part of the request. The page then opens the app through its link scheme.
 */
export const IOS_APP_SCHEME = 'geopulse'
export const IOS_APP_DOCS_URL = 'https://geopulse.cc/docs/user-guide/gps-sources/iphone-app'

const CONNECT_PAGE_PATH = '/connect-ios'
const CONNECT_LINK = `${IOS_APP_SCHEME}://connect`
const CALLBACK_LINK = `${CONNECT_LINK}/callback`
const CODE_PATTERN = /^[A-Za-z0-9_-]{16,64}$/
const CHALLENGE_PATTERN = /^[A-Za-z0-9_-]{43}$/
const STATE_PATTERN = /^[A-Za-z0-9_-]{16,128}$/

/**
 * The address of a GeoPulse server as typed or configured, without a trailing slash, or null when it isn't one.
 * "geo.example.com" becomes https.
 */
export const normalizeServerAddress = (text) => {
  const trimmed = String(text || '').trim()
  if (!trimmed) return null
  let url
  try {
    url = new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(trimmed) ? trimmed : `https://${trimmed}`)
  } catch {
    return null
  }
  if (!['http:', 'https:'].includes(url.protocol) || !url.hostname) return null
  if (url.username || url.password || url.search || url.hash) return null
  return `${url.origin}${url.pathname}`.replace(/\/+$/, '')
}

/** An address that means "this computer": a phone can't open it. */
export const isLoopbackAddress = (address) => {
  try {
    const host = new URL(address).hostname.toLowerCase()
    return host === 'localhost' || host.endsWith('.localhost') || host === '[::1]' || host === '0.0.0.0'
      || /^127\.\d+\.\d+\.\d+$/.test(host)
  } catch {
    return false
  }
}

export const isUnencryptedAddress = (address) => String(address || '').startsWith('http://')

/** What the QR code holds. */
export const connectPageUrl = (server, code) => `${server}${CONNECT_PAGE_PATH}#${code}`

/** Opens the app; without a code it signs in through this browser. */
export const appConnectUrl = (server, code = null) => {
  const params = new URLSearchParams({ server })
  if (code) params.set('code', code)
  return `${CONNECT_LINK}?${params}`
}

/** The one-time code of a scanned page, or null. */
export const codeFromFragment = (hash) => {
  const code = String(hash || '').replace(/^#/, '')
  return CODE_PATTERN.test(code) ? code : null
}

/** What the app put in the address of the sign-in window it opened, or null when it is not from the app. */
export const authorizationFromQuery = (query = {}) => {
  const { code_challenge: codeChallenge, state } = query
  return CHALLENGE_PATTERN.test(codeChallenge) && STATE_PATTERN.test(state) ? { codeChallenge, state } : null
}

/** Closes the app's sign-in window with a result. */
export const appCallbackUrl = (params) => `${CALLBACK_LINK}?${new URLSearchParams(params)}`

export const isIphone = (userAgent = globalThis.navigator?.userAgent) => /\b(iPhone|iPod)\b/.test(userAgent || '')
