import { STALE_AFTER_MS } from '@/components/location-sources/locationSourceStatus'

const lastUsed = (token) => {
  const millis = Date.parse(token.lastUsedAt)
  return Number.isNaN(millis) ? 0 : millis
}

/** The newest active token of each iPhone, by the device id the server saw the app use it with. */
const phoneTokens = (tokens) => {
  const phones = new Map()
  for (const token of tokens || []) {
    if (!token.appDeviceId || token.status !== 'ACTIVE') continue
    const known = phones.get(token.appDeviceId)
    if (!known || lastUsed(token) > lastUsed(known)) phones.set(token.appDeviceId, token)
  }
  return [...phones.values()].sort((a, b) => lastUsed(b) - lastUsed(a))
}

/**
 * What the user's API tokens say about their iPhones. The token's name doesn't matter.
 * - `none`: no phone is connected
 * - `active`: at least one was in contact lately; `phones` counts those
 * - `silent`: none was for as long as makes any other location source stale
 *
 * A phone whose app was deleted leaves its token behind, so only phones in contact are counted.
 */
export function describeIphoneConnection(tokens, { now = Date.now() } = {}) {
  const phones = phoneTokens(tokens)
  if (!phones.length) return { state: 'none', phones: 0, lastContactAt: null }
  const active = phones.filter(token => now - lastUsed(token) <= STALE_AFTER_MS).length
  return { state: active ? 'active' : 'silent', phones: active, lastContactAt: phones[0].lastUsedAt }
}
