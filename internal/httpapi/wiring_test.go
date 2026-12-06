package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/app"
)

type wiringImporter struct {
	calls int
}

func (w *wiringImporter) TriggerInitialImport(context.Context) (bool, error) {
	w.calls++
	return true, nil
}

// TestWiringEndToEnd drives the real app + httpapi stack through first-run
// setup, proving the contract fields line up and secrets never surface.
func TestWiringEndToEnd(t *testing.T) {
	dir := t.TempDir()
	logs := &bytes.Buffer{}
	importer := &wiringImporter{}

	application, err := app.New(context.Background(), app.Options{
		Config: app.Config{DataDir: filepath.Join(dir, "data")},
		Paths:  app.PathsFor(filepath.Join(dir, "data")),
		Logger: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Now:    func() time.Time { return time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC) },
		ServerInfo: func(string, string) app.ServerInfoClient {
			return app.StaticServerInfoClient{Version: "12.4.0"}
		},
		HistoryImporter: importer,
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(func() { _ = application.Close() })

	handler := New(Deps{
		Setup:    application.Setup(),
		Settings: application,
		Ready:    application.Readiness,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	code := application.Secrets().Snapshot().BootstrapCode
	if code == "" {
		t.Fatal("no bootstrap code")
	}

	call := func(request *http.Request) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	// Before setup.
	recorder := call(httptest.NewRequest(http.MethodGet, "/api/v1/setup/status", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status endpoint = %d", recorder.Code)
	}
	var status setupStatusResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !status.SetupRequired || status.SetupComplete {
		t.Fatalf("status = %#v", status)
	}

	recorder = call(httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("readyz = %d (%s)", recorder.Code, recorder.Body)
	}

	// Wrong code is rejected without consuming the real one.
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup",
		strings.NewReader(`{"bootstrap_code":"NOPE-2345","jellyfin_url":"http://jellyfin.lan:8096/","api_key":"0123456789abcdef0123456789abcdef","timezone":"America/Toronto"}`))
	request.Header.Set("Content-Type", "application/json")
	recorder = call(request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("wrong code = %d (%s)", recorder.Code, recorder.Body)
	}

	// Correct setup.
	body := `{"bootstrap_code":"` + code + `","jellyfin_url":"http://jellyfin.lan:8096/","api_key":"0123456789abcdef0123456789abcdef","timezone":"America/Toronto"}`
	request = httptest.NewRequest(http.MethodPost, "/api/v1/setup", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://jellymetrics.lan")
	request.Host = "jellymetrics.lan"
	recorder = call(request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("setup = %d (%s)", recorder.Code, recorder.Body)
	}
	var setupResult setupResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &setupResult); err != nil {
		t.Fatalf("decode setup: %v", err)
	}
	if !setupResult.OK || setupResult.SetupRequired || !setupResult.ImportStarted || setupResult.ServerVersion != "12.4.0" {
		t.Fatalf("setup response = %#v", setupResult)
	}
	if importer.calls != 1 {
		t.Fatalf("import calls = %d, want 1", importer.calls)
	}

	// After setup.
	recorder = call(httptest.NewRequest(http.MethodGet, "/api/v1/setup/status", nil))
	if err := json.Unmarshal(recorder.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if status.SetupRequired || !status.SetupComplete || status.ServerVersion != "12.4.0" {
		t.Fatalf("status = %#v", status)
	}
	if status.TrackingStartedAt == nil || *status.TrackingStartedAt != "2026-12-06T12:00:00Z" {
		t.Fatalf("tracking_started_at = %v", status.TrackingStartedAt)
	}

	recorder = call(httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil))
	var settings settingsResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &settings); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if settings.JellyfinURL != "http://jellyfin.lan:8096" {
		t.Fatalf("settings url = %q", settings.JellyfinURL)
	}
	if settings.Timezone != "America/Toronto" || !settings.SetupComplete || !settings.ConnectionOK {
		t.Fatalf("settings = %#v", settings)
	}
	if settings.LastConnectionTestAt == nil {
		t.Fatal("last_connection_test_at missing")
	}

	// Replay is refused.
	request = httptest.NewRequest(http.MethodPost, "/api/v1/setup", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Host = "jellymetrics.lan"
	recorder = call(request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("replay = %d (%s)", recorder.Code, recorder.Body)
	}

	// Secrets never reach a response body or the logs.
	for _, response := range []*httptest.ResponseRecorder{recorder} {
		if strings.Contains(response.Body.String(), "0123456789abcdef0123456789abcdef") {
			t.Fatal("api key in response body")
		}
		if strings.Contains(response.Body.String(), code) {
			t.Fatal("bootstrap code in response body")
		}
	}
	if strings.Contains(logs.String(), "0123456789abcdef0123456789abcdef") {
		t.Fatal("api key in logs")
	}
	if strings.Contains(logs.String(), code) {
		t.Fatal("bootstrap code in logs")
	}

	info, err := os.Stat(application.Paths().Secrets)
	if err != nil {
		t.Fatalf("stat secrets: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("secrets mode = %o, want 600", perm)
	}
}
