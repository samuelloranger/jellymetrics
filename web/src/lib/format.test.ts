import { describe, expect, it } from 'vitest'
import { deltaCaption, formatWatchTime, isFullWatch, percentOf, rangeLabel, watchPhrase } from './format'
import type { ActivityEntry } from './types'

describe('percentOf', () => {
  it('returns a share only when there is a whole to divide by', () => {
    expect(percentOf(1, 4)).toBe(25)
    expect(percentOf(0, 4)).toBe(0)
    expect(percentOf(3, 0)).toBeNull()
    expect(percentOf(3, -1)).toBeNull()
    expect(percentOf(Number.NaN, 4)).toBeNull()
  })
})

function watch(overrides: Partial<ActivityEntry>): ActivityEntry {
  return {
    id: 'w1',
    type: 'playback_start',
    user_id: 'u1',
    user_name: 'Alice',
    item_id: 'i1',
    item_name: 'Episode 1',
    item_type: 'Episode',
    series_name: 'Show A',
    series_id: 's1',
    occurred_at: '2026-12-10T20:14:00Z',
    duration_seconds: null,
    source: 'activity_log',
    status: 'unknown',
    ended_at: null,
    runtime_seconds: null,
    furthest_position_seconds: null,
    ...overrides,
  }
}

describe('watchPhrase', () => {
  it('says a watch still playing is in progress', () => {
    expect(watchPhrase(watch({ status: 'in_progress', duration_seconds: 720 }))).toBe(
      'Alice is watching the episode',
    )
  })

  it('says a finished watch finished the episode', () => {
    expect(
      watchPhrase(
        watch({
          status: 'ended',
          duration_seconds: 3500,
          runtime_seconds: 3600,
          furthest_position_seconds: 3550,
        }),
      ),
    ).toBe('Alice finished the episode')
  })

  it('says a partial watch was part of the episode', () => {
    expect(
      watchPhrase(
        watch({
          status: 'ended',
          duration_seconds: 600,
          runtime_seconds: 3600,
          furthest_position_seconds: 650,
        }),
      ),
    ).toBe('Alice watched part of the episode')
  })

  it('does not claim a share when the runtime is unknown', () => {
    expect(watchPhrase(watch({ status: 'ended', duration_seconds: 600 }))).toBe(
      'Alice watched some of the episode',
    )
  })

  it('says a historical play with no observed seconds just played', () => {
    expect(watchPhrase(watch({}))).toBe('Alice played the episode')
    expect(watchPhrase(watch({ status: 'ended', duration_seconds: 0 }))).toBe(
      'Alice played the episode',
    )
  })

  it('keeps the media type in the phrase', () => {
    expect(watchPhrase(watch({ item_type: 'Movie', status: 'in_progress' }))).toBe(
      'Alice is watching the movie',
    )
  })
})

describe('isFullWatch', () => {
  it('needs nearly all of it watched, not just a seek to the end', () => {
    const base = { status: 'ended' as const, runtime_seconds: 3600 }
    expect(isFullWatch(watch({ ...base, duration_seconds: 300, furthest_position_seconds: 3550 }))).toBe(false)
    expect(isFullWatch(watch({ ...base, duration_seconds: 3420, furthest_position_seconds: 3500 }))).toBe(true)
    expect(isFullWatch(watch({ ...base, duration_seconds: 2900, furthest_position_seconds: 3500 }))).toBe(true)
    expect(isFullWatch(watch({ ...base, duration_seconds: null }))).toBe(false)
    expect(isFullWatch(watch({ status: 'ended', duration_seconds: 3500 }))).toBe(false)
  })

  it('never calls a watch finished on credited seconds alone when a position exists', () => {
    // Segment re-watches can credit 95%+ of the runtime while the sampler
    // never saw past halfway.
    const base = { status: 'ended' as const, runtime_seconds: 3600 }
    expect(isFullWatch(watch({ ...base, duration_seconds: 3420, furthest_position_seconds: 1800 }))).toBe(false)
    expect(isFullWatch(watch({ ...base, duration_seconds: 3600, furthest_position_seconds: 1800 }))).toBe(false)
    // No position recorded (imported sessions): credited seconds decide.
    expect(isFullWatch(watch({ ...base, duration_seconds: 3420, furthest_position_seconds: null }))).toBe(true)
  })
})

describe('rangeLabel', () => {
  it('names every preset the API accepts', () => {
    expect(rangeLabel('7d')).toBe('Last 7 days')
    expect(rangeLabel('12m')).toBe('Last 12 months')
    expect(rangeLabel('all')).toBe('All time')
    expect(rangeLabel('custom')).toBe('Custom range')
  })
})

describe('deltaCaption', () => {
  it('signs the change, says same when flat, and stays silent without a previous', () => {
    expect(deltaCaption(42, 30)).toBe('+12 vs previous period')
    expect(deltaCaption(1000, 1500)).toBe('−500 vs previous period')
    expect(deltaCaption(7, 7)).toBe('same as previous period')
    expect(deltaCaption(7, null)).toBeNull()
    expect(deltaCaption(7, undefined)).toBeNull()
    // Watch-time deltas format as durations, not raw seconds.
    expect(deltaCaption(7200, 3600, formatWatchTime)).toBe('+1 h vs previous period')
  })
})
