import { afterEach, describe, expect, it, vi } from 'vitest'
import { motionDuration, prefersReducedMotion } from '$lib/motion'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('motion', () => {
  it('keeps full durations when matchMedia is unavailable', () => {
    vi.stubGlobal('matchMedia', undefined)
    expect(prefersReducedMotion()).toBe(false)
    expect(motionDuration(240)).toBe(240)
  })

  it('keeps full durations when reduced motion does not match', () => {
    vi.stubGlobal('matchMedia', () => ({ matches: false }))
    expect(prefersReducedMotion()).toBe(false)
    expect(motionDuration(240)).toBe(240)
  })

  it('collapses durations when reduced motion matches', () => {
    const matchMedia = vi.fn((query: string) => ({
      matches: query === '(prefers-reduced-motion: reduce)',
    }))
    vi.stubGlobal('matchMedia', matchMedia)
    expect(prefersReducedMotion()).toBe(true)
    expect(motionDuration(240)).toBe(0)
  })
})
