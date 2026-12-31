# AGENTS.md

JellyMetrics is a LAN/VPN-only Jellyfin analytics app: Go backend, SQLite,
Svelte frontend, one distroless production container.

## Contracts

Read these before changing behavior:

- `docs/architecture.md` — runtime, trust model, jobs, packaging.
- `docs/api-contract.md` — HTTP routes and snake_case DTOs.
- `docs/data-model.md` — SQLite schema and duration semantics.
- `docs/jellyfin-contract.md` — verified Jellyfin 12.4 auth and fields.
- `docs/analytics-rules.md` — plays, ranges, peak hours, coverage.
- `docs/quality-rules.md` — versioned read-only quality rules.
- `docs/screens.md` — per-screen questions, content, and states.
- `docs/design-system.md` — tokens, shell, components.
- `docs/deployment.md` — production, backup, restore.
- `SECURITY.md` — vulnerability reporting and deployment security.
- `CONTRIBUTING.md` — development workflow and contribution guidance.

Update the relevant contract docs alongside behavior changes. Do not invent a
second store interface or incompatible DTOs.

## Commands

```sh
go test ./...
go test -race ./...
go vet ./...
cd web && bun install --frozen-lockfile
cd web && bun run build
cd web && bun run test
docker build -t jellymetrics:test .
```

Go module: `github.com/samuelloranger/jellymetrics`. Bun is the frontend package
manager. Use Go 1.27.4.

## Non-negotiables

- No app login after one-time setup. Network isolation is access control.
- Never send the Jellyfin API key to the browser, logs, fixtures, or API responses.
- Activity-log plays with no observed session have no duration. Never infer
  duration by pairing playback start/stop rows; observed seconds attach only
  from a sampler session matched to the start.
- Observed watch time credits only valid consecutive session samples.
- All Jellyfin users are included, including hidden users.
- The service worker never caches `/api/*`.
- Quality is read-only in v1: no Sonarr/Radarr writes, no file deletion.
- Use video width, not height, for quality rules.
- One app container and one `/data` volume. Run one replica.

## Brand

Approved mark: **Swept Fin**. Use `brand/jellymetrics-mark.svg` and
`brand/jellymetrics-icon.svg`. Do not reuse, rotate, or contain Jellyfin's
nested-triangle logo. Use the amber/black palette from `docs/design-system.md`.
