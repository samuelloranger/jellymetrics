package main

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/app"
)

// TestRestartKeepsSetupAndImportIdentity is the restart gate: setup, the
// imported history and the import checkpoint survive a process restart, and a
// second walk of the same log imports nothing new.
func TestRestartKeepsSetupAndImportIdentity(t *testing.T) {
	var hits atomic.Int64
	server := fakeJellyfin(t, &hits)
	dataDir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	open := func() (*app.App, *ingestionWiring) {
		t.Helper()
		wiring := newIngestionWiring(logger)
		application, err := app.New(context.Background(), app.Options{
			Config:          app.Config{Addr: "127.0.0.1:0", DataDir: dataDir, LogLevel: slog.LevelError},
			Paths:           app.PathsFor(dataDir),
			Logger:          logger,
			ServerInfo:      wiring.ServerInfoClient,
			HistoryImporter: wiring,
		})
		if err != nil {
			t.Fatalf("app.New: %v", err)
		}
		wiring.Attach(application)
		return application, wiring
	}

	application, wiring := open()
	code := application.Secrets().Snapshot().BootstrapCode
	if _, err := application.Setup().Submit(context.Background(), app.SetupInput{
		BootstrapCode: code,
		JellyfinURL:   server.URL,
		APIKey:        "test-api-key",
		Timezone:      "America/Toronto",
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	waitForImport(t, application, 2)

	wiring.Stop()
	if err := application.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Restart: same /data, new process state.
	restarted, restartedWiring := open()
	t.Cleanup(func() { restartedWiring.Stop() })
	t.Cleanup(func() { _ = restarted.Close() })

	status, err := restarted.Setup().Status(context.Background())
	if err != nil {
		t.Fatalf("status after restart: %v", err)
	}
	if !status.SetupComplete || status.SetupRequired {
		t.Fatalf("setup state lost: %+v", status)
	}
	if status.TrackingStartedAt == nil {
		t.Error("tracking start lost across restart")
	}

	state, err := restarted.Store().GetHistoryImportState(context.Background())
	if err != nil {
		t.Fatalf("import state after restart: %v", err)
	}
	if state.Status != "complete" || state.ImportedCount != 2 {
		t.Fatalf("import state after restart = %+v, want complete/2", state)
	}

	// A second full walk must insert nothing: the source keys are stable.
	before := hits.Load()
	started, err := restartedWiring.Start(context.Background())
	if err != nil || !started {
		t.Fatalf("start after restart = %v, %v", started, err)
	}
	service := restartedWiring.Service()
	if service == nil {
		t.Fatal("no ingestion service after restart")
	}
	if _, err := service.RunActivityImport(context.Background()); err != nil {
		t.Fatalf("re-import: %v", err)
	}
	after, err := restarted.Store().GetHistoryImportState(context.Background())
	if err != nil {
		t.Fatalf("import state after re-import: %v", err)
	}
	if after.ImportedCount != 2 {
		t.Fatalf("re-import changed imported_count to %d, want 2", after.ImportedCount)
	}
	if hits.Load() <= before {
		t.Fatal("re-import did not hit the server, so idempotency was not exercised")
	}
}

// waitForImport blocks until the history import reports complete.
func waitForImport(t *testing.T, application *app.App, want int64) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		state, err := application.Store().GetHistoryImportState(context.Background())
		if err != nil {
			t.Fatalf("read import state: %v", err)
		}
		if state.Status == "complete" {
			if state.ImportedCount != want {
				t.Fatalf("imported_count = %d, want %d", state.ImportedCount, want)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("import did not complete: %+v", state)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
