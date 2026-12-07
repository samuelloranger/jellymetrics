import type { ActivityEntry, LiveSession } from './types'

type PosterSubject = Pick<ActivityEntry, 'item_id' | 'item_type' | 'series_id'> | Pick<
  LiveSession,
  'item_id' | 'item_type' | 'series_id'
>

/**
 * Episodes show the series poster. Jellyfin's episode primary image is a frame
 * from the episode, which reads as a random screenshot next to the show title.
 * Series rows and movies keep their own primary image.
 */
export function posterID(item: PosterSubject): string {
  return item.item_type === 'Episode' && item.series_id ? item.series_id : item.item_id
}
