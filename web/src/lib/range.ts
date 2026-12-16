import { formatDay, rangeLabel } from './format'
import type { Range, RangeSelection } from './types'

export function presetSelection(range: Range): RangeSelection {
  return { kind: 'preset', range }
}

export function sameSelection(a: RangeSelection, b: RangeSelection): boolean {
  if (a.kind !== b.kind) return false
  if (a.kind === 'preset' && b.kind === 'preset') return a.range === b.range
  if (a.kind === 'custom' && b.kind === 'custom') return a.from === b.from && a.to === b.to
  return false
}

/** Local YYYY-MM-DD to a Date at local midnight; null when malformed. */
function startOfDay(date: string): Date | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date)
  if (!match) return null
  const parsed = new Date(Number(match[1]), Number(match[2]) - 1, Number(match[3]))
  // Reject rollover dates like 2026-02-30 (which Date silently moves to Mar).
  if (
    Number.isNaN(parsed.getTime()) ||
    parsed.getFullYear() !== Number(match[1]) ||
    parsed.getMonth() !== Number(match[2]) - 1 ||
    parsed.getDate() !== Number(match[3])
  ) {
    return null
  }
  return parsed
}

export function isValidCustom(from: string, to: string): boolean {
  if (startOfDay(from) === null || startOfDay(to) === null) return false
  // YYYY-MM-DD sorts lexicographically; the end date is inclusive, so equal
  // bounds are a valid single day.
  return from <= to
}

/**
 * Query params for the range-scoped report endpoints. A preset travels as
 * ?range=; a custom window as ?from=&to= instants spanning whole local days
 * (the end date inclusive, so `to` is the following midnight).
 */
export function selectionParams(
  selection: RangeSelection,
): Record<string, string | undefined> {
  if (selection.kind === 'preset') return { range: selection.range }
  const from = startOfDay(selection.from)
  const toDay = startOfDay(selection.to)
  if (!from || !toDay) return {}
  const to = new Date(toDay)
  to.setDate(to.getDate() + 1)
  return { from: from.toISOString(), to: to.toISOString() }
}

/**
 * Absolute bounds for /activity, which takes from/to only. Mirrors the
 * server windows: calendar year for 12m, the epoch for all-time.
 */
export function selectionBounds(
  selection: RangeSelection,
  now: Date = new Date(),
): { from: string; to: string } {
  if (selection.kind === 'custom') {
    const params = selectionParams(selection)
    return { from: params.from ?? now.toISOString(), to: params.to ?? now.toISOString() }
  }
  const to = now
  switch (selection.range) {
    case '7d':
      return { from: new Date(to.getTime() - 7 * 86_400_000).toISOString(), to: to.toISOString() }
    case '30d':
      return { from: new Date(to.getTime() - 30 * 86_400_000).toISOString(), to: to.toISOString() }
    case '90d':
      return { from: new Date(to.getTime() - 90 * 86_400_000).toISOString(), to: to.toISOString() }
    case '12m': {
      const from = new Date(to)
      from.setFullYear(from.getFullYear() - 1)
      return { from: from.toISOString(), to: to.toISOString() }
    }
    case 'all':
      return { from: new Date(0).toISOString(), to: to.toISOString() }
  }
}

export function selectionLabel(selection: RangeSelection): string {
  if (selection.kind === 'preset') return rangeLabel(selection.range)
  // Label the days the user picked: the end date is inclusive, unlike the
  // exclusive `to` instant selectionParams sends.
  const fromDate = startOfDay(selection.from)
  const toDate = startOfDay(selection.to)
  const from = fromDate ? formatDay(fromDate.toISOString()) : selection.from
  const to = toDate ? formatDay(toDate.toISOString()) : selection.to
  return `${from} – ${to}`
}
