<p align="center">
  <img src="brand/jellymetrics-icon.svg" width="96" alt="JellyMetrics logo" />
</p>

<h1 align="center">JellyMetrics</h1>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/github/license/samuelloranger/jellymetrics" alt="License: GPL-3.0" /></a>
  <a href="https://github.com/samuelloranger/jellymetrics/releases"><img src="https://img.shields.io/github/v/release/samuelloranger/jellymetrics" alt="Latest release" /></a>
  <a href="https://github.com/samuelloranger/jellymetrics/actions/workflows/ci.yml"><img src="https://github.com/samuelloranger/jellymetrics/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="https://github.com/samuelloranger/jellymetrics/pkgs/container/jellymetrics"><img src="https://img.shields.io/badge/ghcr.io-jellymetrics-2496ED?logo=docker&logoColor=white" alt="Container image" /></a>
  <a href="https://buymeacoffee.com/samlo122"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-FFDD00?logo=buymeacoffee&logoColor=black" alt="Buy me a coffee" /></a>
</p>

**Calm, mobile-first, single-container Jellyfin analytics for one private
server.**

One distroless container, embedded SQLite, no app login, no Postgres, no
Redis, no Jellyfin plugin. Honest watch-time labels and a read-only quality
shortlist, built to be installed once and left alone.

## Design choices

JellyMetrics is deliberately small — one server, one household, one container:

- **One container, one volume.** Embedded SQLite, no Postgres, no Redis, no
  Jellyfin plugin, no cache to keep in sync.
- **No app login.** A one-time setup code exchanges the Jellyfin credentials
  for server-side storage; after that, access is controlled by network
  placement (LAN, VPN, or an authenticating reverse proxy). No second user
  account to manage.
- **Honest numbers over pretty graphs.** Watch time exists only where the
  session sampler observed it; activity-log plays stay counts. Coverage is
  always labelled instead of estimated.
- **A shortlist, not a verdict.** Quality review is read-only, explainable and
  versioned — it points a human at suspicious files and never writes to
  Sonarr/Radarr or deletes anything.
- **Phone first, low maintenance.** A calm PWA that works on a phone at the
  couch, built to be installed once and left alone.

It trades multi-server support, cross-server identity merging, alerting, and AI
recommendations for a small surface that stays up on its own.

### Alternatives

