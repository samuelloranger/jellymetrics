# Wave 1 contracts

## Module and shared boundary

- Go module: `github.com/samuelloranger/jellymetrics`.
- `internal/ports/store.go` is the shared persistence contract for Wave 1.
- The backend foundation implements it in `internal/store`.
- Ingestion consumes it and tests with fakes; it must not define a competing
  store interface or edit `internal/ports` without orchestrator approval.
- The frontend depends only on `docs/api-contract.md`.

## Backend foundation

Owns `cmd/server/`, `internal/app/`, `internal/httpapi/`, `internal/store/`,
`internal/migrations/`, root Go dependencies, and `Makefile`.

The setup path depends on a narrow server-info client interface owned by
`internal/app`; ingestion supplies the real Jellyfin implementation at
integration. Setup handlers must compile and test with a fake client.

## Ingestion

Owns `internal/jellyfin/`, `internal/history/`, `internal/ingest/`,
`internal/sampler/`, `internal/jobs/`, and sanitized fixtures under
`internal/jellyfin/testdata/`.

Use only the Go standard library in this lane. The Jellyfin client uses
`Authorization: MediaBrowser Token="<key>"`. Historical play rows never carry
duration. Observed duration is computed only from valid consecutive session
samples.

## Frontend shell

Owns `web/`. Use the approved Swept Fin assets in `brand/`. The service worker
must never cache `/api/*`. Setup is the only unauthenticated flow; the rest of
the app has no login session.

## Integration

The orchestrator integrates all three lanes on a feature branch, wires the real
Jellyfin client and store into the app, reruns every gate, and reviews every
touched file before handoff.
