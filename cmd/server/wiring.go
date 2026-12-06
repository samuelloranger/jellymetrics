package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/app"
	"github.com/samuelloranger/jellymetrics/internal/catalog"
	"github.com/samuelloranger/jellymetrics/internal/httpapi"
	"github.com/samuelloranger/jellymetrics/internal/ingest"
	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/jobs"
	"github.com/samuelloranger/jellymetrics/internal/maintenance"
	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// ingestionWiring is the composition root for Jellyfin ingestion. It is built
// before app.New (setup needs the server-info factory and the import hook) and
// attached to the app once /data is open.
//
// Nothing is started until setup is complete: there is no API key before then,
// and a runner polling with a missing key would only log noise. Submit calls
// TriggerInitialImport, which starts the schedule and lets the overdue rule run
// the backfill immediately.
type ingestionWiring struct {
	logger *slog.Logger

	mu          sync.Mutex
	application *app.App
	runner      *jobs.Runner
	service     *ingest.Service
	client      *jellyfin.Client
	cancel      context.CancelFunc
	started     bool
}

func newIngestionWiring(logger *slog.Logger) *ingestionWiring {
	return &ingestionWiring{logger: logger}
}

// Attach binds the wiring to an opened application. It must be called once,
// before the HTTP server accepts requests.
func (w *ingestionWiring) Attach(application *app.App) {
	w.mu.Lock()
	w.application = application
	w.mu.Unlock()
}

// ServerInfoClient builds the client setup uses to verify a candidate URL and
// key. A construction error is returned as a client that fails closed, because
// the interface has no error return; submit then reports the server unreachable
// with the real reason.
func (w *ingestionWiring) ServerInfoClient(baseURL, apiKey string) app.ServerInfoClient {
	client, err := jellyfin.NewClient(jellyfin.Config{BaseURL: baseURL, APIKey: apiKey})
	if err != nil {
		return failingServerInfo{err: err}
	}
	return jellyfinServerInfo{client: client}
}

// TriggerInitialImport is the app.HistoryImporter hook. The request context is
// deliberately not used for the schedule: it is cancelled when the setup
// response is written, which would stop the backfill a second after it started.
func (w *ingestionWiring) TriggerInitialImport(context.Context) (bool, error) {
	return w.Start(context.WithoutCancel(context.Background()))
}

