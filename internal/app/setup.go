package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/store"
)

// SetupService implements first-run setup: status, one-time bootstrap
// verification, Jellyfin verification through the narrow client interface, and
// safe persistence of configuration.
type SetupService struct {
	store     *store.Store
	secrets   *SecretStore
	logger    *slog.Logger
	now       func() time.Time
	newClient ServerInfoClientFactory
	importer  HistoryImporter
}

// SetupStatus reports whether setup is still required and, once complete, the
// recorded server version and tracking start.
func (s *SetupService) Status(ctx context.Context) (SetupStatus, error) {
	values, err := s.store.GetSettings(ctx, SettingSetupComplete, SettingServerVersion, SettingTrackingStartedAt)
	if err != nil {
		return SetupStatus{}, fmt.Errorf("app: read setup status: %w", err)
	}
	complete := values[SettingSetupComplete] == "true"
	status := SetupStatus{
		SetupRequired: !complete,
		SetupComplete: complete,
		ServerVersion: values[SettingServerVersion],
	}
	if raw := values[SettingTrackingStartedAt]; raw != "" {
		tracking, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return SetupStatus{}, fmt.Errorf("app: parse tracking_started_at: %w", err)
		}
		tracking = tracking.UTC()
		status.TrackingStartedAt = &tracking
	}
	return status, nil
}

// Submit completes setup exactly once.
//
// The order is deliberate: verify the server with the candidate key, persist the
// key in secrets.json, write every setting in one transaction (setup_complete is
// one of them, so setup is never half visible), then consume the bootstrap code.
// A failure before the transaction leaves setup re-runnable with the same code.
func (s *SetupService) Submit(ctx context.Context, input SetupInput) (SetupResult, error) {
	complete, err := s.isComplete(ctx)
	if err != nil {
		return SetupResult{}, err
	}
	if complete {
		return SetupResult{}, ErrSetupComplete
	}

	valid, validationErr := validateSetupInput(input)
	if validationErr != nil {
		return SetupResult{}, validationErr
	}
	input = valid

	snapshot := s.secrets.Snapshot()
	if snapshot.BootstrapCode == "" || snapshot.BootstrapUsedAt != nil {
		return SetupResult{}, ErrBootstrapUnavailable
	}
	if !BootstrapCodesEqual(snapshot.BootstrapCode, input.BootstrapCode) {
		s.logger.Warn("setup rejected: invalid bootstrap code")
		// shortcut: no attempt throttling on the bootstrap check. 40 random bits
		// make guessing impractical on a LAN; upgrade to a delay/lockout if this
		// ever becomes reachable beyond the LAN/VPN trust boundary.
		return SetupResult{}, ErrInvalidBootstrapCode
	}

	client := s.newClient(input.JellyfinURL, input.APIKey)
	info, err := client.ServerInfo(ctx)
	if err != nil {
		s.logger.Warn("setup rejected: jellyfin server-info check failed",
			slog.String("error", RedactSecret(err.Error(), input.APIKey)))
		return SetupResult{}, fmt.Errorf("%w: %s", ErrServerUnreachable, RedactSecret(err.Error(), input.APIKey))
	}
	serverVersion := strings.TrimSpace(info.Version)
	if serverVersion == "" {
		serverVersion = "unknown"
	}

	now := s.now().UTC()
	if err := s.secrets.SetAPIKey(input.APIKey); err != nil {
		return SetupResult{}, err
	}

	// One transaction: a half-written setup either does not happen or is
	// entirely visible. setup_complete lives in the same map on purpose.
	settings := map[string]string{
		SettingJellyfinURL:          input.JellyfinURL,
		SettingTimezone:             input.Timezone,
		SettingServerVersion:        serverVersion,
		SettingTrackingStartedAt:    now.Format(time.RFC3339),
		SettingLastConnectionOK:     "true",
		SettingLastConnectionTestAt: now.Format(time.RFC3339),
		SettingSetupComplete:        "true",
	}
	if err := s.store.SetSettings(ctx, settings); err != nil {
		return SetupResult{}, fmt.Errorf("app: persist setup settings: %w", err)
	}

	// From here on setup is complete, so the code can no longer be replayed:
	// Submit refuses early when setup_complete is true. A failure to mark the
	// code used is therefore a warning, not a setup failure.
	if err := s.secrets.MarkBootstrapUsed(now); err != nil {
		s.logger.Error("setup complete but bootstrap code could not be marked used",
			slog.String("error", err.Error()))
	}

	importStarted, importErr := s.importer.TriggerInitialImport(ctx)
	if importErr != nil {
		s.logger.Warn("setup complete but initial history import could not start",
			slog.String("error", RedactSecret(importErr.Error(), input.APIKey)))
	}

	s.logger.Info("setup complete",
		slog.String("jellyfin_url", input.JellyfinURL),
		slog.String("server_version", serverVersion),
		slog.String("timezone", input.Timezone),
		slog.Bool("import_started", importStarted))

	return SetupResult{
		SetupRequired: false,
		ImportStarted: importStarted,
		ServerVersion: serverVersion,
	}, nil
}

func (s *SetupService) isComplete(ctx context.Context) (bool, error) {
	value, err := s.store.GetSetting(ctx, SettingSetupComplete)
	if errors.Is(err, ports.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("app: read setup state: %w", err)
	}
	return value == "true", nil
}

// validateSetupInput normalizes and checks a submission. It returns every field
// problem at once so the UI can highlight the whole form.
func validateSetupInput(input SetupInput) (SetupInput, *ValidationError) {
	fields := map[string]string{}

	normalizedCode := normalizeBootstrapCode(input.BootstrapCode)
	if normalizedCode == "" {
		fields["bootstrap_code"] = "required"
	}

	serverURL, err := normalizeServerURL(input.JellyfinURL)
	if err != nil {
		fields["jellyfin_url"] = err.Error()
	}

	apiKey := strings.TrimSpace(input.APIKey)
	switch {
	case apiKey == "":
		fields["api_key"] = "required"
	case len(apiKey) < 8:
		fields["api_key"] = "must be at least 8 characters"
	case len(apiKey) > 512:
		fields["api_key"] = "must be at most 512 characters"
	case strings.ContainsAny(apiKey, " \t\r\n"):
		fields["api_key"] = "must not contain whitespace"
	}

	timezone := strings.TrimSpace(input.Timezone)
	switch {
	case timezone == "":
		fields["timezone"] = "required"
	case timezone == "Local":
		fields["timezone"] = "must be an IANA timezone name, for example America/Toronto"
	default:
		if _, err := time.LoadLocation(timezone); err != nil {
			fields["timezone"] = "must be an IANA timezone name, for example America/Toronto"
		}
	}

	if len(fields) > 0 {
		return SetupInput{}, &ValidationError{Fields: fields}
	}
	return SetupInput{
		BootstrapCode: normalizedCode,
		JellyfinURL:   serverURL,
		APIKey:        apiKey,
		Timezone:      timezone,
	}, nil
}
