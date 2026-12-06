# Screen contracts

All screens are same-origin, private, and mobile-first. No modal dialogs for core
content. Every block owns loading, empty, zero, partial, stale, and error states.

## Shell

- Desktop: 220px labelled sidebar; fluid canvas; 29-34px gutters.
- Mobile: fixed four-item bottom navigation for Overview, Activity, Insights,
  Catalog with safe-area padding.
- Settings is a gear link in the page header.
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

- Range control: 7d / 30d / 90d.
- Freshness stamp and coverage labels.
- KPI strip: observed watch time, plays, active viewers.
- Main data block: watching through the week, one amber series, local time.
- Podium: rank by plays, observed watch time as secondary text.
- Quality count with a read-only “Review” link.
- Peak hours summary plus compact heatmap.
- Recent activity: cover art, title, user, local time, duration only when
  observed.
- Empty state explains that tracking starts after setup; historical plays still
  show when imported.

## Activity `/activity`

Question: **what played, when, and by whom?**

- Chronological rows with cover art, item name, series name, then a meta line of
  `user · episode started` on the left and the local time right-aligned, so the
  verb never wraps away from its type. Duration appears only for observed live
  rows; live rows prefix the time with `live ·`.
- Filters: range, user, item type. Cursor pagination.
- Historical rows always show `—` for duration, never an inferred duration.
- Empty state distinguishes no plays in range from tracking not started.

## Insights `/insights`

Question: **who watches most, and when does the house watch?**

- Podium ranked by plays.
- Peak-hours weekday-by-hour heatmap with a text summary of the peak.
- Coverage-aware watch-time chart or breakdown.
- No AI search, no widget grid, no duplicate podium blocks.
- Accessible text summary for every chart.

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
- Empty state says the library is clean for the current rule version.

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
