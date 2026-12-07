import type { QualityExclusion, QualityFinding } from './types'

/**
 * Rows an exclusion removes from the loaded shortlist. A series exclusion
 * covers every episode of that show, including ones loaded later; a movie
 * exclusion covers only itself.
 */
export function dropExcluded(items: QualityFinding[], exclusion: QualityExclusion): QualityFinding[] {
  return items.filter((row) =>
    exclusion.kind === 'series' ? row.series_id !== exclusion.target_id : row.item_id !== exclusion.target_id,
  )
}
