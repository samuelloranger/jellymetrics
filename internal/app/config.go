package app

import (
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
)

// Environment variables. The prefix is short because they show up in Compose
// files and the distroless image has no other configuration channel.
const (
	EnvAddr         = "JM_ADDR"
	EnvDataDir      = "JM_DATA_DIR"
	EnvAllowedHosts = "JM_ALLOWED_HOSTS"
	EnvLogLevel     = "JM_LOG_LEVEL"
	EnvHealthURL    = "JM_HEALTH_URL"
)

// Defaults used when the environment is silent.
const (
	DefaultAddr    = ":8080"
	DefaultDataDir = "/data"
)

// Config is the process configuration.
type Config struct {
	Addr         string
	DataDir      string
	AllowedHosts []string
	LogLevel     slog.Level
}

// ConfigFromEnv reads configuration through getenv (usually os.Getenv, tests
// pass a map reader). It returns an error for values that cannot be used, rather
// than silently falling back to a default.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	cfg := Config{
		Addr:    strings.TrimSpace(getenv(EnvAddr)),
		DataDir: strings.TrimSpace(getenv(EnvDataDir)),
	}
	if cfg.Addr == "" {
		cfg.Addr = DefaultAddr
	}
	if cfg.DataDir == "" {
		cfg.DataDir = DefaultDataDir
	}
	if _, _, err := net.SplitHostPort(cfg.Addr); err != nil {
		return Config{}, fmt.Errorf("app: %s=%q is not a host:port address: %w", EnvAddr, cfg.Addr, err)
	}

	for _, host := range strings.Split(getenv(EnvAllowedHosts), ",") {
		host = strings.TrimSpace(host)
		if host == "" {
			continue
		}
		cfg.AllowedHosts = append(cfg.AllowedHosts, host)
	}

	level, err := parseLogLevel(getenv(EnvLogLevel))
	if err != nil {
		return Config{}, err
	}
	cfg.LogLevel = level
	return cfg, nil
}

func parseLogLevel(value string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("app: %s=%q must be debug, info, warn, or error", EnvLogLevel, value)
	}
}

// HealthURLFromAddr builds the default healthcheck URL for a listen address.
// Wildcard hosts become loopback so the binary healthcheck works inside a
// container without knowing the external address.
func HealthURLFromAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://127.0.0.1:8080/healthz"
	}
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz"
}

// ServerURL returns the Jellyfin base URL with any trailing slash removed.
func normalizeServerURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("parse url: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("scheme must be http or https")
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("host is required")
	}
	if parsed.User != nil {
		return "", fmt.Errorf("url must not contain credentials")
	}
	if parsed.RawQuery != "" {
		return "", fmt.Errorf("url must not contain a query string")
	}
	if parsed.Fragment != "" {
		return "", fmt.Errorf("url must not contain a fragment")
	}
	parsed.Path = strings.TrimSuffix(parsed.Path, "/")
	return parsed.String(), nil
}
