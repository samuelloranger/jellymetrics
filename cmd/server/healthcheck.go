package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/app"
)

// healthcheckTimeout keeps the distroless health probe short; the container
// runtime kills and retries rather than hanging on a stuck socket.
const healthcheckTimeout = 3 * time.Second

// runHealthcheck probes /healthz and exits non-zero on any failure. It prints
// nothing on success so it stays quiet in container logs.
func runHealthcheck(args []string, stdout, stderr io.Writer) error {
	flags := newFlagSet("healthcheck", stderr)
	url := flags.String("url", "", "override the health URL (default JM_HEALTH_URL or http://127.0.0.1:<port>/healthz)")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: healthcheck takes no arguments", errUsage)
	}

	target := *url
	if target == "" {
		target = os.Getenv(app.EnvHealthURL)
	}
	if target == "" {
		cfg, err := app.ConfigFromEnv(os.Getenv)
		if err != nil {
			return err
		}
		target = app.HealthURLFromAddr(cfg.Addr)
	}

	ctx, cancel := context.WithTimeout(context.Background(), healthcheckTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return fmt.Errorf("healthcheck: build request: %w", err)
	}
	request.Header.Set("Accept", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		fmt.Fprintf(stderr, "healthcheck: %v\n", err)
		return fmt.Errorf("healthcheck failed: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<10))

	if response.StatusCode != http.StatusOK {
		fmt.Fprintf(stderr, "healthcheck: unexpected status %d from %s\n", response.StatusCode, target)
		return fmt.Errorf("healthcheck failed: status %d", response.StatusCode)
	}
	return nil
}
