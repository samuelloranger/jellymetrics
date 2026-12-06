// Cache policy shared by the service worker and its unit tests.
//
// Hard rules from docs/architecture.md:
// - /api/* is never cached, including the image proxy and "no-store" responses.
// - Only same-origin static build output is cacheable.
// - Navigations fall back to a precached offline page, never to API data.

export const OFFLINE_FALLBACK_URL = '/offline.html'

/** App-shell files that are precached but are not content-hashed. */
export const SHELL_FILES: readonly string[] = [
  '/index.html',
  '/offline.html',
  '/manifest.webmanifest',
  '/favicon.svg',
  '/icons/icon-192.png',
  '/icons/icon-512.png',
  '/icons/maskable-512.png',
  '/icons/apple-touch-icon.png',
]

const HASHED_ASSET = /^\/assets\/.+-[A-Za-z0-9_-]{6,}\.(?:js|css|woff2?)$/

export function isApiPath(pathname: string): boolean {
  return pathname === '/api' || pathname.startsWith('/api/')
}

export function isPrivateRequest(request: { url: string; method?: string }): boolean {
  let pathname: string
  try {
    pathname = new URL(request.url, 'https://jellymetrics.invalid').pathname
  } catch {
    return true
  }
  if (isApiPath(pathname)) return true
  // State-changing or non-GET requests are never cached.
  if ((request.method ?? 'GET').toUpperCase() !== 'GET') return true
  return false
}

export function isPrecachableShell(pathname: string): boolean {
  return SHELL_FILES.includes(pathname)
}

export function isCacheableStaticAsset(pathname: string): boolean {
  return HASHED_ASSET.test(pathname) || isPrecachableShell(pathname)
}

export type CacheStrategy = 'precache' | 'network-only'

/**
 * Decides the only two strategies this app has. Anything not proven static and
 * same-origin is network-only, so a private response can never be stored.
 */
export function cacheStrategyFor(
  request: { url: string; method?: string },
  sameOrigin = true,
): CacheStrategy {
  if (!sameOrigin) return 'network-only'
  if (isPrivateRequest(request)) return 'network-only'

  let pathname: string
  try {
    pathname = new URL(request.url, 'https://jellymetrics.invalid').pathname
  } catch {
    return 'network-only'
  }
  return isCacheableStaticAsset(pathname) ? 'precache' : 'network-only'
}

/**
 * Navigation fallback: only document navigations get the offline page. An API
 * request must fail to the app's own error state so it can explain itself.
 */
export function offlineFallbackFor(request: { url: string; mode?: string }): string | null {
  let pathname: string
  try {
    pathname = new URL(request.url, 'https://jellymetrics.invalid').pathname
  } catch {
    return null
  }
  if (isApiPath(pathname)) return null
  return request.mode === 'navigate' ? OFFLINE_FALLBACK_URL : null
}
