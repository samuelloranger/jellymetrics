import { describe, expect, it } from 'vitest'
import { percentOf } from './format'

describe('percentOf', () => {
  it('returns a share only when there is a whole to divide by', () => {
    expect(percentOf(1, 4)).toBe(25)
    expect(percentOf(0, 4)).toBe(0)
    expect(percentOf(3, 0)).toBeNull()
    expect(percentOf(3, -1)).toBeNull()
    expect(percentOf(Number.NaN, 4)).toBeNull()
  })
})
