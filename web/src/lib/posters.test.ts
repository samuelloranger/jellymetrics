import { describe, expect, it } from 'vitest'
import { posterID } from './posters'

describe('posterID', () => {
  it('uses the series poster for an episode', () => {
    expect(posterID({ item_id: 'ep-1', item_type: 'Episode', series_id: 'series-1' })).toBe('series-1')
  })

  it('keeps the item poster for a movie', () => {
    expect(posterID({ item_id: 'movie-1', item_type: 'Movie', series_id: '' })).toBe('movie-1')
  })

  it('falls back to the item when an episode has no series id', () => {
    expect(posterID({ item_id: 'ep-2', item_type: 'Episode', series_id: '' })).toBe('ep-2')
  })
})
