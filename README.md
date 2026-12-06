# JellyMetrics

A calm, mobile-first Jellyfin analytics app for one private server.

## Product scope

- Overview, Activity, Insights, Catalog, read-only Quality, Settings.
- Historical play import from the Jellyfin activity log.
- Live observed watch time from conservative `/Sessions` sampling.
- Watch podium ranked by play count, with observed watch time as context.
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

Commands are finalized by the implementation lanes. The intended gates are:

```sh
go test ./...
go test -race ./...
go vet ./...
cd web && bun install --frozen-lockfile && bun run build
cd web && bun run test
docker build -t jellymetrics:test .
```
