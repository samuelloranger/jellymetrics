/** True when the user asked the system to reduce motion. */
export function prefersReducedMotion(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

/** Svelte JS transition duration that collapses to zero under reduced motion. */
export function motionDuration(ms: number): number {
  return prefersReducedMotion() ? 0 : ms
}
