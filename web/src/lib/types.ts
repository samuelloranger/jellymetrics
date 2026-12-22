// DTOs from docs/api-contract.md. snake_case is intentional: these mirror the
// wire format exactly, so no browser-side mapping layer can drift from it.

export type Range = '7d' | '30d' | '90d' | '12m' | 'all'

// A report window is either a preset or an explicit pair of local dates
// (YYYY-MM-DD). Custom windows travel as from/to RFC3339 instants; see
// lib/range.ts for the conversion.
export type RangeSelection =
  | { kind: 'preset'; range: Range }
  | { kind: 'custom'; from: string; to: string }

export type SetupStatus = {
  setup_required: boolean
  setup_complete: boolean
  server_version?: string
  tracking_started_at?: string
}

export type SetupRequest = {
  bootstrap_code: string
  jellyfin_url: string
  api_key: string
  timezone: string
}

export type SetupResponse = {
  ok: boolean
  setup_required: boolean
  import_started: boolean
  server_version: string
}

export type Coverage = {
  history_from?: string
  history_to?: string
  history_status: 'observed_range' | 'partial' | 'prospective_only' | 'unsupported'
  watch_time_status: 'not_tracked' | 'partial' | 'tracked'
}

export type PodiumEntry = {
  user_id: string
  user_name: string
  plays: number
  observed_watch_seconds: number | null
}

export type ActivityEntry = {
  id: string
  type: 'playback_start' | 'playback_stop'
  user_id: string
  user_name: string
  item_id: string
  item_name: string
  item_type: string
  series_name: string
  series_id: string
  occurred_at: string
  duration_seconds: number | null
  source: 'activity_log' | 'live'
  // One row per watch: still playing, ended with observed seconds, or unknown
  // (historical play with no observed session). Runtime/furthest position let
  // the feed say "finished" vs "watched part of it" from sampler evidence.
  status: 'in_progress' | 'ended' | 'unknown'
  ended_at: string | null
  runtime_seconds: number | null
  furthest_position_seconds: number | null
}

export type OverviewResponse = {
  range: string
  generated_at: string
  freshness: {
    catalog_synced_at?: string
    activity_polled_at?: string
    history_import_status: 'not_started' | 'running' | 'complete' | 'failed'
    live_tracking_started_at?: string
  }
  coverage: Coverage
  metrics: {
    plays: number
    observed_watch_seconds: number
    active_viewers: number
    // Previous equal-length window; null for all-time and when it starts before the known history.
    previous: {
      plays: number
      observed_watch_seconds: number | null
      active_viewers: number
      from: string
      to: string
    } | null
  }
  podium: PodiumEntry[]
  recent_activity: ActivityEntry[]
  quality: { open_count: number }
}

export type ActivityResponse = {
  items: ActivityEntry[]
  next_cursor: string | null
  coverage: Coverage
}

export type PodiumResponse = {
  range: string
  ranking_metric: 'plays' | 'watch_time'
  entries: PodiumEntry[]
  coverage: Coverage
}

export type PeakHourCell = { weekday: number; hour: number; count: number }

export type PeakHoursResponse = {
  range: string
  timezone: string
  cells: PeakHourCell[]
  peak: PeakHourCell | null
  coverage: Coverage
}

export type PlayMethod = 'DirectPlay' | 'DirectStream' | 'Transcode' | 'Unknown'

export type DeviceEntry = {
  device_name: string
  client_name: string
  sessions: number
  observed_watch_seconds: number
}

export type GenreResponse = {
  range: string
  genres: Array<{ genre: string; plays: number }>
  total_plays: number
  coverage: Coverage
}

export type PlayMethodEntry = {
  method: PlayMethod
  sessions: number
  observed_watch_seconds: number
  share_percent: number
}

export type PlaybackUserEntry = {
  user_id: string
  user_name: string
  transcoded_seconds: number
  observed_watch_seconds: number
}

export type TitleEntry = {
  // Group key and poster target: the series id for episodes grouped by
  // their show, the item id for movies.
  id: string
  name: string
  series_id: string
  item_type: string
  plays: number
  unique_viewers: number
  observed_watch_seconds: number | null
}

export type TopTitlesResponse = {
  range: string
  titles: TitleEntry[]
  total_plays: number
  coverage: Coverage
}

export type PlaybackResponse = {
  range: string
  methods: PlayMethodEntry[]
  devices: DeviceEntry[]
  users: PlaybackUserEntry[]
  coverage: Coverage
}

export type UserDetailResponse = {
  range: string
  user: { user_id: string; user_name: string }
  metrics: {
    plays: number
    observed_watch_seconds: number
    active_days: number
    last_watched_at?: string
  }
  series: Array<{ name: string; plays: number }>
  genres: Array<{ genre: string; plays: number }>
  devices: DeviceEntry[]
  play_methods: Array<{
    method: PlayMethod
    sessions: number
    observed_watch_seconds: number
  }>
  peak_hour: number | null
  recent_activity: ActivityEntry[]
  coverage: Coverage
}

export type CatalogResponse = {
  total_items: number
  by_type: Array<{ type: string; count: number }>
  by_resolution: Array<{ resolution: string; count: number }>
  metadata_coverage: {
    resolution_known_percent: number
    bitrate_known_percent: number
  }
  last_synced_at?: string
}

export type QualityFinding = {
  id: string
  item_id: string
  item_name: string
  item_type: string
  series_name: string
  series_id: string
  reason: string
  confidence: 'low' | 'medium' | 'high'
  score: number
  facts: {
    width?: number
    height?: number
    bitrate?: number
    codec?: string
    container?: string
  }
  poster_url?: string
}

export type QualityExclusion = {
  kind: 'item' | 'series'
  target_id: string
  label: string
}

export type QualityResponse = {
  items: QualityFinding[]
  exclusions: QualityExclusion[]
  next_cursor: string | null
}

export type HistoryStatus = {
  source: 'jellyfin_activity_log'
  status: 'not_started' | 'running' | 'complete' | 'failed'
  imported_count: number
  oldest_entry_at?: string
  newest_entry_at?: string
  last_polled_at?: string
  tracking_started_at?: string
  last_error?: string
  gaps: Array<{ from: string; to: string; reason: string }>
}

export type SettingsResponse = {
  jellyfin_url: string
  server_version: string
  timezone: string
  setup_complete: boolean
  connection_ok: boolean
  last_connection_test_at?: string
}

export type SyncResponse = { job_id: string; status: 'running' | 'complete' | 'failed' }

export type JobRun = {
  id: string
  job_type: string
  status: 'running' | 'complete' | 'failed'
  started_at: string
  finished_at?: string
  error?: string
}

export type SyncStatus = { current?: JobRun; last?: JobRun }

export type LiveSession = {
  session_key: string
  user_id: string
  user_name: string
  item_id: string
  item_name: string
  item_type: string
  series_id: string
  series_name: string
  season_number: number | null
  episode_number: number | null
  position_seconds: number
  runtime_seconds: number | null
  play_method: 'DirectPlay' | 'DirectStream' | 'Transcode' | 'Unknown'
  device_name: string
  client_name: string
  paused: boolean
  started_at: string
  last_seen_at: string
  observed_seconds: number
}

export type LiveResponse = {
  sessions: LiveSession[]
  generated_at: string
}

export type ApiErrorBody = {
  error: {
    code: string
    message: string
    fields?: Record<string, string>
  }
}
