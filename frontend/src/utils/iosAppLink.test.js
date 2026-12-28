import { describe, expect, it } from 'vitest'
import {
  appCallbackUrl, appConnectUrl, authorizationFromQuery, codeFromFragment, connectPageUrl, isIphone, isLoopbackAddress,
  isUnencryptedAddress, normalizeServerAddress
} from './iosAppLink'

const CODE = 'k3J9xQ2mP7_abc-DEF012345678901234'
const CHALLENGE = 'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM'

describe('iosAppLink', () => {
  it.each([
    ['https://geo.example.com', 'https://geo.example.com'],
    ['https://geo.example.com/', 'https://geo.example.com'],
    [' geo.example.com ', 'https://geo.example.com'],
    ['http://192.168.1.5:5555', 'http://192.168.1.5:5555'],
    ['https://example.com/geopulse/', 'https://example.com/geopulse'],
  ])('accepts %s', (typed, expected) => {
    expect(normalizeServerAddress(typed)).toBe(expected)
  })

  it.each(['', 'https://', 'ftp://example.com', 'javascript:alert(1)', 'https://me:secret@example.com',
    'https://example.com/?a=1', 'https://example.com/#x'])('refuses %s', (typed) => {
    expect(normalizeServerAddress(typed)).toBeNull()
  })

  it('knows addresses a phone cannot reach', () => {
    for (const address of ['http://localhost:5555', 'http://127.0.0.1', 'http://127.1.2.3:80', 'http://[::1]:5555']) {
      expect(isLoopbackAddress(address), address).toBe(true)
    }
    for (const address of ['http://192.168.1.5', 'https://localhost.example.com', 'https://geo.example.com']) {
      expect(isLoopbackAddress(address), address).toBe(false)
    }
    expect(isUnencryptedAddress('http://192.168.1.5')).toBe(true)
    expect(isUnencryptedAddress('https://geo.example.com')).toBe(false)
  })

  it('keeps the code out of the request of the scanned page and reads it back', () => {
    const url = new URL(connectPageUrl('https://example.com/geopulse', CODE))

    expect(url.pathname).toBe('/geopulse/connect-ios')
    expect(url.search).toBe('')
    expect(codeFromFragment(url.hash)).toBe(CODE)
    expect(codeFromFragment('')).toBeNull()
    expect(codeFromFragment('#short')).toBeNull()
    expect(codeFromFragment('#<script>alert(1)</script>')).toBeNull()
  })

  it('builds the app links', () => {
    const link = new URL(appConnectUrl('http://192.168.1.5:5555', CODE))
    expect(link.protocol).toBe('geopulse:')
    expect(link.searchParams.get('server')).toBe('http://192.168.1.5:5555')
    expect(link.searchParams.get('code')).toBe(CODE)
    expect(appConnectUrl('https://geo.example.com')).toBe('geopulse://connect?server=https%3A%2F%2Fgeo.example.com')
    expect(appCallbackUrl({ code: 'a', state: 'b' })).toBe('geopulse://connect/callback?code=a&state=b')
  })

  it('takes an authorization only in the form the app sends', () => {
    expect(authorizationFromQuery({ code_challenge: CHALLENGE, state: 'abcdefghijklmnop' }))
      .toEqual({ codeChallenge: CHALLENGE, state: 'abcdefghijklmnop' })
    expect(authorizationFromQuery({})).toBeNull()
    expect(authorizationFromQuery({ code_challenge: CHALLENGE })).toBeNull()
    expect(authorizationFromQuery({ code_challenge: 'short', state: 'abcdefghijklmnop' })).toBeNull()
  })

  it('tells an iPhone from other devices', () => {
    expect(isIphone('Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) AppleWebKit/605.1.15')).toBe(true)
    expect(isIphone('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15')).toBe(false)
  })
})
