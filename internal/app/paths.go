// Package app holds the JellyMetrics service layer: configuration, the /data
// layout, secrets handling, setup, settings, and readiness.
//
// The package is transport agnostic on purpose. internal/httpapi binds these
// services to HTTP; cmd/server wires them together.
package app

import (
	"fmt"
	"os"
	"path/filepath"
)

// Paths is the complete /data layout. One volume stores everything durable:
// the database (including import checkpoints in history_import_state), the
// secrets file, and weekly backups.
type Paths struct {
	DataDir  string
	Database string
	Secrets  string
	Backups  string
}

// PathsFor derives the layout from a data directory.
func PathsFor(dataDir string) Paths {
	return Paths{
		DataDir:  dataDir,
		Database: filepath.Join(dataDir, "app.db"),
		Secrets:  filepath.Join(dataDir, "secrets.json"),
		Backups:  filepath.Join(dataDir, "backups"),
	}
}

// Ensure creates the directories the app owns. The data directory keeps group
// read/execute so a bind-mounted volume stays usable, while secrets stays 0600.
func (p Paths) Ensure() error {
	if p.DataDir == "" {
		return fmt.Errorf("app: data directory is required")
	}
	if err := os.MkdirAll(p.DataDir, 0o750); err != nil {
		return fmt.Errorf("app: create data directory %q: %w", p.DataDir, err)
	}
	if err := os.MkdirAll(p.Backups, 0o750); err != nil {
		return fmt.Errorf("app: create backup directory %q: %w", p.Backups, err)
	}
	return nil
}
