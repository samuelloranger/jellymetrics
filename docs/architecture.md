# Architecture

## Runtime

- Go 1.27.4, stdlib `net/http`, `log/slog`.
- `modernc.org/sqlite` with WAL, foreign keys, busy timeout, one writer and read connections.
- `pressly/goose/v3` embedded SQL migrations.
- In-process tickers with `job_runs` bookkeeping; one app instance only.
- Svelte 5.60, Vite 8.4, Tailwind 4.3, daisyUI 5.8, vite-plugin-pwa 2.0.
- Bun for package management; Node remains the CI build fallback.

## Trust model

- Production is LAN/VPN-only and has no app login after setup.
- First-run setup requires a one-time bootstrap code.
- The Jellyfin API key is admin-scoped and stays server-side in `/data/secrets.json` mode 0600.
- CORS is disabled. Validate Host and check Origin on state-changing requests.
- PWA installation requires HTTPS; terminate TLS at the existing reverse proxy or Tailscale.
- Never cache `/api/*` responses in the service worker.

## Verified Jellyfin 12.4.0 contract

- Auth header: `Authorization: MediaBrowser Token="<key>"`.
- Activity history: `GET /System/ActivityLog/Entries`.
- Live sessions: `GET /Sessions`.
- Catalog counts: `GET /Items/Counts`.
- Catalog items: `GET /Items` with `MediaSources` and `MediaStreams`.
- Item/user images are proxied through the Go API so the key never reaches the browser.

## Data semantics

- Activity-log rows provide play timing and counts, not duration.
- Imported history contributes to play counts only.
- `/Sessions` samples every 20 seconds provide observed watch time from the tracking start date.
- The live panel lists a session only while its last sample is under a minute
  old and the sampler has not closed it; a paused player stays listed and reads
  "paused" rather than counting down.
- The first sighting of a live session records the item's name, type and
  parent show, so a play of something added after the last catalog sync still
  renders with its real title instead of "Unknown item". A row the catalog
  already synced is never overwritten.
- Observed time credits only valid consecutive samples where playback position advanced.
- Credit is capped by elapsed wall time; long gaps and seeks do not create watch time.
- Podium ranks by observed watch time, with play count as the tie-break and coverage labelled.
- Peak hours use playback starts in the configured IANA timezone.
- All Jellyfin users are included, including hidden users.

## Jobs

- Immediate activity-log backfill on first setup.
- Activity-log poll every 5 minutes with a 10-minute overlap window.
- Session sample every 20 seconds.
- Initial catalog sync, then daily at 03:30 local.
- The catalog listing is scoped to one user's view, because Jellyfin 12
  answers an unscoped `GET /Items` with a partial library (it listed 341 of
  827 movies here and leaked BoxSets past `IncludeItemTypes`). The sync picks
  an administrator who sees every folder, then any user who does, then an
  administrator, then any enabled user.
- Quality recompute after catalog sync.
- Weekly SQLite online backup, retain four.
- On boot, run overdue jobs and resume incomplete imports.

## Urgent operational note

The live server currently has activity-log entries back to 2025-07-10 despite a
configured 30-day retention. First production setup must import them before
Jellyfin cleanup removes them. After import, this app's database is the durable
history.

## Quality rules

Quality is a read-only review shortlist. Rules are explainable and versioned.

- Use width, not height: 1920x960 is letterboxed, not defective.
- 720x576 is a DVD-tier review candidate.
- Low-bitrate rules are low confidence and require known bitrate plus sufficient width.
- Missing metadata is reported as unknown, not as proof of bad quality.
- Do not flag duplicate audio tracks.
- No Sonarr/Radarr writes or local file inspection in v1.

## Packaging

One distroless image contains the static Go binary with embedded frontend assets.
One `/data` volume stores SQLite, config, secrets, setup state, checkpoints, and
backups. The binary provides `healthcheck` and `setup-code` commands because the
runtime image has no shell or curl.
