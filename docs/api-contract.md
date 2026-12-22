# API contract

All routes are same-origin. JSON uses snake_case. Timestamps are RFC3339 UTC.
Private responses send `Cache-Control: no-store`.

## Setup and health

- `GET /healthz` → `{ "status": "ok" }`
- `GET /readyz` → `{ "status": "ok" | "unavailable", "checks": { ... } }`
- `GET /api/v1/setup/status` → `SetupStatus`
- `POST /api/v1/setup` with `SetupRequest` → `SetupResponse`

```ts
type SetupStatus = {
  setup_required: boolean;
  setup_complete: boolean;
  server_version?: string;
  tracking_started_at?: string;
};

type SetupRequest = {
  bootstrap_code: string;
  jellyfin_url: string;
  api_key: string;
  timezone: string;
};

type SetupResponse = {
  ok: boolean;
  setup_required: boolean;
  import_started: boolean;
  server_version: string;
};
```

## Ranges

Every range-scoped endpoint (`overview`, `podium`, `peak-hours`, `genres`,
`playback`, `top-titles`, `users/{user_id}`) accepts `?range=` with one of
`7d`, `30d`, `90d`, `12m`, `all` (default `7d`). It also accepts an explicit
`?from=<rfc3339>&to=<rfc3339>` pair (half-open, both required); the pair
overrides `range` and the response echoes `"range": "custom"`. Invalid
presets answer `400 invalid_range`; malformed or incomplete pairs answer
`400 invalid_window`. `/activity` always takes `from`/`to` as before.

## Overview

`GET /api/v1/overview?range=7d|30d|90d|12m|all`

```ts
type OverviewResponse = {
  range: string;
  generated_at: string;
  freshness: {
    catalog_synced_at?: string;
    activity_polled_at?: string;
    history_import_status: "not_started" | "running" | "complete" | "failed";
    live_tracking_started_at?: string;
  };
  coverage: {
    history_from?: string;
    history_to?: string;
    history_status: "observed_range" | "partial" | "prospective_only" | "unsupported";
    watch_time_status: "not_tracked" | "partial" | "tracked";
  };
  metrics: {
    plays: number;
    observed_watch_seconds: number;
    active_viewers: number;
    // Previous equal-length window; null for all-time and when it starts
    // before the known history.
    previous: {
      plays: number;
      // null unless live tracking covered the whole previous window.
      observed_watch_seconds: number | null;
      active_viewers: number;
      from: string;
      to: string;
    } | null;
  };
  podium: PodiumEntry[];
  recent_activity: ActivityEntry[];
  quality: { open_count: number };
};
```

## Activity

`GET /api/v1/activity?from=<rfc3339>&to=<rfc3339>&cursor=<opaque>`

```ts
type ActivityEntry = {
  id: string;
  type: "playback_start";
  user_id: string;
  user_name: string;
  item_id: string;
  item_name: string;
  item_type: string;
  series_name: string;
  series_id: string;
  occurred_at: string;
  duration_seconds: number | null;
  source: "activity_log" | "live";
  status: "in_progress" | "ended" | "unknown";
  ended_at: string | null;
  runtime_seconds: number | null;
  furthest_position_seconds: number | null;
};

type ActivityResponse = {
  items: ActivityEntry[];
  next_cursor: string | null;
  coverage: Coverage;
};
```

`series_name` is the parent show for an episode and an empty string for a movie
or an episode whose series row is not in the synced catalog. `series_id` is
Jellyfin's parent show id for an episode and empty for a movie; it is present
even when `series_name` is empty, so the client can request the show poster
instead of the episode's own still frame.

`item_name` falls back to `Removed from library` when the catalog has no row
for the item (Jellyfin no longer has it), so a deleted title never reads as an
app failure.

One entry per watch, never a start/stop pair: stop rows stay in the raw
activity log but are not surfaced. When a live observed session matches the
activity-log start (same user and item within two minutes), its credited
seconds attach as `duration_seconds` on that start's row — observed sampler
evidence, never a duration inferred by pairing start/stop rows — alongside
`status`, `ended_at`, the catalog `runtime_seconds`, and the session's
`furthest_position_seconds`. A session the sampler still sees reads
`in_progress`; a closed session reads `ended`. A play with no observed session
(historical import) reads `status: "unknown"` and always returns
`duration_seconds: null`, `ended_at: null`, and null runtime/position.

## Insights

`GET /api/v1/podium?range=7d|30d|90d|12m|all`

```ts
type PodiumEntry = {
  user_id: string;
  user_name: string;
  plays: number;
  observed_watch_seconds: number | null;
};

type PodiumResponse = {
  range: string;
  ranking_metric: "watch_time" | "plays";
  entries: PodiumEntry[];
  coverage: Coverage;
};
```

