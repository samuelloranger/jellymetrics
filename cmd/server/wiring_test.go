package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/app"
	"github.com/samuelloranger/jellymetrics/internal/httpapi"
)

// fakeJellyfin serves the three endpoints ingestion needs. The activity log has
// two rows and an empty page after them, which is how a completed walk ends.
func fakeJellyfin(t *testing.T, activityHits *atomic.Int64) *httptest.Server {
	t.Helper()

	activity := `{"Items":[
		{"Id":2,"Date":"2025-07-12T20:15:00.0000000Z","Type":"playback.start",
		 "ItemId":"0a1b2c3d-1111-4111-8111-000000000001","UserId":"8f0c0d00-2222-4222-8222-00000000000a",
		 "Name":"Playback started","Severity":"Information"},
		{"Id":1,"Date":"2025-07-12T21:42:11.1234567Z","Type":"playback.stop",
		 "ItemId":"0a1b2c3d-1111-4111-8111-000000000001","UserId":"8f0c0d00-2222-4222-8222-00000000000a",
		 "Name":"Playback stopped","Severity":"Information"}
	],"StartIndex":0,"TotalRecordCount":2}`

	mux := http.NewServeMux()
	mux.HandleFunc("/System/Info", func(w http.ResponseWriter, r *http.Request) {
		assertAuth(t, r)
		writeJSON(t, w, `{"ServerName":"Test","Id":"srv","ProductName":"Jellyfin","Version":"12.4.0"}`)
	})
	mux.HandleFunc("/System/ActivityLog/Entries", func(w http.ResponseWriter, r *http.Request) {
		assertAuth(t, r)
		activityHits.Add(1)
		if r.URL.Query().Get("startIndex") != "" && r.URL.Query().Get("startIndex") != "0" {
			writeJSON(t, w, `{"Items":[],"StartIndex":1,"TotalRecordCount":2}`)
			return
		}
		writeJSON(t, w, activity)
	})
	mux.HandleFunc("/Users", func(w http.ResponseWriter, r *http.Request) {
		assertAuth(t, r)
		writeJSON(t, w, `[{"Name":"ada","Id":"8f0c0d00-2222-4222-8222-00000000000a",
			"LastActivityDate":"2025-07-12T20:18:40.0000000Z","Policy":{"IsHidden":false}}]`)
	})
	mux.HandleFunc("/Sessions", func(w http.ResponseWriter, r *http.Request) {
		assertAuth(t, r)
		writeJSON(t, w, `[]`)
	})
	mux.HandleFunc("/Items/Counts", func(w http.ResponseWriter, r *http.Request) {
		assertAuth(t, r)
		writeJSON(t, w, `{"MovieCount":0,"SeriesCount":0,"EpisodeCount":0,"ItemCount":0}`)
	})
	mux.HandleFunc("/Items", func(w http.ResponseWriter, r *http.Request) {
		assertAuth(t, r)
		writeJSON(t, w, `{"Items":[],"TotalRecordCount":0,"StartIndex":0}`)
	})
	mux.HandleFunc("/Items/missing/Images/Primary", func(w http.ResponseWriter, r *http.Request) {
		assertAuth(t, r)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("png"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func assertAuth(t *testing.T, r *http.Request) {
	t.Helper()
	const want = `MediaBrowser Token="test-api-key"`
	if got := r.Header.Get("Authorization"); got != want {
		t.Errorf("%s %s auth header = %q, want %q", r.Method, r.URL.Path, got, want)
	}
	if strings.Contains(r.URL.String(), "test-api-key") {
		t.Errorf("API key leaked into the URL %q", r.URL.String())
	}
}

func writeJSON(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if _, err := io.WriteString(w, body); err != nil {
		t.Errorf("write response: %v", err)
	}
}

// TestIngestionWiringSetupStartsBackfill is the integration seam: setup verifies
// the server through the wiring, and the import hook starts a real schedule that
// walks the activity log through the real client.
func TestIngestionWiringSetupStartsBackfill(t *testing.T) {
	var hits atomic.Int64
	server := fakeJellyfin(t, &hits)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	wiring := newIngestionWiring(logger)
	application, err := app.New(context.Background(), app.Options{
		Config:          app.Config{Addr: "127.0.0.1:0", DataDir: t.TempDir(), LogLevel: slog.LevelError},
		Paths:           app.PathsFor(t.TempDir()),
		Logger:          logger,
		ServerInfo:      wiring.ServerInfoClient,
		HistoryImporter: wiring,
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(func() { _ = application.Close() })
	wiring.Attach(application)
	t.Cleanup(wiring.Stop)

	// Before setup there is no key, so Start must decline instead of polling.
	started, err := wiring.Start(context.Background())
	if err != nil {
		t.Fatalf("Start before setup: %v", err)
	}
	if started {
		t.Fatal("Start before setup reported a running schedule")
	}
	if wiring.Runner() != nil {
		t.Fatal("runner exists before setup")
	}

	code := application.Secrets().Snapshot().BootstrapCode
	if code == "" {
		t.Fatal("no bootstrap code generated")
	}
	result, err := application.Setup().Submit(context.Background(), app.SetupInput{
		BootstrapCode: code,
		JellyfinURL:   server.URL,
		APIKey:        "test-api-key",
		Timezone:      "America/Toronto",
	})
	if err != nil {
		t.Fatalf("setup submit: %v", err)
	}
	if result.ServerVersion != "12.4.0" {
		t.Errorf("server version = %q, want 12.4.0", result.ServerVersion)
	}
	if !result.ImportStarted {
		t.Error("setup did not report the import as started")
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		state, err := application.Store().GetHistoryImportState(context.Background())
		if err != nil {
			t.Fatalf("read import state: %v", err)
		}
		if state.Status == "complete" {
			if state.ImportedCount != 2 {
				t.Errorf("imported_count = %d, want 2", state.ImportedCount)
			}
			if state.OldestEntryAt == nil || state.NewestEntryAt == nil {
				t.Error("import did not record the entry bounds")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("import did not complete, state = %+v, activity hits = %d", state, hits.Load())
		}
		time.Sleep(20 * time.Millisecond)
	}

	// The backfill must have run against the fake server, with the key in the
	// header only.
	if hits.Load() == 0 {
		t.Fatal("activity log was never requested")
	}

	// Settings must still be browser-safe: no key in the view.
	view, err := application.Settings(context.Background())
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	encoded, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal settings: %v", err)
	}
	if strings.Contains(string(encoded), "test-api-key") {
		t.Fatal("API key appeared in the settings view")
	}

	// A second Start is a no-op that reports the running schedule.
	if started, err := wiring.Start(context.Background()); err != nil || !started {
		t.Fatalf("second Start = %v, %v; want true, nil", started, err)
	}
	if wiring.Service() == nil || wiring.Runner() == nil {
		t.Fatal("service or runner missing after start")
	}
	if wiring.Client() == nil {
		t.Fatal("client missing after start")
	}

	// The catalog schedule is registered alongside ingestion.
	catalogRegistered := false
	for _, status := range wiring.Runner().Status() {
		if status.Type == "catalog_sync" {
			catalogRegistered = true
		}
	}
	if !catalogRegistered {
		t.Fatal("catalog_sync job was not registered")
	}

	// The image source is wired once setup exists and proxies through the client.
	image, err := wiring.ImageSource().ItemImage(context.Background(), "missing", 480)
	if err != nil {
		t.Fatalf("image proxy after setup: %v", err)
	}
	if image.ContentType != "image/png" || string(image.Data) != "png" {
		t.Fatalf("image = %#v", image)
	}

	wiring.Stop()
	if wiring.Runner() != nil {
		t.Fatal("runner still attached after Stop")
	}
	if wiring.Client() != nil {
		t.Fatal("client still attached after Stop")
	}
	if _, err := wiring.ImageSource().ItemImage(context.Background(), "missing", 480); !errors.Is(err, httpapi.ErrNotConfigured) {
		t.Fatalf("image source after Stop = %v, want ErrNotConfigured", err)
	}
}

// TestServerInfoClientRejectsBadURL proves the factory fails closed instead of
// returning a client that would panic or dial garbage.
func TestServerInfoClientRejectsBadURL(t *testing.T) {
	wiring := newIngestionWiring(slog.New(slog.NewTextHandler(io.Discard, nil)))
	client := wiring.ServerInfoClient("ftp://nope", "test-api-key")
	if _, err := client.ServerInfo(context.Background()); err == nil {
		t.Fatal("expected an error for an unsupported scheme")
	}
}

// TestConnectionReporterMirrorsFailure proves Settings stops claiming
// "Connected" when Jellyfin fails, and recovers when it works again.
func TestConnectionReporterMirrorsFailure(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := app.New(context.Background(), app.Options{
		Config: app.Config{Addr: "127.0.0.1:0", DataDir: t.TempDir(), LogLevel: slog.LevelError},
		Paths:  app.PathsFor(t.TempDir()),
		Logger: logger,
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(func() { _ = application.Close() })

	if err := application.Store().SetSettings(context.Background(), map[string]string{
		app.SettingSetupComplete:    "true",
		app.SettingLastConnectionOK: "true",
	}); err != nil {
		t.Fatalf("seed settings: %v", err)
	}

	reporter := &connectionReporter{application: application, logger: logger}
	reporter.report(context.Background(), false)

	view, err := application.Settings(context.Background())
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	if view.ConnectionOK {
		t.Fatal("connection_ok stayed true after a reported failure")
	}

	reporter.report(context.Background(), true)
	view, err = application.Settings(context.Background())
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	if !view.ConnectionOK {
		t.Fatal("connection_ok did not recover after a success")
	}

	// An unchanged result still moves "last tested".
	if err := application.RecordConnectionTest(context.Background(), true, time.Unix(0, 0)); err != nil {
		t.Fatalf("RecordConnectionTest: %v", err)
	}
	reporter.report(context.Background(), true)
	if view, err = application.Settings(context.Background()); err != nil {
		t.Fatalf("settings: %v", err)
	}
	if view.LastConnectionTestAt == nil || view.LastConnectionTestAt.Year() < 2000 {
		t.Fatalf("last tested = %v, want the latest report", view.LastConnectionTestAt)
	}
}
