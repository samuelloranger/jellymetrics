package app

import (
	"log/slog"
	"os"
	"strings"
	"testing"
)

func TestConfigFromEnvDefaults(t *testing.T) {
	cfg, err := ConfigFromEnv(func(string) string { return "" })
	if err != nil {
		t.Fatalf("ConfigFromEnv: %v", err)
	}
	if cfg.Addr != DefaultAddr || cfg.DataDir != DefaultDataDir {
		t.Fatalf("defaults = %#v", cfg)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Fatalf("log level = %v, want info", cfg.LogLevel)
	}
	if len(cfg.AllowedHosts) != 0 {
		t.Fatalf("allowed hosts = %#v, want empty", cfg.AllowedHosts)
	}
}

func TestConfigFromEnvValues(t *testing.T) {
	env := map[string]string{
		EnvAddr:         "172.25.0.1:8788",
		EnvDataDir:      "/srv/jellymetrics",
		EnvAllowedHosts: " metrics.lan , jellymetrics.example.test ,, ",
		EnvLogLevel:     "DEBUG",
	}
	cfg, err := ConfigFromEnv(func(key string) string { return env[key] })
	if err != nil {
		t.Fatalf("ConfigFromEnv: %v", err)
	}
	if cfg.Addr != "172.25.0.1:8788" || cfg.DataDir != "/srv/jellymetrics" {
		t.Fatalf("config = %#v", cfg)
	}
	if got := strings.Join(cfg.AllowedHosts, "|"); got != "metrics.lan|jellymetrics.example.test" {
		t.Fatalf("allowed hosts = %q", got)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Fatalf("log level = %v, want debug", cfg.LogLevel)
	}
}

func TestConfigFromEnvRejectsBadValues(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"addr without port": {EnvAddr: "nope"},
		"unknown log level": {EnvLogLevel: "verbose"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ConfigFromEnv(func(key string) string { return env[key] }); err == nil {
				t.Fatal("ConfigFromEnv accepted invalid value, want error")
			}
		})
	}
}

func TestHealthURLFromAddr(t *testing.T) {
	cases := map[string]string{
		":8080":           "http://127.0.0.1:8080/healthz",
		"0.0.0.0:9000":    "http://127.0.0.1:9000/healthz",
		"127.0.0.1:8080":  "http://127.0.0.1:8080/healthz",
		"172.25.0.1:7420": "http://172.25.0.1:7420/healthz",
		"[::]:8080":       "http://127.0.0.1:8080/healthz",
		"garbage":         "http://127.0.0.1:8080/healthz",
	}
	for addr, want := range cases {
		if got := HealthURLFromAddr(addr); got != want {
			t.Errorf("HealthURLFromAddr(%q) = %q, want %q", addr, got, want)
		}
	}
}

func TestNormalizeServerURL(t *testing.T) {
	valid := map[string]string{
		"http://jellyfin.lan:8096":            "http://jellyfin.lan:8096",
		"http://jellyfin.lan:8096/":           "http://jellyfin.lan:8096",
		"https://media.example.com/jellyfin/": "https://media.example.com/jellyfin",
		"  http://10.0.0.2:8096  ":            "http://10.0.0.2:8096",
	}
	for raw, want := range valid {
		got, err := normalizeServerURL(raw)
		if err != nil {
			t.Errorf("normalizeServerURL(%q) error: %v", raw, err)
			continue
		}
		if got != want {
			t.Errorf("normalizeServerURL(%q) = %q, want %q", raw, got, want)
		}
	}

	invalid := []string{
		"",
		"jellyfin.lan:8096",
		"ftp://jellyfin.lan",
		"http://",
		"http://user:pass@jellyfin.lan:8096",
		"http://jellyfin.lan:8096?api_key=x",
		"http://jellyfin.lan:8096/#x",
	}
	for _, raw := range invalid {
		if _, err := normalizeServerURL(raw); err == nil {
			t.Errorf("normalizeServerURL(%q) succeeded, want error", raw)
		}
	}
}

func TestPathEnsure(t *testing.T) {
	dir := t.TempDir()
	paths := PathsFor(dir + "/data")
	if err := paths.Ensure(); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	for _, path := range []string{paths.DataDir, paths.Backups} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %q: %v", path, err)
		}
		if !info.IsDir() {
			t.Fatalf("%q is not a directory", path)
		}
	}
	if paths.Database != dir+"/data/app.db" || paths.Secrets != dir+"/data/secrets.json" {
		t.Fatalf("paths = %#v", paths)
	}
}
