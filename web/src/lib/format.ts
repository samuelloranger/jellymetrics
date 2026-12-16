import type { ActivityEntry, Coverage } from './types'

const numberFormat = new Intl.NumberFormat('en-US')

export function formatCount(value: number): string {
  return numberFormat.format(value)
}

/** Watch time in whole hours and minutes, never inferred. */
export function formatWatchTime(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined) return '—'
  if (seconds < 60) return `${numberFormat.format(Math.round(seconds))} s`
  const totalMinutes = Math.round(seconds / 60)
  const hours = Math.floor(totalMinutes / 60)
  const minutes = totalMinutes % 60
  if (hours === 0) return `${minutes} min`
  if (minutes === 0) return `${hours} h`
  return `${hours} h ${minutes} min`
}

/** Per-play duration for live-observed entries only. */
export function formatDuration(seconds: number | null): string {
  if (seconds === null) return 'duration not observed'
  return formatWatchTime(seconds)
}

export function formatPercent(value: number | null | undefined): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—'
  const rounded = Math.round(value * 10) / 10
  return `${rounded}%`
}

/** Share of a whole as a percentage, or null when there is nothing to divide by. */
export function percentOf(part: number, whole: number): number | null {
  if (!Number.isFinite(part) || !Number.isFinite(whole) || whole <= 0) return null
  return (part / whole) * 100
}

/** Display label for a Jellyfin playback method. */
export function methodLabel(method: string): string {
  switch (method) {
    case 'DirectPlay':
      return 'Direct play'
    case 'DirectStream':
      return 'Direct stream'
    case 'Transcode':
      return 'Transcode'
    case 'Unknown':
      return 'Unknown method'
    default:
      return method
  }
}

export function formatDateTime(iso: string | undefined | null): string {
  if (!iso) return '—'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return '—'
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(date)
}

export function formatDay(iso: string | undefined | null): string {
  if (!iso) return '—'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return '—'
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' }).format(date)
}

/** Local clock only, e.g. "5:59 PM", for compact metric values. */
export function formatClock(iso: string | undefined | null): string {
  if (!iso) return '—'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return '—'
  return new Intl.DateTimeFormat(undefined, { timeStyle: 'short' }).format(date)
}

/** Local day as "Today", "Yesterday", or a medium date, without the clock. */
export function formatDayRelative(iso: string | undefined | null): string {
  if (!iso) return '—'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return '—'
  const days = Math.round((startOfLocalDay(new Date()) - startOfLocalDay(date)) / 86_400_000)
  if (days === 0) return 'Today'
  if (days === 1) return 'Yesterday'
  return formatDay(iso)
}

function startOfLocalDay(date: Date): number {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime()
}

/**
 * Whether an observed watch covered (nearly) the whole item. Both signals come
 * from the sampler — seconds credited and furthest position reached — so a
 * seek to the credits after a few minutes never reads as a full watch, and a
 * resume into the last minutes never reads as one either. Credited seconds
 * alone never suffice when a furthest position exists: segment re-watches can
 * sum to the full runtime without the sampler ever seeing the second half.
 * The credited-only path is for imported sessions (JellyGlance) that recorded
 * a duration but no positions.
 */
export function isFullWatch(item: ActivityEntry): boolean {
  const runtime = item.runtime_seconds
  const watched = item.duration_seconds
  if (!runtime || runtime <= 0 || watched === null) return false
  const furthest = item.furthest_position_seconds
  if (furthest !== null) {
    return furthest >= runtime * 0.95 && watched >= runtime * 0.8
  }
  return watched >= runtime * 0.95
}

function watchNoun(item: ActivityEntry): string {
  switch (item.item_type) {
    case 'Episode':
      return 'episode'
    case 'Movie':
      return 'movie'
    default:
      return 'playback'
  }
}

