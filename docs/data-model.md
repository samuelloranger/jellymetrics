# Data model

SQLite database: `/data/app.db`. Enable WAL, foreign keys, and a 5-second busy
timeout. Store all instants as RFC3339 UTC strings; bucket local time in Go with
the configured IANA timezone and embed `time/tzdata`.

## Tables

### `app_settings`

Singleton-style key/value settings.

- `key TEXT PRIMARY KEY`
- `value TEXT NOT NULL`

Required keys include `setup_complete`, `timezone`, `jellyfin_url`,
`server_version`, `tracking_started_at`, and `activity_poll_watermark`.

### `users`

- `id TEXT PRIMARY KEY`
- `name TEXT NOT NULL`
- `is_hidden INTEGER NOT NULL DEFAULT 0`
- `last_seen_at TEXT NOT NULL`

### `libraries`

- `id TEXT PRIMARY KEY`
- `name TEXT NOT NULL`
- `type TEXT NOT NULL`
- `last_synced_at TEXT`

### `media_items`

- `id TEXT PRIMARY KEY`
- `library_id TEXT`
- `type TEXT NOT NULL`
- `name TEXT NOT NULL`
- `series_id TEXT`
- `season_number INTEGER`
- `episode_number INTEGER`
- `runtime_ticks INTEGER`
- `container TEXT`
- `video_codec TEXT`
- `width INTEGER`
- `height INTEGER`
- `video_bitrate INTEGER`
- `audio_codecs_json TEXT NOT NULL DEFAULT '[]'`
- `size_bytes INTEGER`
- `path TEXT`
- `date_created TEXT`
- `first_seen_at TEXT NOT NULL`
- `last_seen_at TEXT NOT NULL`

Indexes: `(library_id, type)`, `(video_codec, width, height)`, `(type)`.

### `media_item_genres`

- `item_id TEXT NOT NULL`
- `genre TEXT NOT NULL`
- Primary key `(item_id, genre)`
- Foreign key to `media_items(id)`

### `activity_log_entries`

- `source_entry_key TEXT PRIMARY KEY`
- `jellyfin_entry_id TEXT`
- `type TEXT NOT NULL`
- `item_id TEXT`
- `user_id TEXT`
- `occurred_at TEXT NOT NULL`
- `imported_at TEXT NOT NULL`

Indexes: `(occurred_at)`, `(user_id, occurred_at)`, `(item_id, occurred_at)`.

Do not parse the localized `Name` field. `type` retains the Jellyfin event type.
Playback start/stop rows are kept separate in this raw table; never infer
duration by pairing them. Activity feeds surface one row per watch (the start,
with any matched observed session's watch merged onto it) and never surface
stop rows.

### `observed_sessions`

- `id TEXT PRIMARY KEY`
- `session_key TEXT NOT NULL UNIQUE`
- `user_id TEXT NOT NULL`
- `item_id TEXT NOT NULL`
- `started_at TEXT NOT NULL`
- `ended_at TEXT`
- `observed_seconds INTEGER NOT NULL DEFAULT 0`
- `last_position_ticks INTEGER`
- `last_sample_at TEXT`
- `max_position_ticks INTEGER NOT NULL DEFAULT 0`
- `play_method TEXT`
- `device_name TEXT`
- `client_name TEXT`
- `is_active INTEGER NOT NULL DEFAULT 1`
- `is_paused INTEGER NOT NULL DEFAULT 0` — the player's own pause state, so the
  live panel can say "paused" instead of claiming someone is watching. A paused
  session stays open and keeps being sampled; only its credit stops.

`session_key` is `user|session|item|@<start>`: Jellyfin's session id is stable
per device, so the sitting's start (Unix seconds) keeps a replay on its own row.
Rows written by earlier versions have no start suffix.

Indexes: `(user_id, started_at)`, `(item_id, started_at)`, `(is_active)`.

### `history_import_state`

- `id INTEGER PRIMARY KEY CHECK (id = 1)`
- `status TEXT NOT NULL`
- `cursor TEXT`
- `imported_count INTEGER NOT NULL DEFAULT 0`
- `oldest_entry_at TEXT`
- `newest_entry_at TEXT`
- `last_polled_at TEXT`
- `last_error TEXT`
- `updated_at TEXT NOT NULL`

### `history_gaps`

- `id INTEGER PRIMARY KEY`
- `from_at TEXT NOT NULL`
- `to_at TEXT NOT NULL`
- `reason TEXT NOT NULL`
- `created_at TEXT NOT NULL`

### `quality_findings`

- `id TEXT PRIMARY KEY`
- `item_id TEXT NOT NULL`
- `rule_id TEXT NOT NULL`
- `rule_version TEXT NOT NULL`
- `confidence TEXT NOT NULL`
- `score INTEGER NOT NULL`
- `reason TEXT NOT NULL`
- `facts_json TEXT NOT NULL`
- `updated_at TEXT NOT NULL`

Index: `(score DESC, updated_at)`.

### `quality_exclusions`

- `kind TEXT NOT NULL` — `item` or `series` (CHECK constraint)
- `target_id TEXT NOT NULL`
- `label TEXT NOT NULL` — the title as it read when ignored, so the row stays
  readable if the catalog changes
- `created_at TEXT NOT NULL`

Primary key `(kind, target_id)`, index on `created_at`.

The shortlist and its open count filter out a finding when its item is excluded,
or when the finding's item belongs to an excluded series. Exclusions are never
written into `quality_findings`: the findings stay, a restore shows them again,
and a rule change recomputes them as before. Excluding an episode stores a
`series` row for its show, because the finding is about the source; excluding a
movie stores an `item` row.

### `job_runs`

- `id TEXT PRIMARY KEY`
- `job_type TEXT NOT NULL`
- `status TEXT NOT NULL`
- `started_at TEXT NOT NULL`
- `finished_at TEXT`
- `error TEXT`
- `metadata_json TEXT NOT NULL DEFAULT '{}'`

Index: `(job_type, started_at)`.

Finishing a run deletes runs of the same type older than seven days. Runs still
marked `running` when the schedule starts are closed as `failed`.

## Secrets

`/data/secrets.json` mode 0600 contains the Jellyfin API key and bootstrap code
state. It is never stored in SQLite, returned by the API, or logged.

## Retention and backup

- Keep activity entries and observed sessions for durable analytics.
- Keep job history for operational troubleshooting; prune old successful runs.
- Weekly `VACUUM INTO` backup under `/data/backups/`, retain four.
- Back up the database and secrets/config together.
