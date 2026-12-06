/// <reference lib="webworker" />
import { cleanupOutdatedCaches, matchPrecache, precacheAndRoute } from 'workbox-precaching'
import { createHandlerBoundToURL } from 'workbox-precaching'
import { NavigationRoute, registerRoute, setCatchHandler } from 'workbox-routing'
import { isPrivateRequest, offlineFallbackFor } from './lib/sw-policy'

declare let self: ServiceWorkerGlobalScope

// The injected manifest contains Vite's content-hashed assets plus the fixed
// app-shell files. It never contains /api/* (see scripts/verify-build.mjs).
precacheAndRoute(self.__WB_MANIFEST)
cleanupOutdatedCaches()

// SPA navigations are answered from the precached shell. There is deliberately
// no runtime cache route: a private API response has nowhere to be stored.
registerRoute(new NavigationRoute(createHandlerBoundToURL('index.html')))

// Last resort when the shell itself is unavailable (for example a partially
// evicted cache): show the offline page instead of a network error. API and
// other private requests never reach this fallback, so the app keeps its own
// honest error states.
setCatchHandler(async ({ request }) => {
  if (isPrivateRequest({ url: request.url, method: request.method })) return Response.error()
  const fallback = offlineFallbackFor({ url: request.url, mode: request.mode })
  if (!fallback) return Response.error()
  try {
    return (await matchPrecache(fallback)) ?? Response.error()
  } catch {
    return Response.error()
  }
})

// The update prompt owns activation: a waiting worker only takes over when the
// user accepts the new version (vite-plugin-pwa sends SKIP_WAITING).
self.addEventListener('message', (event: ExtendableMessageEvent) => {
  if (event.data && event.data.type === 'SKIP_WAITING') void self.skipWaiting()
})

self.addEventListener('activate', (event: ExtendableEvent) => {
  event.waitUntil(self.clients.claim())
})