`ranking_metric` is `watch_time` when sampling covers any of the range and the
entries are sorted by `observed_watch_seconds` (ties: plays, then name). It is
`plays` when watch time is not tracked at all, and the entries are sorted by
play count.

Every synced user is present, including hidden users and users with zero plays
in the range (sorted after the playing users, 0 plays, 0 watched seconds).

`GET /api/v1/live`

```ts
type LiveSession = {
  session_key: string;
  user_id: string;
  user_name: string;
  item_id: string;
  item_name: string;
  item_type: string;
  series_id: string;
  series_name: string;
  season_number: number | null;
  episode_number: number | null;
  position_seconds: number;
  runtime_seconds: number | null;
  play_method: "DirectPlay" | "DirectStream" | "Transcode" | "Unknown";
  device_name: string;
  client_name: string;
  paused: boolean;
  started_at: string;
  last_seen_at: string;
  observed_seconds: number;
};

type LiveResponse = {
  sessions: LiveSession[];
  generated_at: string;
};
```

Sessions are the ones the sampler still sees: `last_seen_at` no more than 60
seconds old and not closed by the sampler. `position_seconds` is the last
sampled position, never an estimate, and `runtime_seconds` is `null` when the
catalog does not know the item's runtime. `series_id` follows the activity
rule, so an episode can show the show poster. A media server outage yields an
empty list rather than invented playback.

`GET /api/v1/peak-hours?range=7d|30d|90d|12m|all`

```ts
type PeakHoursResponse = {
  range: string;
  timezone: string;
  cells: Array<{ weekday: number; hour: number; count: number }>;
  peak: { weekday: number; hour: number; count: number } | null;
  coverage: Coverage;
};
```

Weekday is 1=Monday through 7=Sunday. Hour is 0-23.

`GET /api/v1/genres?range=7d|30d|90d|12m|all`

```ts
type GenreResponse = {
  range: string;
  genres: Array<{ genre: string; plays: number }>;
  total_plays: number;
  coverage: Coverage;
};
```

Ranked by plays, descending then genre name. A title with several genres
contributes a play to each, so the shares overlap and need a note in the UI.
An empty `genre` array means no play in the range carried a genre.

`GET /api/v1/playback?range=7d|30d|90d|12m|all`

```ts
type PlaybackResponse = {
  range: string;
  methods: Array<{
    method: "DirectPlay" | "DirectStream" | "Transcode" | "Unknown";
    sessions: number;
    observed_watch_seconds: number;
    share_percent: number;
  }>;
  devices: Array<{
    device_name: string;
    client_name: string;
    sessions: number;
    observed_watch_seconds: number;
  }>;
  users: Array<{
    user_id: string;
    user_name: string;
    transcoded_seconds: number;
    observed_watch_seconds: number;
  }>;
  coverage: Coverage;
};
```

Every number comes from observed samples, so the payload is empty when watch
time is `not_tracked`. `share_percent` is the method's share of observed
seconds, not of sessions. Devices rank by observed seconds, then name; an
unreported device is `device_name: ""` and renders as "Unknown device". `users`
lists every user with observed samples in the range, ranked by transcoded
seconds.

`GET /api/v1/top-titles?range=7d|30d|90d|12m|all`

```ts
type TopTitlesResponse = {
  range: string;
  titles: Array<{
    // Group key and poster target: series id for episodes grouped by show.
    id: string;
    name: string;
    series_id: string;
    item_type: string;
    plays: number;
    unique_viewers: number;
    observed_watch_seconds: number | null;
  }>;
  total_plays: number;
  coverage: Coverage;
};
```

Episodes group by their series (`item_type: "Series"`, `id` is the series
id), everything else by title. Ranked by plays descending, then observed
seconds descending, then name. Plays are the deduplicated play set, so one
person rewatching over several sittings still counts each sitting as a play,
while `unique_viewers` counts distinct users. `observed_watch_seconds` is
`null` while watch time is not tracked for the range. Plays whose item left
the catalog count in `total_plays` but are never ranked. At most 10 titles
are returned.

`GET /api/v1/users/{user_id}?range=7d|30d|90d|12m|all`

```ts
type UserDetailResponse = {
  range: string;
  user: { user_id: string; user_name: string };
  metrics: {
    plays: number;
    observed_watch_seconds: number;
    active_days: number;
    last_watched_at?: string;
  };
  series: Array<{ name: string; plays: number }>;
  genres: Array<{ genre: string; plays: number }>;
  devices: Array<{
    device_name: string;
    client_name: string;
    sessions: number;
    observed_watch_seconds: number;
  }>;
  play_methods: Array<{
    method: "DirectPlay" | "DirectStream" | "Transcode" | "Unknown";
    sessions: number;
    observed_watch_seconds: number;
  }>;
  peak_hour: number | null;
  recent_activity: ActivityEntry[];
  coverage: Coverage;
};
```