/**
 * One natural sentence per watch, replacing the old started/stopped pair:
 * still playing, finished, watched part of it, or just played (when nothing
 * was observed). Unknown-runtime partial watches say "some of" rather than
 * claiming a share the sampler never measured.
 */
export function watchPhrase(item: ActivityEntry): string {
  const noun = watchNoun(item)
  const who = item.user_name
  if (item.status === 'in_progress') return `${who} is watching the ${noun}`
  if (item.status === 'ended' && item.duration_seconds !== null && item.duration_seconds > 0) {
    if (isFullWatch(item)) return `${who} finished the ${noun}`
    if (item.runtime_seconds) return `${who} watched part of the ${noun}`
    return `${who} watched some of the ${noun}`
  }
  return `${who} played the ${noun}`
}

/** Local "Today, 8:42 PM" style label used in activity rows. */
export function formatWhen(iso: string | undefined | null): string {
  if (!iso) return '—'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return '—'
  return `${formatDayRelative(iso)}, ${formatClock(iso)}`
}

export const WEEKDAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'] as const
export const WEEKDAYS_LONG = [
  'Monday',
  'Tuesday',
  'Wednesday',
  'Thursday',
  'Friday',
  'Saturday',
  'Sunday',
] as const

export function weekdayLabel(weekday: number): string {
  return WEEKDAYS[weekday - 1] ?? '—'
}

export function weekdayLong(weekday: number): string {
  return WEEKDAYS_LONG[weekday - 1] ?? '—'
}

export function hourLabel(hour: number): string {
  return `${String(hour).padStart(2, '0')}:00`
}

export function initialOf(name: string): string {
  const trimmed = name.trim()
  if (trimmed === '') return '?'
  const first = Array.from(trimmed)[0] ?? '?'
  return first.toUpperCase()
}

export function coverageLines(coverage: Coverage | undefined): string[] {
  if (!coverage) return []
  const lines: string[] = []
  switch (coverage.history_status) {
    case 'observed_range':
      lines.push('Play history covers the imported activity-log range.')
      break
    case 'partial':
      lines.push('Play history has gaps inside the imported range.')
      break
    case 'prospective_only':
      lines.push('Play history starts at tracking start; earlier plays are not imported.')
      break
    case 'unsupported':
      lines.push('This server does not expose playable history, so only new plays are counted.')
      break
  }
  switch (coverage.watch_time_status) {
    case 'tracked':
      lines.push('Watch time is observed from live sessions.')
      break
    case 'partial':
      lines.push('Watch time is only partially observed; missing sessions are not estimated.')
      break
    case 'not_tracked':
      lines.push('Watch time is not tracked yet; play counts are complete for the covered range.')
      break
  }
  return lines
}

export function coverageRange(coverage: Coverage | undefined): string {
  if (!coverage?.history_from && !coverage?.history_to) return ''
  if (coverage.history_from && coverage.history_to) {
    return `${formatDay(coverage.history_from)} – ${formatDay(coverage.history_to)}`
  }
  return formatDay(coverage.history_from ?? coverage.history_to)
}

export function rangeLabel(range: string): string {
  switch (range) {
    case '7d':
      return 'Last 7 days'
    case '30d':
      return 'Last 30 days'
    case '90d':
      return 'Last 90 days'
    case '12m':
      return 'Last 12 months'
    case 'all':
      return 'All time'
    case 'custom':
      return 'Custom range'
    default:
      return 'Last 7 days'
  }
}

/**
 * Period-over-period caption: "+12 vs previous period", "same as previous
 * period". Null when there is no previous window to compare against.
 */
export function deltaCaption(
  current: number,
  previous: number | null | undefined,
  format: (value: number) => string = formatCount,
): string | null {
  if (previous === null || previous === undefined) return null
  const delta = current - previous
  if (delta === 0) return 'same as previous period'
  const sign = delta > 0 ? '+' : '−'
  return `${sign}${format(Math.abs(delta))} vs previous period`
}
