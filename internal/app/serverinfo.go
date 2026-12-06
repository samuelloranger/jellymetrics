package app

import (
	"context"
	"errors"
)

// ServerInfo is the narrow slice of GET /System/Info that setup needs. Jellyfin
// 12.4.0 returns SystemInfo with a Version string.
type ServerInfo struct {
	Version string
}

// ServerInfoClient verifies one Jellyfin base URL and API key. The real
// implementation lives in internal/jellyfin (ingestion lane) and is injected at
// integration; this package only owns the interface so setup can be tested
// without a live server.
type ServerInfoClient interface {
	ServerInfo(ctx context.Context) (ServerInfo, error)
}

// ServerInfoClientFactory builds a client for one base URL and key. Each setup
// attempt uses its own client so a failed attempt leaves no state behind.
type ServerInfoClientFactory func(baseURL, apiKey string) ServerInfoClient

// UnavailableServerInfoClient is the boot default before ingestion is wired. It
// fails closed: setup reports the server as unreachable instead of pretending a
// key works.
type UnavailableServerInfoClient struct{}

// ServerInfo always returns ErrServerUnreachable.
func (UnavailableServerInfoClient) ServerInfo(context.Context) (ServerInfo, error) {
	return ServerInfo{}, errors.New("app: no Jellyfin server-info client wired")
}

// StaticServerInfoClient is a fake for tests and local development.
type StaticServerInfoClient struct {
	Version string
	Err     error
}

// ServerInfo returns the configured version or error.
func (c StaticServerInfoClient) ServerInfo(context.Context) (ServerInfo, error) {
	if c.Err != nil {
		return ServerInfo{}, c.Err
	}
	return ServerInfo{Version: c.Version}, nil
}

// UnavailableServerInfoFactory is the boot default factory.
func UnavailableServerInfoFactory(string, string) ServerInfoClient {
	return UnavailableServerInfoClient{}
}

// HistoryImporter is the hook setup uses to start the immediate activity-log
// backfill. Real ingestion supplies it at integration; the no-op keeps setup
// working (and honest about import_started=false) before then.
type HistoryImporter interface {
	// TriggerInitialImport starts a backfill. started reports whether work was
	// actually queued; an error means the request failed.
	TriggerInitialImport(ctx context.Context) (started bool, err error)
}

// NoopHistoryImporter is used until ingestion is wired.
type NoopHistoryImporter struct{}

// TriggerInitialImport queues nothing and reports that it did nothing.
func (NoopHistoryImporter) TriggerInitialImport(context.Context) (bool, error) {
	return false, nil
}
