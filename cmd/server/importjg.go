package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/app"
	"github.com/samuelloranger/jellymetrics/internal/jellyglance"
	"github.com/samuelloranger/jellymetrics/internal/store"
)

// runImportJellyGlance imports JellyGlance's measured playback durations as
// observed watch time. It is a one-time migration: sessions get a stable
// `jellyglance:<id>` key, so running it twice never double counts, and the
// running server can keep serving because SQLite WAL lets the second writer
// interleave with the sampler.
func runImportJellyGlance(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := newFlagSet("import-jellyglance", stderr)
	file := flags.String("file", "-", "JSON export path, or - for stdin")
	dryRun := flags.Bool("dry-run", false, "validate and report without writing")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: import-jellyglance takes no positional arguments", errUsage)
	}

	cfg, err := app.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}

	var reader io.Reader = stdin
	if *file != "-" {
		handle, err := os.Open(*file)
		if err != nil {
			return fmt.Errorf("import-jellyglance: open export: %w", err)
		}
		defer func() { _ = handle.Close() }()
		reader = handle
	}

	entries, err := jellyglance.ReadEntries(reader)
	if err != nil {
		return err
	}

	ctx := context.Background()
	var importer jellyglance.Store
	if !*dryRun {
		db, err := store.Open(ctx, store.Options{Path: app.PathsFor(cfg.DataDir).Database})
		if err != nil {
			return err
		}
		defer func() { _ = db.Close() }()
		importer = db
	}

	result, err := jellyglance.Import(ctx, importer, entries, *dryRun)
	if err != nil {
		return err
	}

	prefix := ""
	if *dryRun {
		prefix = "dry run: "
	}
	verb := "imported"
	if *dryRun {
		verb = "would import"
	}
	fmt.Fprintf(stdout, "%sread %d sessions, %s %d, skipped %d\n",
		prefix, result.Read, verb, result.Imported, result.Skipped)
	if !*dryRun {
		fmt.Fprintf(stdout, "anchored %d to an activity-log start, %d used end minus duration\n",
			result.Matched, result.Unmatched)
	}
	fmt.Fprintf(stdout, "observed watch time added: %s\n",
		(time.Duration(result.TotalSeconds) * time.Second).Round(time.Minute))
	return nil
}
