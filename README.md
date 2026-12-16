# JellyMetrics

A calm, mobile-first Jellyfin analytics app for one private server.

## Product scope

- Overview, Activity, Insights, Catalog, Quality review with per-title exclusions,
  Settings.
- Historical play import from the Jellyfin activity log.
- Live observed watch time from conservative `/Sessions` sampling.
- Watch podium ranked by observed watch time, with plays as the tie-break.
- Most-watched titles ranked by plays, with unique viewers and observed
  watch time as context.
- Report ranges: 7d / 30d / 90d / 12m / all-time presets or a custom
  from–to span, with previous-period KPIs on the overview.
- Peak hours based on playback starts in the configured timezone.
- Full PWA with private-data-safe caching.
- LAN/VPN-only access with no app login after one-time setup.

## Production shape

One distroless container serves the Go API and embedded Svelte assets. SQLite,
configuration, the Jellyfin API key, setup state, and import checkpoints live on
one persistent `/data` volume. All scheduled jobs run inside the Go process.

## Documentation

- `docs/architecture.md` — system design and operational rules.
- `docs/api-contract.md` — HTTP/DTO contract for frontend and backend lanes.
- `docs/data-model.md` — SQLite schema and semantics.
- `docs/design-system.md` — visual and interaction rules.
- `docs/screens.md` — per-screen questions, content, and states.
- `docs/jellyfin-contract.md` — verified Jellyfin 12.4 auth, endpoints, and fields.
- `docs/wave1-contracts.md` — shared Go module and store boundary.
- `docs/analytics-rules.md` — play, watch-time, range, and peak-hour semantics.
- `docs/quality-rules.md` — versioned read-only quality rules.
- `docs/deployment.md` — production, backup, and recovery runbook.
- `docs/implementation-plan.md` — waves, ownership, and acceptance gates.

## Local commands

```sh
make check          # go vet + tests + race, plus frontend check and tests
make build          # builds web/dist, then the static binary in bin/
make image          # the distroless container, frontend embedded
docker compose up -d
docker compose run --rm jellymetrics setup-code   # one-time bootstrap code
```

The binary embeds `web/dist`, so run `make web` before a bare `go build` if you
want a served frontend; without it the server answers 503 on app routes and the
API still works.
