package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
	"github.com/samuelloranger/jellymetrics/internal/app"
	"github.com/samuelloranger/jellymetrics/internal/httpapi"
	"github.com/samuelloranger/jellymetrics/internal/webui"
	"github.com/samuelloranger/jellymetrics/web"
)

const shutdownTimeout = 15 * time.Second

// runServe starts the HTTP server and blocks until SIGINT/SIGTERM.
func runServe(args []string, stderr io.Writer) error {
	flags := newFlagSet("serve", stderr)
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: serve takes no arguments", errUsage)
	}

	cfg, err := app.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	wiring := newIngestionWiring(logger)

	application, err := app.New(ctx, app.Options{
		Config:          cfg,
		Paths:           app.PathsFor(cfg.DataDir),
		Logger:          logger,
		ServerInfo:      wiring.ServerInfoClient,
		HistoryImporter: wiring,
	})
	if err != nil {
		return err
	}
	defer func() {
		if err := application.Close(); err != nil {
			logger.Error("close application", slog.String("error", err.Error()))
		}
	}()

	wiring.Attach(application)
	// Resume ingestion after a restart. Setup has not run on a fresh install,
	// so this is a no-op there and Submit starts it instead.
	if _, err := wiring.Start(ctx); err != nil {
		logger.Warn("ingestion not started", slog.String("error", err.Error()))
	}
	defer wiring.Stop()

	handler := httpapi.New(httpapi.Deps{
		Setup:        application.Setup(),
		Settings:     application,
		Reports:      analytics.New(application.Store()),
		Sync:         wiring,
		Images:       wiring.ImageSource(),
		Ready:        application.Readiness,
		Logger:       logger,
		AllowedHosts: cfg.AllowedHosts,
		Static:       webui.New(web.Dist),
	})

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.ListenAndServe()
	}()

	logger.Info("JellyMetrics listening",
		slog.String("addr", cfg.Addr),
		slog.String("data_dir", cfg.DataDir),
		slog.String("version", version),
		slog.String("allowed_hosts", strings.Join(cfg.AllowedHosts, ",")))

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve: %w", err)
		}
		return nil
	case <-ctx.Done():
		logger.Info("shutdown signal received, draining connections")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	logger.Info("stopped cleanly")
	return nil
}
