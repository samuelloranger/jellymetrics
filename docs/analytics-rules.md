# Analytics rules

## Ranges

- Supported ranges: `7d`, `30d`, `90d`, `12m`, `all`.
- A range is the half-open interval `[now-range, now)` evaluated in UTC.
  `12m` is calendar-based (same instant 12 months ago); `all` starts at the
  oldest imported entry, or the tracking start when no import bounds exist.
- Any range endpoint also accepts `?from=&to=` (both RFC3339, half-open).
  The pair overrides `range` and the response echoes `range: "custom"`.
  A pair with one bound missing, malformed bounds, or `from >= to` is
  `400 invalid_window`.
- Overview's `metrics.previous` is the equal-length window immediately
  before the requested one, over the same three headline numbers. All-time
  has no previous period and reports `previous: null`, and so does a range
  whose previous window starts before the known history. Its watch time is
  `null` unless live tracking covered that whole window.
- Weekday/hour bucketing uses the configured IANA timezone and Go's embedded
  `time/tzdata`.

## Plays

- A play is one unique playback start by one user for one item.
- A start within two minutes of the previous start for the same user/item is a
  restart (a track or quality change), not another play.
- Activity-log `PlaybackStart` rows are the durable source.
- Live observed sessions can fill recent gaps only when no activity-log start
  matches the same user/item within two minutes.
- Playback stop rows never create plays or duration.
- Podium ranks by observed watch time descending. Ties fall back to play count
  descending, then user name ascending. When watch time is not tracked at all,
  the ladder ranks by play count so it still means something.
- Every synced Jellyfin user appears in the podium, including hidden users and
  users with zero plays in the range; zero-play rows show `0` plays and `0`
  observed seconds.
- Most-watched titles (`/top-titles`) group episodes by their series and
  everything else by title, and rank by plays descending, then observed
  seconds descending, then name ascending. Plays rank first because they
  cover the imported history; observed seconds only exist since tracking
  began, so they are secondary context and stay `null` while watch time is
  not tracked. Plays whose item left the catalog count in `total_plays`
  but are never ranked under a fabricated name.

## Observed watch time

- Only time credited by the session sampler is shown.
- Imported activity history never contributes duration.
- One exception: JellyGlance's own measured `PlaybackDuration` was imported once
  as observed samples (see `docs/jellyglance-import.md`). Those seconds are
  measurements, not a duration inferred from start/stop pairs.
- Range totals must use sample timestamps, not session start timestamps, when a
  session crosses a range boundary. Wave 2 may add a sample table and migration
  for this; do not approximate with aggregate session totals.
- Coverage is `not_tracked` before tracking started, `partial` when tracking or
  sampling has gaps, and `tracked` only when the full range is covered.

- A sitting ends when its session leaves Jellyfin for more than two minutes.
  The same device playing the same item later is a new observed session. When
  sampling itself stops for longer than that, open sittings end at their last
  sample.

## Genres

- Genre plays use the same deduplicated play set as the podium; it is a count of
  plays, never of samples or seconds.
- A title with several genres contributes one play to each, so shares overlap.
  The UI states this rather than normalising the numbers.
- Genre links come from `media_item_genres`, synced with the catalog. A play for
  an item with no synced genre is counted in no genre row.

## Delivery

- Direct play, direct stream and transcode are measured from observed samples,
  grouped by the session's play method. When the session row has no method, the
  sample's own method fills in before the session is called unknown.
- Shares are shares of observed watch seconds, not of session counts: CPU cost
  tracks minutes served, not plays started.
- Devices come from the session's reported `DeviceName`/`Client`. A session
  without them is labelled unknown; the raw values are never invented.
- These panels are empty, not zero-filled, while watch time is `not_tracked`.

## Per-user views

- A user page reuses the podium numbers for the same range, so its plays and
  observed seconds always match that person's podium row.
- `active_days` counts distinct local calendar days with a play.
- `peak_hour` uses the same local-time bucketing as the peak-hours heatmap.
- Top shows group episodes by their parent series and movies by their own name.

## Peak hours

- Count unique play starts, not stop events or observed samples.
- Return all 7x24 cells, including zeros, so the client does not invent gaps.
- `peak` is the highest non-zero cell; ties choose the earlier weekday, then the
  earlier hour. All-zero data returns `null`.
- Weekday is 1=Monday through 7=Sunday; hour is 0-23.

## Overview metrics

- `plays`: unique starts in the range after live/activity-log deduplication.
- `observed_watch_seconds`: credited sample seconds in the range.
- `active_viewers`: distinct users with at least one play start in the range.
- `recent_activity`: one row per watch, newest first. A live session matched
  to an activity-log start within the dedupe window merges its observed
  seconds, status, end time, runtime, and furthest position onto that start's
  row instead of becoming a second row; activity-log stop rows are stored raw
  but never surfaced. Watches with no observed session always have
  `duration_seconds: null` and status `unknown`.

## Coverage and freshness

- `history_status` is `observed_range` only when the requested range is fully
  covered by a completed import with no known gaps.
- Use `partial` for incomplete imports, known gaps, or ranges older than the
  imported history.
- Use `prospective_only` when tracking exists but no historical import covers
  the range.
- Freshness timestamps come from persisted job/import state, not process memory.
