# Screen contracts

All screens are same-origin, private, and mobile-first. No modal dialogs for core
content. Every block owns loading, empty, zero, partial, stale, and error states.

## Shell

- Desktop: 220px labelled sidebar; fluid canvas; 29-34px gutters.
- Mobile: fixed four-item bottom navigation for Overview, Activity, Insights,
  Catalog with safe-area padding.
- Settings is a gear link in the page header.
- The header, main and footer respect `env(safe-area-inset-top)` and
  `env(safe-area-inset-bottom)`: in a standalone iOS PWA the page title must
  clear the status bar and Dynamic Island at scroll position zero.
- Active navigation changes text brightness, not accent color.
- Product mark and name sit at the top of the shell.

## Setup `/setup`

- Fetch `GET /api/v1/setup/status`.
- If setup is complete, redirect to `/overview`.
- Form: bootstrap code, Jellyfin URL, API key, IANA timezone.
- One primary action. Show inline field errors and a clear connection-test error.
- On success, show immediate history import started, then route to overview.
- Never persist the API key in browser storage or logs.

## Overview `/overview`

Question: **how much watching happened, and who is driving it?**

- Range control: 7d / 30d / 90d / 12m / all-time presets plus a custom
  from–to span.
- Freshness stamp and coverage labels.
- KPI strip: observed watch time, plays, active viewers. Each KPI caption
  carries its change against the previous equal-length period when one
  exists (never for all-time; watch time only when the previous period has
  observed seconds of its own).
- Watching now: one row per session the sampler still sees (last sample within
  60 s), with the show poster, title and show/episode code, user · device ·
  direct play or transcode, a position bar, and time left. A paused session
  says so. The panel is absent when nothing is playing, never an empty box.
- Main data block: watching through the week, one amber series, local time.
- Podium: rank by plays, observed watch time as secondary text.
- Quality count with a read-only “Review” link.
- Peak hours summary plus compact heatmap.
- Recent activity: cover art, title, one natural line per watch (still
  watching, finished, part watched, or played for historical rows), start
  time, and observed seconds only when recorded.
- Empty state explains that tracking starts after setup; historical plays still
  show when imported.

## Activity `/activity`

Question: **what played, when, and by whom?**

- One row per watch (never a start/stop pair) whose thumbnail is the show
  poster for episodes and the title portrait for movies, item name, series
  name, then one natural sentence — `Alice is watching the episode`,
  `Alice finished the episode`, `Alice watched part of the episode`, or
  `Alice played the episode` for historical rows. The right-hand column is
  one stacked, right-aligned block: the observed seconds watched in that
  sitting (`12 min in` while playing) above the watch's start time
  (`since …` while still playing).
- Filters: range, user, item type. Cursor pagination.
- A watch reads "finished" only when sampler evidence covers nearly all of
  the runtime: furthest position ≥95% with ≥80% credited, or — for imported
  sessions that recorded no positions — ≥95% credited alone. A seek to the
  end never counts, and credited seconds never suffice when a furthest
  position exists. Historical rows always show `—` for duration, never an
  inferred duration.
- Empty state distinguishes no plays in range from tracking not started.

## Insights `/insights`

Question: **who watches most, when does the house watch, and what does it cost to serve?**

- Podium ranked by observed watch time; every row links to that user's page.
- Most watched: top titles ranked by plays (episodes grouped by series,
  movies by title), each with poster, plays, unique viewers, and observed
  watch time when tracked. Plays rank first because they cover the imported
  history; the panel says observed seconds only exist since tracking began.
- Peak-hours weekday-by-hour heatmap with a text summary of the peak.
- Coverage-aware watch-time chart or breakdown.
- Genre mix: plays per genre, ranked; a title with several genres counts in
  each, and the panel says so.
- Delivery: direct play vs transcode split by observed watch time, the devices
  that served it, and who transcodes most. Every number comes from observed
  samples, so the panel is honestly empty while watch time is untracked.
- No AI search, no widget grid, no duplicate podium blocks.
- Accessible text summary for every chart.

## User `/users/{id}`

Question: **what does this person watch, on what, and when?**

- Heading is the person's name; range control as on Overview (presets plus custom).
- Metrics: plays, observed watch time, active days, last watched.
- Top shows (grouped by parent series, movies by title), genres, devices, and
  playback methods, each ranked and bar-labelled with real counts. Plays whose
  item left the catalog are counted in the totals but never ranked as an
  "unknown" show.
- Peak hour in local time, only when the range has plays.
- Recent activity for that user, reusing the Activity row layout.
- Coverage note: watch time stays labelled partial or untracked, and a user
  with no plays in the range shows zeroes rather than an error.
- Unknown user ids get a not-found state with a link back to Insights.

## Catalog `/catalog`

Question: **what is in the library, and how complete is the metadata?**

- Total items.
- Counts by type.
- Counts by resolution.
- Resolution-known and bitrate-known percentages.
- Last catalog sync time and a manual sync action.
- Unknown values shown as `—`, not as zero.

## Quality `/quality`

Question: **which files are worth reviewing?**

- Read-only findings list sorted by score.
- Each row: poster, item name, reason, confidence, score, and evidence facts.
- Confidence and facts are visible; no automatic verdict or destructive action.
- Filter by confidence if useful; no Sonarr/Radarr writes.
- Per-row ignore: an episode reads "Ignore show" and hides the whole show, a
  movie reads "Ignore" and hides itself. Nothing is deleted; the confirmation
  is the row leaving the list.
- Ignored titles panel above the list (so a restore is reachable without paging
  to the end): label, "Whole show" or "Movie", and a Restore button. The panel
  is absent when nothing is ignored.
- Empty state says the library is clean for the current rule version, or that
  only ignored titles remain.

## Settings `/settings`

Question: **is the server connected and is tracking healthy?**

- Jellyfin URL and server version. Never show the API key.
- Timezone.
- Connection status and last connection test.
- History import status, imported count, oldest/newest entry, tracking start,
  known gaps, and last error.
- Manual sync action with job status.
- Setup complete state.
- No logout flow; network isolation is access control.
