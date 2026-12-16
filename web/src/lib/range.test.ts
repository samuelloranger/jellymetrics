import { describe, expect, it } from 'vitest'
import { formatDay } from './format'
import {
  isValidCustom,
  presetSelection,
  sameSelection,
  selectionBounds,
  selectionLabel,
  selectionParams,
} from './range'

describe('selectionParams', () => {
  it('sends presets as ?range= including 12m and all', () => {
    expect(selectionParams(presetSelection('12m'))).toEqual({ range: '12m' })
    expect(selectionParams(presetSelection('all'))).toEqual({ range: 'all' })
  })

  it('sends custom dates as whole-local-day instants with an inclusive end', () => {
    const params = selectionParams({ kind: 'custom', from: '2026-11-01', to: '2026-11-30' })
    expect(params.from).toBe(new Date(2026, 10, 1).toISOString())
    expect(params.to).toBe(new Date(2026, 11, 1).toISOString())
  })
})

describe('selectionBounds', () => {
  const now = new Date('2026-12-06T12:00:00Z')

  it('maps presets to absolute windows, 12m by calendar year', () => {
    expect(selectionBounds(presetSelection('7d'), now).from).toBe(
      new Date(now.getTime() - 7 * 86_400_000).toISOString(),
    )
    expect(selectionBounds(presetSelection('12m'), now).from).toBe(
      new Date(now.getFullYear() - 1, now.getMonth(), now.getDate(), now.getHours()).toISOString(),
    )
    expect(selectionBounds(presetSelection('all'), now).from).toBe(new Date(0).toISOString())
  })
})

describe('isValidCustom', () => {
  it('accepts a single day and ordered pairs, rejects reversed or malformed', () => {
    expect(isValidCustom('2026-11-01', '2026-11-01')).toBe(true)
    expect(isValidCustom('2026-11-01', '2026-11-30')).toBe(true)
    expect(isValidCustom('2026-11-30', '2026-11-01')).toBe(false)
    expect(isValidCustom('', '2026-11-01')).toBe(false)
    expect(isValidCustom('2026-13-01', '2026-11-01')).toBe(false)
    expect(isValidCustom('2026-02-30', '2026-11-01')).toBe(false)
  })
})

describe('sameSelection and selectionLabel', () => {
  it('compares presets and custom pairs by value', () => {
    expect(sameSelection(presetSelection('7d'), presetSelection('7d'))).toBe(true)
    expect(sameSelection(presetSelection('7d'), presetSelection('30d'))).toBe(false)
    expect(
      sameSelection(
        { kind: 'custom', from: '2026-11-01', to: '2026-11-30' },
        { kind: 'custom', from: '2026-11-01', to: '2026-11-30' },
      ),
    ).toBe(true)
    expect(sameSelection(presetSelection('all'), { kind: 'custom', from: '2026-01-01', to: '2026-12-31' })).toBe(
      false,
    )
  })

  it('labels presets and custom spans readably', () => {
    expect(selectionLabel(presetSelection('12m'))).toBe('Last 12 months')
    expect(selectionLabel(presetSelection('all'))).toBe('All time')
    // The label ends on the picked (inclusive) end date, not the exclusive
    // following midnight the params send.
    expect(selectionLabel({ kind: 'custom', from: '2026-11-01', to: '2026-11-30' })).toBe(
      `${formatDay(new Date(2026, 10, 1).toISOString())} – ${formatDay(new Date(2026, 10, 30).toISOString())}`,
    )
  })
})