// Start builds the client, registers the ingestion jobs and starts the schedule.
// It is safe to call twice; the second call reports the running schedule.
func (w *ingestionWiring) Start(ctx context.Context) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.started {
		return true, nil
	}
	if w.application == nil {
		return false, errors.New("wiring: application is not attached")
	}

	values, err := w.application.Store().GetSettings(ctx,
		app.SettingSetupComplete,
		app.SettingJellyfinURL,
	)
	if err != nil {
		return false, fmt.Errorf("wiring: read setup state: %w", err)
	}
	if values[app.SettingSetupComplete] != "true" {
		// Setup has not run yet; the hook fires again when it does.
		return false, nil
	}
	baseURL := values[app.SettingJellyfinURL]
	apiKey := w.application.Secrets().APIKey()
	if baseURL == "" {
		return false, errors.New("wiring: setup is complete but no Jellyfin URL is stored")
	}
	if apiKey == "" {
		return false, errors.New("wiring: setup is complete but no API key is stored")
	}

	client, err := jellyfin.NewClient(jellyfin.Config{BaseURL: baseURL, APIKey: apiKey})
	if err != nil {
		return false, fmt.Errorf("wiring: build Jellyfin client: %w", err)
	}

	service := ingest.New(w.application.Store(), client)
	service.Logger = w.logger

	catalogService := catalog.New(w.application.Store(), client)
	catalogService.Logger = w.logger

	runner := jobs.NewRunner(w.application.Store())
	runner.Logger = w.logger
	// Report Jellyfin reachability from the jobs that talk to it, so Settings
	// never claims "Connected" from a setup-time result alone.
	reporter := &connectionReporter{application: w.application, logger: w.logger}
	for _, job := range service.Jobs() {
		job := job
		if job.Type == jobs.TypeSessionSample {
			// Sampling runs every 20 seconds; a status write per tick would be
			// churn, and a poll failure already reports the connection.
			if err := runner.Register(job); err != nil {
				return false, fmt.Errorf("wiring: register ingestion job %q: %w", job.Type, err)
			}
			continue
		}
		run := job.Run
		job.Run = func(ctx context.Context) error {
			err := run(ctx)
			reporter.report(ctx, err == nil)
			return err
		}
		if err := runner.Register(job); err != nil {
			return false, fmt.Errorf("wiring: register ingestion job %q: %w", job.Type, err)
		}
	}
	if err := runner.Register(maintenance.BackupJob(
		w.application.Store(),
		w.application.Paths().DataDir,
		func() time.Time { return time.Now().UTC() },
		w.logger,
	)); err != nil {
		return false, fmt.Errorf("wiring: register backup job: %w", err)
	}
	if err := catalogService.RegisterJobs(runner); err != nil {
		return false, fmt.Errorf("wiring: register catalog jobs: %w", err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	if err := runner.Start(runCtx); err != nil {
		cancel()
		return false, fmt.Errorf("wiring: start ingestion jobs: %w", err)
	}

	w.runner = runner
	w.service = service
	w.client = client
	w.cancel = cancel
	w.started = true
	w.logger.Info("ingestion started", slog.String("jellyfin_url", baseURL))
	return true, nil
}

// Stop ends the schedule and waits for in-flight work. It is idempotent.
func (w *ingestionWiring) Stop() {
	w.mu.Lock()
	runner := w.runner
	cancel := w.cancel
	started := w.started
	w.runner, w.cancel, w.started = nil, nil, false
	w.service, w.client = nil, nil
	w.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if runner != nil && started {
		runner.Stop()
	}
}

// Service returns the running ingestion service, or nil before setup. Wave 2
// uses it for the manual sync action.
func (w *ingestionWiring) Service() *ingest.Service {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.service
}

// Runner returns the running job runner, or nil before setup.
func (w *ingestionWiring) Runner() *jobs.Runner {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.runner
}

// connectionReporter mirrors Jellyfin reachability into app_settings, writing
// only on change so a healthy server costs no writes.
type connectionReporter struct {
	application *app.App
	logger      *slog.Logger

	mu   sync.Mutex
	last *bool
}

func (r *connectionReporter) report(ctx context.Context, ok bool) {
	r.mu.Lock()
	if r.last != nil && *r.last == ok {
		r.mu.Unlock()
		return
	}
	r.last = &ok
	r.mu.Unlock()

	// The job context may be cancelled by a timeout; the status still needs to
	// land, so detach from cancellation but keep a short bound.
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := r.application.RecordConnectionTest(writeCtx, ok, time.Now()); err != nil {
		r.logger.Warn("could not record Jellyfin connection status",
			slog.String("error", err.Error()))
	}
}

// Client returns the Jellyfin client built at setup, or nil before setup.
func (w *ingestionWiring) Client() *jellyfin.Client {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.client
}

// ImageSource returns an image fetcher that resolves the Jellyfin client on
// every call. The adapter must outlive setup: the server starts accepting
// requests before an API key exists, and the route must begin working once
// setup completes instead of staying unconfigured until a restart.
func (w *ingestionWiring) ImageSource() httpapi.ImageFetcher {
	return imageSource{wire: w}
}

// imageSource proxies image requests through the client built at setup.
type imageSource struct{ wire *ingestionWiring }

func (s imageSource) ItemImage(ctx context.Context, itemID string, maxWidth int) (jellyfin.Image, error) {
	client := s.wire.Client()
	if client == nil {
		return jellyfin.Image{}, httpapi.ErrNotConfigured
	}
	return client.ItemImage(ctx, itemID, maxWidth)
}

func (s imageSource) UserImage(ctx context.Context, userID string) (jellyfin.Image, error) {
	client := s.wire.Client()
	if client == nil {
		return jellyfin.Image{}, httpapi.ErrNotConfigured
	}
	return client.UserImage(ctx, userID)
}

// Trigger launches a job through the running schedule without waiting for it.
// Before setup it reports ErrNotConfigured so the sync route answers 503
// instead of a 500.
func (w *ingestionWiring) Trigger(ctx context.Context, jobType string) (ports.JobRun, error) {
	runner := w.Runner()
	if runner == nil {
		return ports.JobRun{}, httpapi.ErrNotConfigured
	}
	return runner.Trigger(ctx, jobType)
}

// ListJobRuns reads recent runs for one job type from the store.
func (w *ingestionWiring) ListJobRuns(ctx context.Context, jobType string, limit int) ([]ports.JobRun, error) {
	w.mu.Lock()
	application := w.application
	w.mu.Unlock()
	if application == nil {
		return nil, httpapi.ErrNotConfigured
	}
	return application.Store().ListJobRuns(ctx, jobType, limit)
}

// jellyfinServerInfo adapts the ingestion client to the narrow interface setup
// owns, so app never depends on the jellyfin package.
type jellyfinServerInfo struct{ client *jellyfin.Client }

func (c jellyfinServerInfo) ServerInfo(ctx context.Context) (app.ServerInfo, error) {
	info, err := c.client.SystemInfo(ctx)
	if err != nil {
		return app.ServerInfo{}, err
	}
	return app.ServerInfo{Version: info.Version}, nil
}

// failingServerInfo fails closed when the candidate URL cannot form a client.
type failingServerInfo struct{ err error }

func (f failingServerInfo) ServerInfo(context.Context) (app.ServerInfo, error) {
	return app.ServerInfo{}, f.err
}
