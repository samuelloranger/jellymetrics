# Contributing

Thanks for helping. JellyMetrics is a small, opinionated app: one Go binary,
one embedded Svelte frontend, one container. Keep changes focused and honest.

## Before you change behavior

Read the contracts in `docs/` first; they are the source of truth:

- `docs/architecture.md` — runtime, trust model, jobs, packaging.
- `docs/api-contract.md` — HTTP routes and snake_case DTOs.
- `docs/data-model.md` — SQLite schema and duration semantics.
- `docs/analytics-rules.md` — plays, watch time, ranges, peak hours, coverage.
- `docs/quality-rules.md` — versioned read-only quality rules.
- `docs/screens.md` — per-screen content, states, and questions.
- `docs/design-system.md` — tokens, shell, components.
- `docs/jellyfin-contract.md` — verified Jellyfin 12.4 auth and fields.
- `docs/deployment.md` — production, backup, restore.

Contract changes belong in the same PR as the code that needs them. Do not
invent a second store interface or incompatible DTOs.

## Dev setup

Requirements: Go 1.27.4, Bun, Docker (for the image), optionally Node as a
frontend build fallback.

```sh
cd web && bun install --frozen-lockfile && cd ..
make check     # go vet + go test + race, plus frontend check and tests
make build     # builds web/dist then the static binary in bin/
make image     # distroless container with the frontend embedded
```

`go test ./...`, `go test -race ./...`, and `go vet ./...` work standalone; the
frontend has `bun run check`, `bun run test`, and `bun run build` inside
`web/`. The binary embeds `web/dist`, so run `make web` before a bare
`go build` if you want a served frontend.

## Non-negotiables

- No app login after one-time setup. Network isolation is access control.
- Never send the Jellyfin API key to the browser, logs, fixtures, or API
  responses.
- Activity-log plays have no duration. Observed seconds come only from the
  live session sampler. Never infer duration by pairing playback start/stop
  rows.
- Observed watch time credits only valid consecutive samples.
- All Jellyfin users are included, including hidden users.
- The service worker never caches `/api/*`.
- Quality is read-only in v1: no Sonarr/Radarr writes, no file deletion.
- Use video width, not height, for quality rules.
- One app container, one `/data` volume, one replica.
- Brand mark is **Swept Fin** (`brand/jellymetrics-mark.svg`,
  `brand/jellymetrics-icon.svg`); do not reuse, rotate, or contain Jellyfin's
  nested-triangle logo. Use the amber/black palette from
  `docs/design-system.md`.

## Pull requests

- Small, focused changes with a clear reason. Split unrelated work.
- New non-trivial logic (a branch, loop, parser, security path, or script)
  comes with a small test or assert-based self-check.
- Update the relevant contract docs when behavior, API, schema, or rules
  change.
- Run `make check` and `make build` (and `make image` for packaging changes)
  before opening the PR.
- Do not include personal deployment details (hostnames, domains, paths,
  tokens, or site-specific setup) in code, docs, or PR descriptions.
- Describe what you changed, how you verified it, and any risk or follow-up.

By contributing, you agree your contribution is licensed under
GPL-3.0-or-later (see `LICENSE`).
