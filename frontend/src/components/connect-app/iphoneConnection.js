import { STALE_AFTER_MS } from '@/components/location-sources/locationSourceStatus'

/** The name the app gives the API token it uploads with (`AccountModel.ingestTokenName` in the iOS app). */
export const IPHONE_TOKEN_NAME = 'GeoPulse iPhone app'

const lastUsed = (token) => {
  const millis = Date.parse(token.lastUsedAt)
  return Number.isNaN(millis) ? null : millis
}

/**
 * What the user's active upload tokens say about their iPhones:
 * - `none`: no phone is connected
 * - `waiting`: connected, but it never used its token
 * - `active`: at least one was in contact lately; `phones` counts those
 * - `silent`: none was for as long as makes any other location source stale
 *
 * A phone whose app was deleted leaves its token behind, so only phones in contact are counted.
 */
export function describeIphoneConnection(tokens, { now = Date.now() } = {}) {
  const phones = (tokens || []).filter(token => token.name === IPHONE_TOKEN_NAME)
  if (!phones.length) return { state: 'none', phones: 0, lastContactAt: null }

  const newest = phones.filter(token => lastUsed(token) !== null).sort((a, b) => lastUsed(b) - lastUsed(a))[0]
  if (!newest) return { state: 'waiting', phones: 0, lastContactAt: null }

  const active = phones.filter(token => lastUsed(token) !== null && now - lastUsed(token) <= STALE_AFTER_MS).length
  return { state: active ? 'active' : 'silent', phones: active, lastContactAt: newest.lastUsedAt }
}
