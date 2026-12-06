# Implementation plan

## Shared contracts

`docs/api-contract.md`, `docs/data-model.md`, and `docs/wave1-contracts.md` are the
source of truth. Contract changes are owned by the orchestrator. Lanes must not
invent incompatible DTOs, store interfaces, or table ownership.

## Wave 1 — three parallel lanes

### Backend foundation

Owns:

- `cmd/server/`
- `internal/app/`
- `internal/httpapi/` foundation and setup/status/settings handlers
- `internal/store/`
- `internal/migrations/`
- root `go.mod`, `go.sum`, `Makefile`
- binary `healthcheck` and `setup-code` commands

Gate: migrations, `/data` config, protected one-time setup, health/readiness,
setup status, safe settings, origin/host checks, and backup/restore smoke test.

### Jellyfin ingestion

Owns:

- `internal/jellyfin/`
- `internal/history/`
- `internal/ingest/`
- `internal/sampler/`
- `internal/jobs/`
- Jellyfin fixtures under `internal/jellyfin/testdata/`

Depends on store interfaces from the foundation lane. Gate: immediate resumable
backfill, idempotent 5-minute log polling, 20-second session sampling,
seek/gap-safe observed-time aggregation, all-user handling, and fixture tests.

### Frontend shell/PWA

Owns:

- `web/`
- daisyUI theme and design tokens
- app shell, routing, API client, setup page, service worker, manifest/icons

Depends on the API contract, not backend implementation. Gate: responsive shell,
no app login, setup flow, private-data-safe caching, update prompt, accessibility,
and production build.

## Wave 2 — two parallel lanes

### Analytics and quality backend

Owns `internal/analytics/`, `internal/quality/`, related handlers and tests.
Rules are locked in `docs/analytics-rules.md` and `docs/quality-rules.md`.
Gate: play-count podium, coverage-aware peak hours, observed-only watch time,
catalog coverage, width-based quality findings, and DST tests.

### Screen integration

Owns feature routes/components under `web/src/` and E2E tests. Screen content and
states are locked in `docs/screens.md`. Gate: Overview, Activity, Insights,
Catalog, Quality, Settings, and all required data states work against the
contract.

## Wave 3 — packaging and verification

Owns Dockerfile, Compose, embedded assets, deployment docs, backup/restore docs,
and operational tests. Gate: one distroless container, one `/data` volume,
in-process jobs, binary healthcheck, fresh install, restart persistence, PWA over
HTTPS, and full acceptance suite.

## Verification gates

```sh
go test ./...
go test -race ./...
go vet ./...
cd web && bun install --frozen-lockfile && bun run build
cd web && bun run test
docker build -t jellymetrics:test .
```

Additional checks:

- Jellyfin 12.4.0 contract test against sanitized fixtures.
- History import is idempotent and resumes after restart.
- Historical duration is never inferred.
- Observed time excludes seeks and long sampling gaps.
- Podium ranks by plays; observed time is secondary.
- Peak hours are correct across DST boundaries.
- 1920x960 is not flagged by height; 720x576 may be flagged.
- No API key reaches browser, logs, fixtures, or API responses.
- Service worker never caches `/api/*`.
- Production Compose starts exactly one app container.

## Review

Each lane returns a verified branch/commit and a concise summary. The orchestrator
reads every touched file, reruns gates, confirms HEAD, integrates the lanes, and
spawns an independent reviewer before final handoff.