Unknown users return `404 user_not_found`. `series` groups plays by the parent
show for episodes and by the item itself for movies, top 5 by plays.
`active_days` counts distinct local days with a play. `peak_hour` is the local
hour (0-23) with the most plays, `null` when the range has none. Lists are
empty arrays, never `null`.

## Catalog

`GET /api/v1/catalog`

```ts
type CatalogResponse = {
  total_items: number;
  by_type: Array<{ type: string; count: number }>;
  by_resolution: Array<{ resolution: string; count: number }>;
  metadata_coverage: {
    resolution_known_percent: number;
    bitrate_known_percent: number;
  };
  last_synced_at?: string;
};
```

Counts cover the items the last completed sync saw. Items that left the server
keep their row, so old plays keep a name, but are not counted.

## Quality

`GET /api/v1/quality?cursor=<opaque>`

```ts
type QualityFinding = {
  id: string;
  item_id: string;
  item_name: string;
  item_type: string;
  series_name: string;
  series_id: string;
  reason: string;
  confidence: "low" | "medium" | "high";
  score: number;
  facts: {
    width?: number;
    height?: number;
    bitrate?: number;
    codec?: string;
    container?: string;
  };
  poster_url?: string;
};

type QualityExclusion = {
  kind: "item" | "series";
  target_id: string;
  label: string;
};

type QualityResponse = {
  items: QualityFinding[];
  exclusions: QualityExclusion[];
  next_cursor: string | null;
};
```

`series_name` / `series_id` follow the activity rule: the parent show for an
episode, empty for a movie. `exclusions` lists every ignored title, newest
first, so the page can offer a restore without a second request.

Excluding is a read-time filter, applied to both the list and the open-finding
count: the findings themselves stay in the database, and a restore brings them
back unchanged.

`POST /api/v1/quality/exclusions` — body `{ "item_id": "<id>" }`, answered
`201` with the stored `QualityExclusion`:

```ts
{ kind: "series", target_id: "<series id>", label: "Show name" }
```

An episode is excluded with its whole show, so later episodes are covered and
the response reports the `series` exclusion that was stored; a movie is
excluded as an `item`. Excluding the same title twice is a no-op (`201` again,
no duplicate). An unknown item answers `404 item_not_found`; a blank `item_id`
answers `400 invalid_item_id`; a body that is not a JSON object answers
`400 invalid_json` or `400 unsupported_media_type`.

`DELETE /api/v1/quality/exclusions/{kind}/{target_id}` — restores the title,
answering `204` with no body. `kind` not being `item` or `series` answers
`400 invalid_exclusion_kind`; restoring an exclusion that is already gone still
answers `204`.

## History, settings, and sync

- `GET /api/v1/history/status` → `HistoryStatus`
- `GET /api/v1/settings` → `SettingsResponse`
- `POST /api/v1/sync` → `SyncResponse`
- `GET /api/v1/sync/status` → `SyncStatus`

```ts
type Coverage = {
  history_from?: string;
  history_to?: string;
  history_status: "observed_range" | "partial" | "prospective_only" | "unsupported";
  watch_time_status: "not_tracked" | "partial" | "tracked";
};

type HistoryStatus = {
  source: "jellyfin_activity_log";
  status: "not_started" | "running" | "complete" | "failed";
  imported_count: number;
  oldest_entry_at?: string;
  newest_entry_at?: string;
  last_polled_at?: string;
  tracking_started_at?: string;
  last_error?: string;
  gaps: Array<{ from: string; to: string; reason: string }>;
};

type SettingsResponse = {
  jellyfin_url: string;
  server_version: string;
  timezone: string;
  setup_complete: boolean;
  connection_ok: boolean;
  last_connection_test_at?: string;
};

type SyncResponse = { job_id: string; status: "running" | "complete" | "failed" };
type SyncStatus = { current?: JobRun; last?: JobRun };
type JobRun = {
  id: string;
  job_type: string;
  status: "running" | "complete" | "failed";
  started_at: string;
  finished_at?: string;
  error?: string;
};
```

## Image proxy

- `GET /api/v1/images/item/{id}/primary?maxWidth=480`
- `GET /api/v1/images/user/{id}/primary`

Both are `no-store` and fetch server-side with the Jellyfin key.

## Error shape

```ts
type ApiError = {
  error: {
    code: string;
    message: string;
    fields?: Record<string, string>;
  };
};
```
