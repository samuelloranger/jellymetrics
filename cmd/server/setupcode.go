package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/app"
)

// runSetupCode prints the one-time bootstrap code. It reads /data/secrets.json
// directly: the distroless image has no shell, so this binary command is the only
// way an operator can retrieve the code.
func runSetupCode(args []string, stdout, stderr io.Writer) error {
	flags := newFlagSet("setup-code", stderr)
	rotate := flags.Bool("rotate", false, "replace the current bootstrap code with a new one")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: setup-code takes no arguments", errUsage)
	}

	cfg, err := app.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	paths := app.PathsFor(cfg.DataDir)
	secrets, err := app.OpenSecretStore(paths.Secrets)
	if err != nil {
		return err
	}

	if *rotate {
		code, err := secrets.RotateBootstrapCode(time.Now())
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, code)
		return nil
	}

	if secrets.APIKey() != "" {
		fmt.Fprintln(stderr, "setup is already complete; no bootstrap code is required")
		return nil
	}
	if _, err := secrets.EnsureBootstrapCode(time.Now()); err != nil {
		return err
	}
	fmt.Fprintln(stdout, secrets.Snapshot().BootstrapCode)
	return nil
}
