package app

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// Settings keys stored in app_settings. The data model lists the required ones;
// the connection-test keys are written by setup and refreshed by ingestion.
const (
	SettingSetupComplete         = "setup_complete"
	SettingTimezone              = "timezone"
	SettingJellyfinURL           = "jellyfin_url"
	SettingServerVersion         = "server_version"
	SettingTrackingStartedAt     = "tracking_started_at"
	SettingActivityPollWatermark = "activity_poll_watermark"
	SettingLastConnectionOK      = "last_connection_ok"
	SettingLastConnectionTestAt  = "last_connection_test_at"
)

// SetupInput is a validated-by-the-service first-run setup submission.
type SetupInput struct {
	BootstrapCode string
	JellyfinURL   string
	APIKey        string
	Timezone      string
}

// SetupStatus is the public first-run state.
type SetupStatus struct {
	SetupRequired     bool
	SetupComplete     bool
	ServerVersion     string
	TrackingStartedAt *time.Time
}

// SetupResult reports what setup did.
type SetupResult struct {
	SetupRequired bool
	ImportStarted bool
	ServerVersion string
}

// SettingsView is the safe subset of configuration exposed to the browser.
// It contains no secrets.
type SettingsView struct {
	JellyfinURL          string
	ServerVersion        string
	Timezone             string
	SetupComplete        bool
	ConnectionOK         bool
	LastConnectionTestAt *time.Time
}

// Sentinel errors mapped to HTTP status codes by the transport layer.
var (
	// ErrSetupComplete means POST /api/v1/setup arrived after setup finished.
	ErrSetupComplete = errors.New("setup already complete")
	// ErrInvalidBootstrapCode means the supplied bootstrap code did not match.
	ErrInvalidBootstrapCode = errors.New("invalid bootstrap code")
	// ErrBootstrapUnavailable means no usable code exists (missing file, or it
	// was already consumed). Run `jellymetrics setup-code --rotate`.
	ErrBootstrapUnavailable = errors.New("bootstrap code unavailable")
	// ErrServerUnreachable wraps a failed Jellyfin server-info probe.
	ErrServerUnreachable = errors.New("jellyfin server unreachable")
)

// ValidationError carries per-field messages for the API's fields map.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	keys := make([]string, 0, len(e.Fields))
	for key := range e.Fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+": "+e.Fields[key])
	}
	return "invalid setup request: " + strings.Join(parts, "; ")
}

// RedactSecret returns s with every occurrence of secret replaced. Used on any
// error text that might echo a request body before it reaches a log line.
func RedactSecret(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "[redacted]")
}
