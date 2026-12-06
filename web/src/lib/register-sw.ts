import { writable } from 'svelte/store'

export type UpdateState = {
  needRefresh: boolean
  offlineReady: boolean
}

export const updateState = writable<UpdateState>({ needRefresh: false, offlineReady: false })

type UpdateServiceWorker = (reload?: boolean) => Promise<void>
let updateServiceWorker: UpdateServiceWorker | null = null

/**
 * Registers the service worker and routes its two events into the UI. The PWA
 * virtual module is imported lazily so the shell (and its tests) never depend on
 * the generated registration shim.
 */
export async function initServiceWorker(): Promise<void> {
  if (typeof window === 'undefined' || !('serviceWorker' in navigator)) return
  const { registerSW } = await import('virtual:pwa-register')

  updateServiceWorker = registerSW({
    immediate: true,
    onNeedRefresh() {
      updateState.update((state) => ({ ...state, needRefresh: true }))
    },
    onOfflineReady() {
      updateState.update((state) => ({ ...state, offlineReady: true }))
    },
  })
}

/** Applies the waiting service worker and reloads once. */
export function applyUpdate(): void {
  void updateServiceWorker?.(true)
}

/** Keeps the old worker for this session; the prompt returns next launch. */
export function dismissUpdate(): void {
  updateState.update((state) => ({ ...state, needRefresh: false }))
}

/** Hides the one-time "ready offline" note without touching the worker. */
export function dismissOfflineReady(): void {
  updateState.update((state) => ({ ...state, offlineReady: false }))
}
