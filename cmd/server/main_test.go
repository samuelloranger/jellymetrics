package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuelloranger/jellymetrics/internal/app"
)

func TestVersionCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"version"}, &stdout, &stderr); err != nil {
		t.Fatalf("run version: %v", err)
	}
	if strings.TrimSpace(stdout.String()) != version {
		t.Fatalf("version output = %q, want %q", stdout.String(), version)
	}
}

func TestHelpCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"help"}, &stdout, &stderr); err != nil {
		t.Fatalf("run help: %v", err)
	}
	for _, want := range []string{"healthcheck", "setup-code", "JM_DATA_DIR"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("help lacks %q:\n%s", want, stdout.String())
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"wat"}, &stdout, &stderr); err == nil {
		t.Fatal("run wat succeeded, want error")
	}
	if !strings.Contains(stderr.String(), "Usage:") {
		t.Fatalf("stderr lacks usage:\n%s", stderr.String())
	}
}

func TestSetupCodeCommand(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv(app.EnvDataDir, dataDir)

	var stdout, stderr bytes.Buffer
	if err := run([]string{"setup-code"}, &stdout, &stderr); err != nil {
		t.Fatalf("setup-code: %v", err)
	}
	code := strings.TrimSpace(stdout.String())
	if len(code) != 9 || code[4] != '-' {
		t.Fatalf("code = %q, want XXXX-XXXX", code)
	}

	// Re-reading returns the same code: the operator can ask again until setup.
	stdout.Reset()
	if err := run([]string{"setup-code"}, &stdout, &stderr); err != nil {
		t.Fatalf("setup-code again: %v", err)
	}
	if got := strings.TrimSpace(stdout.String()); got != code {
		t.Fatalf("second code = %q, want %q", got, code)
	}

	// Rotation replaces it.
	stdout.Reset()
	if err := run([]string{"setup-code", "-rotate"}, &stdout, &stderr); err != nil {
		t.Fatalf("setup-code -rotate: %v", err)
	}
	rotated := strings.TrimSpace(stdout.String())
	if rotated == code || len(rotated) != 9 {
		t.Fatalf("rotated code = %q (was %q)", rotated, code)
	}

	// The file is 0600.
	info, err := os.Stat(filepath.Join(dataDir, "secrets.json"))
	if err != nil {
		t.Fatalf("stat secrets: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("secrets mode = %o, want 600", perm)
	}

	// After setup completes, the command stops handing out codes.
	secrets, err := app.OpenSecretStore(filepath.Join(dataDir, "secrets.json"))
	if err != nil {
		t.Fatalf("OpenSecretStore: %v", err)
	}
	if err := secrets.SetAPIKey("0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("SetAPIKey: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"setup-code"}, &stdout, &stderr); err != nil {
		t.Fatalf("setup-code after setup: %v", err)
	}
	if stdout.String() != "" {
		t.Fatalf("stdout after setup = %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), "already complete") {
		t.Fatalf("stderr = %q, want already-complete message", stderr.String())
	}
}

func TestHealthcheckCommand(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	t.Setenv(app.EnvHealthURL, server.URL+"/healthz")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"healthcheck"}, &stdout, &stderr); err != nil {
		t.Fatalf("healthcheck: %v (stderr %q)", err, stderr.String())
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failing.Close()

	t.Setenv(app.EnvHealthURL, failing.URL+"/healthz")
	if err := run([]string{"healthcheck"}, &stdout, &stderr); err == nil {
		t.Fatal("healthcheck against 503 succeeded, want error")
	}
}

func TestHealthcheckUsesAddrWhenNoURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	addr := strings.TrimPrefix(server.URL, "http://")
	t.Setenv(app.EnvHealthURL, "")
	t.Setenv(app.EnvAddr, addr)
	var stdout, stderr bytes.Buffer
	if err := run([]string{"healthcheck"}, &stdout, &stderr); err != nil {
		t.Fatalf("healthcheck: %v", err)
	}
}

func TestServeRejectsBadAddr(t *testing.T) {
	t.Setenv(app.EnvAddr, "not-an-address")
	var stdout, stderr bytes.Buffer
	if err := run(nil, &stdout, &stderr); err == nil {
		t.Fatal("serve with bad address succeeded, want error")
	}
}

func TestHealthcheckFlagOverride(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	t.Setenv(app.EnvHealthURL, "http://127.0.0.1:1/healthz")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"healthcheck", "-url", server.URL + "/healthz"}, &stdout, &stderr); err != nil {
		t.Fatalf("healthcheck with -url: %v", err)
	}
}