Need Plex/Emby or multiple servers, account-sharing detection, or AI
recommendations? [Tracearr](https://github.com/connorgallopo/Tracearr),
[Jellystat](https://github.com/JellyStat/Jellystat), and
[Streamystats](https://github.com/fredrikburmester/streamystats) are good
choices in this space. Pick JellyMetrics when the lowest-ops single-server
install matters most.

## Features

- **Overview** — KPIs, watching through the week, podium, quality count, peak
  hours, recent activity, and a live "watching now" panel.
- **Activity** — one row per watch (never a start/stop pair), filters by range,
  user, and item type, cursor pagination.
- **Insights** — watch podium with per-user pages, most-watched titles, peak
  hours heatmap, genre mix, and delivery (direct play vs transcode, devices).
- **Catalog** — item counts, resolution breakdown, metadata coverage, manual
  sync.
- **Quality review** — explainable, versioned, read-only findings with
  ignore/restore per title (whole show for episodes, item for movies).
- **Settings** — connection health, history import status, tracking start,
  known gaps, manual sync.
- **Ranges** — 7d / 30d / 90d / 12m / all-time presets plus custom from–to
  spans, with previous-period deltas on the overview.
- **Live tracking** — watching-now panel from the session sampler: the server
  samples sessions every 20 seconds, and the page refreshes live sessions every
  30 seconds.
- **PWA** — installable phone-first app with private-data-safe caching.
- **Trust model** — one-time setup, then no app login: access is controlled by
  network placement.

## Quick start

```sh
docker compose up -d --build
docker compose run --rm jellymetrics setup-code
```

Then open `http://127.0.0.1:8080/setup` and enter:

1. the bootstrap code printed above,
2. your Jellyfin URL,
3. a Jellyfin **admin API key**,
4. your IANA timezone (for example `America/Toronto`).

Submitting setup starts the Jellyfin activity-log history import immediately
and begins live session sampling. Import before Jellyfin's own retention
cleanup removes old history.

Prebuilt multi-arch images are published as
`ghcr.io/samuelloranger/jellymetrics:latest` (and version tags on releases).
Compose builds `jellymetrics:local` by default. To use the prebuilt image
instead, set `JELLYMETRICS_IMAGE` (in `.env` or the shell), pull it, and start
without a build:

```sh
echo 'JELLYMETRICS_IMAGE=ghcr.io/samuelloranger/jellymetrics:latest' >> .env
docker compose pull
docker compose up -d --no-build
docker compose run --rm jellymetrics setup-code
```

If the image is not available to you, leave `JELLYMETRICS_IMAGE` unset and
build locally with `docker compose up -d --build`.

JellyMetrics targets the verified Jellyfin 12.4 contract (auth header,
activity log, `/Sessions`, catalog, images); see
[docs/jellyfin-contract.md](docs/jellyfin-contract.md).

> **Security — read this first**
>
> **There is no app login after setup.** Anyone who can reach the port can see
> your analytics. Access is controlled entirely by network placement: run it
> on a LAN, VPN (e.g. Tailscale), or behind an authenticating reverse proxy.
> **Never expose it directly to the public internet.** Terminate HTTPS at your
> reverse proxy or VPN so PWA installation works. The Jellyfin API key stays
> server-side in `/data/secrets.json` (mode 0600) and is never sent to the
> browser.

## Configuration

Variables read by `compose.yaml` (from the shell or `.env`):

| Variable | Default | Purpose |
| --- | --- | --- |
| `TZ` | `UTC` | Container timezone; the analytics timezone itself is chosen in `/setup`. |
| `JM_LOG_LEVEL` | `info` | Structured log level: `debug`, `info`, `warn`, `error`. |
| `JM_ALLOWED_HOSTS` | `jellymetrics.local,localhost,127.0.0.1` in `compose.yaml`; empty in the binary | Comma-separated Host allowlist. Leave unset for the compose default; set explicitly empty to accept any syntactically valid Host (loopback is always allowed). |
| `JELLYMETRICS_IMAGE` | `jellymetrics:local` | Image `compose.yaml` runs; set to a prebuilt tag to skip the local build. |
| `JELLYMETRICS_VERSION` | `dev` | Build arg version label for the local image. |

Binary-only variables (not set by `compose.yaml`; use them when running the
binary directly). Compose pins the listen address to `:8080` and mounts the
named volume at `/data`, which is pre-owned by the container's nonroot user —
overriding those paths in compose breaks the port mapping or volume ownership.

| Variable | Default | Purpose |
| --- | --- | --- |
| `JM_ADDR` | `:8080` | HTTP listen address. |
| `JM_DATA_DIR` | `/data` | Persistent data directory (SQLite, secrets, config, backups). |
| `JM_HEALTH_URL` | derived from `JM_ADDR` (e.g. `http://127.0.0.1:8080/healthz`) | URL used by the in-binary `healthcheck` command. |

See [`.env.example`](.env.example) for a commented starting point.

## How watch time is counted

JellyMetrics refuses to invent durations:

- Activity-log plays (including the imported history) give **play counts and
  start times only** — no duration.
- Observed seconds come only from the live session sampler (every 20 s).
- Duration is **never** inferred by pairing playback start and stop rows.
- Observed time credits only valid consecutive samples where playback position
  advanced, capped by elapsed wall time; pauses, seeks, and gaps don't create
  watch time.
- Coverage is labelled `tracked`, `partial`, or `not_tracked`, and ranges
  before tracking began don't pretend to have watch time.
- Quality is a **read-only shortlist** of explainable, versioned findings — no
  Sonarr/Radarr writes and no file deletion.

Full rules: [docs/analytics-rules.md](docs/analytics-rules.md) and
[docs/quality-rules.md](docs/quality-rules.md).

## Data and backups

Everything persistent lives on one `/data` volume:

- `app.db` (SQLite, WAL) — analytics and catalog state,
- `secrets.json` — the Jellyfin API key and setup secrets (mode `0600`),
- configuration, import checkpoints, and `backups/`.

The app creates a weekly SQLite online backup with `VACUUM INTO` and retains
four. Back up the whole `/data` directory and verify by restoring it. See
[docs/deployment.md](docs/deployment.md) for the backup and restore runbook.

## Development

Requirements: Go 1.27.4 and Bun.

```sh
cd web && bun install --frozen-lockfile && cd ..
make check          # go vet + tests + race, plus frontend check and tests
make build          # builds web/dist, then the static binary in bin/
make image          # the distroless container, frontend embedded
```

Contracts and docs:

- [docs/architecture.md](docs/architecture.md) — runtime, trust model, jobs, packaging.
- [docs/api-contract.md](docs/api-contract.md) — HTTP routes and DTOs.
- [docs/data-model.md](docs/data-model.md) — SQLite schema and semantics.
- [docs/screens.md](docs/screens.md) — per-screen questions, content, states.
- [docs/design-system.md](docs/design-system.md) — tokens, shell, components.
- [docs/jellyfin-contract.md](docs/jellyfin-contract.md) — Jellyfin 12.4 contract.
- [docs/analytics-rules.md](docs/analytics-rules.md) — plays, watch time, ranges, peak hours.
- [docs/quality-rules.md](docs/quality-rules.md) — versioned read-only quality rules.
- [docs/deployment.md](docs/deployment.md) — production, backup, restore.

See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## License

JellyMetrics is licensed under **GPL-3.0-or-later**. See [LICENSE](LICENSE).

Not affiliated with the Jellyfin project.
