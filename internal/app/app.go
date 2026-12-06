package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"
	_ "time/tzdata" // embed the IANA database: the distroless image has no zoneinfo

	"github.com/samuelloranger/jellymetrics/internal/store"
)

// Options configures New. Zero values get safe defaults: an unavailable
// Jellyfin client and a no-op importer, so the server always boots.
type Options struct {
	Config          Config
	Paths           Paths
	Logger          *slog.Logger
	Now             func() time.Time
	ServerInfo      ServerInfoClientFactory
	HistoryImporter HistoryImporter
}

// App owns the process-wide dependencies: the /data layout, the SQLite store,
// secrets, and the setup/settings services.
type App struct {
	paths   Paths
	store   *store.Store
	secrets *SecretStore
	setup   *SetupService
	logger  *slog.Logger
	now     func() time.Time
}

// New opens /data, migrates the database, and prepares setup.
func New(ctx context.Context, opts Options) (*App, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.ServerInfo == nil {
		opts.ServerInfo = UnavailableServerInfoFactory
	}
	if opts.HistoryImporter == nil {
		opts.HistoryImporter = NoopHistoryImporter{}
	}
	if opts.Paths.DataDir == "" {
		opts.Paths = PathsFor(opts.Config.DataDir)
	}
	if opts.Paths.DataDir == "" {
		opts.Paths = PathsFor(DefaultDataDir)
	}

	if err := opts.Paths.Ensure(); err != nil {
		return nil, err
	}

	db, err := store.Open(ctx, store.Options{Path: opts.Paths.Database})
	if err != nil {
		return nil, err
	}

	secrets, err := OpenSecretStore(opts.Paths.Secrets)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	if secrets.PermTightened() {
		opts.Logger.Warn("secrets file permissions were broader than 0600 and were tightened",
			slog.String("path", opts.Paths.Secrets))
	}
	generated, err := secrets.EnsureBootstrapCode(opts.Now())
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	if generated {
		opts.Logger.Info("generated one-time bootstrap code; retrieve it on the host with `jellymetrics setup-code`")
	}

	app := &App{
		paths:   opts.Paths,
		store:   db,
		secrets: secrets,
		logger:  opts.Logger,
		now:     opts.Now,
	}
	app.setup = &SetupService{
		store:     db,
		secrets:   secrets,
		logger:    opts.Logger,
		now:       opts.Now,
		newClient: opts.ServerInfo,
		importer:  opts.HistoryImporter,
	}

	opts.Logger.Info("data volume ready",
		slog.String("data_dir", opts.Paths.DataDir),
		slog.String("database", opts.Paths.Database))
	return app, nil
}

// Close releases the database pools.
func (a *App) Close() error { return a.store.Close() }

// Setup returns the setup service.
func (a *App) Setup() *SetupService { return a.setup }

// Store returns the persistence layer (ingestion consumes ports.Store from it).
func (a *App) Store() *store.Store { return a.store }

// Secrets returns the secrets store. Only commands and the setup path need it.
func (a *App) Secrets() *SecretStore { return a.secrets }

// Paths returns the /data layout.
func (a *App) Paths() Paths { return a.paths }

// Logger returns the process logger.
func (a *App) Logger() *slog.Logger { return a.logger }

// Settings returns the browser-safe settings view. It never includes the API
// key or the bootstrap code.
func (a *App) Settings(ctx context.Context) (SettingsView, error) {
	values, err := a.store.GetSettings(ctx,
		SettingSetupComplete,
		SettingJellyfinURL,
		SettingServerVersion,
		SettingTimezone,
		SettingLastConnectionOK,
		SettingLastConnectionTestAt,
	)
	if err != nil {
		return SettingsView{}, fmt.Errorf("app: read settings: %w", err)
	}
	view := SettingsView{
		JellyfinURL:   values[SettingJellyfinURL],
		ServerVersion: values[SettingServerVersion],
		Timezone:      values[SettingTimezone],
		SetupComplete: values[SettingSetupComplete] == "true",
		ConnectionOK:  values[SettingLastConnectionOK] == "true",
	}
	if raw := values[SettingLastConnectionTestAt]; raw != "" {
		testedAt, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return SettingsView{}, fmt.Errorf("app: parse last_connection_test_at: %w", err)
		}
		testedAt = testedAt.UTC()
		view.LastConnectionTestAt = &testedAt
	}
	return view, nil
}

// Readiness reports per-check status for GET /readyz. The map values are "ok"
// or "unavailable"; the boolean is true only when every check is ok.
func (a *App) Readiness(ctx context.Context) (map[string]string, bool) {
	checks := map[string]string{}
	ok := true

	if err := a.store.Ping(ctx); err != nil {
		checks["database"] = "unavailable"
		a.logger.Warn("readiness: database unavailable", slog.String("error", err.Error()))
		ok = false
	} else {
		checks["database"] = "ok"
	}

	latest, err := store.LatestSchemaVersion()
	current, errCurrent := a.store.SchemaVersion(ctx)
	switch {
	case err != nil || errCurrent != nil:
		checks["migrations"] = "unavailable"
		ok = false
	case latest != current:
		checks["migrations"] = "unavailable"
		a.logger.Warn("readiness: schema version mismatch",
			slog.Int64("expected", latest), slog.Int64("actual", current))
		ok = false
	default:
		checks["migrations"] = "ok"
	}

	if err := a.secrets.Ready(); err != nil {
		checks["secrets"] = "unavailable"
		a.logger.Warn("readiness: secrets unavailable", slog.String("error", err.Error()))
		ok = false
	} else {
		checks["secrets"] = "ok"
	}

	return checks, ok
}

// RecordConnectionTest stores the outcome of a Jellyfin connectivity check so
// GET /api/v1/settings can report it. Ingestion calls this after polling.
func (a *App) RecordConnectionTest(ctx context.Context, ok bool, at time.Time) error {
	if at.IsZero() {
		at = a.now()
	}
	value := "false"
	if ok {
		value = "true"
	}
	return a.store.SetSettings(ctx, map[string]string{
		SettingLastConnectionOK:     value,
		SettingLastConnectionTestAt: at.UTC().Format(time.RFC3339),
	})
}

// Now returns the app clock.
func (a *App) Now() time.Time { return a.now() }
