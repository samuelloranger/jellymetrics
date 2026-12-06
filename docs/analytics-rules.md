# Analytics rules

## Ranges

- Supported ranges: `7d`, `30d`, `90d`.
- A range is the half-open interval `[now-range, now)` evaluated in UTC.
- Weekday/hour bucketing uses the configured IANA timezone and Go's embedded
  `time/tzdata`.

## Plays

- A play is one unique playback start by one user for one item.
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
- `recent_activity`: merged activity-log and live starts, deduplicated, newest
  first. Historical rows always have `duration_seconds: null`.

## Coverage and freshness

- `history_status` is `observed_range` only when the requested range is fully
  covered by a completed import with no known gaps.
- Use `partial` for incomplete imports, known gaps, or ranges older than the
  imported history.
- Use `prospective_only` when tracking exists but no historical import covers
  the range.
- Freshness timestamps come from persisted job/import state, not process memory.
