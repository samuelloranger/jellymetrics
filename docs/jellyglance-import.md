# Importing JellyGlance history

JellyMetrics replaced JellyGlance on 2026-12-06. Jellyfin's activity log gave
JellyMetrics the play history from 2025-07-10, but it has no per-play duration.
JellyGlance measured one, so a one-time import brings that watch time over.

## What it imports

One row per JellyGlance playback session: user, item, the measured
`PlaybackDuration`, and the session end time. Each session becomes an observed
session with one-minute samples, the same granularity as the live sampler.

- Play counts do not change. Every play already exists in the activity log, and
  the importer anchors each session to the matching playback start so the
  two-minute dedupe applies.
- JellyGlance stores the **series id** for episodes (its now-playing payload
  carries the series while the name is the episode). The importer resolves the
  series id to the episode with the same name before matching, so those
  sessions anchor like any other.
- Sessions with no matching activity-log start use `end - duration` and still
  count as a play, so verify the "used end minus duration" count is 0 after the
  first run.
- Imported seconds are real measurements from JellyGlance, never derived by
  pairing start and stop rows. Coverage still reports `partial` because the rest
  of the range was never sampled.

## Run it

```bash
cd ~/sites/jellymetrics
./scripts/import-jellyglance.sh --dry-run   # validate, write nothing
./scripts/import-jellyglance.sh             # import
```

The script reads `~/servers/jellyglance/.env` for the Postgres credentials,
exports `jf_playback_activity` with `psql`, and pipes the JSON into
`jellymetrics import-jellyglance` inside the running container. It is safe to
run twice: sessions are keyed `jellyglance:<id>` and a re-run credits nothing.

Keep this script in the repository as the record of the migration; it does not
run automatically.
