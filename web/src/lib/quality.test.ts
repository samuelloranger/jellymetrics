import { describe, expect, it } from 'vitest'
import { dropExcluded } from './quality'
import type { QualityFinding } from './types'

function finding(overrides: Partial<QualityFinding>): QualityFinding {
  return {
    id: 'f',
    item_id: 'item',
    item_name: 'Title',
    item_type: 'Movie',
    series_name: '',
    series_id: '',
    reason: 'reason',
    confidence: 'high',
    score: 90,
    facts: {},
    ...overrides,
  }
}

describe('dropExcluded', () => {
  const episodes = [
    finding({ id: 'ep-1', item_id: 'ep-1', item_type: 'Episode', series_name: 'Show', series_id: 'series-1' }),
    finding({ id: 'ep-2', item_id: 'ep-2', item_type: 'Episode', series_name: 'Show', series_id: 'series-1' }),
    finding({ id: 'ep-3', item_id: 'ep-3', item_type: 'Episode', series_name: 'Other', series_id: 'series-2' }),
    finding({ id: 'movie', item_id: 'movie' }),
  ]

  it('drops every episode of an ignored show and leaves the rest', () => {
    const left = dropExcluded(episodes, { kind: 'series', target_id: 'series-1', label: 'Show' })
    expect(left.map((row) => row.id)).toEqual(['ep-3', 'movie'])
  })

  it('drops only the ignored movie', () => {
    const left = dropExcluded(episodes, { kind: 'item', target_id: 'movie', label: 'Movie' })
    expect(left.map((row) => row.id)).toEqual(['ep-1', 'ep-2', 'ep-3'])
  })
})
