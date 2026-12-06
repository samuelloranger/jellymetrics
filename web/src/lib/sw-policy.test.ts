import { describe, expect, it } from 'vitest'
import {
  OFFLINE_FALLBACK_URL,
  SHELL_FILES,
  cacheStrategyFor,
  isApiPath,
  isCacheableStaticAsset,
  isPrivateRequest,
  offlineFallbackFor,
} from './sw-policy'

const origin = 'https://jellymetrics.lan'

describe('service worker API exclusion', () => {
  it('recognizes every API path, including the image proxy', () => {
    expect(isApiPath('/api')).toBe(true)
    expect(isApiPath('/api/')).toBe(true)
    expect(isApiPath('/api/v1/overview')).toBe(true)
    expect(isApiPath('/api/v1/setup/status')).toBe(true)
    expect(isApiPath('/api/v1/images/item/abc/primary')).toBe(true)
    expect(isApiPath('/api/v1/images/user/abc/primary')).toBe(true)
    expect(isApiPath('/overview')).toBe(false)
    expect(isApiPath('/apix/v1')).toBe(false)
  })

  it('marks API and state-changing requests as private', () => {
    expect(isPrivateRequest({ url: `${origin}/api/v1/settings` })).toBe(true)
    expect(isPrivateRequest({ url: `${origin}/api/v1/images/item/1/primary` })).toBe(true)
    expect(isPrivateRequest({ url: `${origin}/api/v1/sync`, method: 'POST' })).toBe(true)
    expect(isPrivateRequest({ url: `${origin}/assets/app-abcdef12.js` })).toBe(false)
  })

  it('never chooses a cache strategy for API or private responses', () => {
    for (const url of [
      '/api/v1/overview?range=7d',
      '/api/v1/activity?cursor=abc',
      '/api/v1/quality',
      '/api/v1/images/item/abc/primary?maxWidth=480',
      '/api/v1/setup/status',
      '/api/v1/sync/status',
    ]) {
      expect(cacheStrategyFor({ url: `${origin}${url}` })).toBe('network-only')
    }
    expect(cacheStrategyFor({ url: `${origin}/api/v1/sync`, method: 'POST' })).toBe('network-only')
  })

  it('only precaches same-origin hashed assets and the fixed app shell', () => {
    expect(cacheStrategyFor({ url: `${origin}/assets/index-Bx1a2b3c.js` })).toBe('precache')
    expect(cacheStrategyFor({ url: `${origin}/assets/app-12345678.css` })).toBe('precache')
    expect(cacheStrategyFor({ url: `${origin}/assets/inter-latin-wght-normal-AbCdEf12.woff2` })).toBe(
      'precache',
    )
    expect(cacheStrategyFor({ url: `${origin}/index.html` })).toBe('precache')

    // Unhashed, unknown, or cross-origin files are not proven static.
    expect(cacheStrategyFor({ url: `${origin}/main.js` })).toBe('network-only')
    expect(cacheStrategyFor({ url: `${origin}/overview` })).toBe('network-only')
    expect(cacheStrategyFor({ url: 'https://cdn.example.com/assets/app-12345678.js' }, false)).toBe(
      'network-only',
    )
  })

  it('keeps private and unknown requests out of the static allowlist', () => {
    expect(isCacheableStaticAsset('/api/v1/overview')).toBe(false)
    expect(isCacheableStaticAsset('/icons/user-avatar-12345678.png')).toBe(false)
    expect(isCacheableStaticAsset('/assets/index-Bx1a2b3c.js')).toBe(true)
    expect(SHELL_FILES).toContain('/offline.html')
  })

  it('only falls back to the offline page for document navigations', () => {
    expect(offlineFallbackFor({ url: `${origin}/activity`, mode: 'navigate' })).toBe(
      OFFLINE_FALLBACK_URL,
    )
    expect(offlineFallbackFor({ url: `${origin}/overview`, mode: 'navigate' })).toBe('/offline.html')
    expect(offlineFallbackFor({ url: `${origin}/api/v1/overview`, mode: 'navigate' })).toBeNull()
    expect(offlineFallbackFor({ url: `${origin}/api/v1/images/item/1/primary` })).toBeNull()
    expect(offlineFallbackFor({ url: `${origin}/assets/app-12345678.js`, mode: 'cors' })).toBeNull()
  })
})
