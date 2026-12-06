package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // restore verification opens the backup with the same driver
)

// Backup writes a consistent copy of the live database with VACUUM INTO. The
// destination must not already exist: overwriting a backup in place is how
// people lose the previous good copy.
func (s *Store) Backup(ctx context.Context, dest string) error {
	if strings.TrimSpace(dest) == "" {
		return errors.New("store: backup destination is required")
	}
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("store: backup destination %q already exists", dest)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("store: stat backup destination: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		return fmt.Errorf("store: create backup directory: %w", err)
	}
	// VACUUM INTO takes its own read snapshot, so it is safe while the writer is
	// idle between jobs and produces a single self-contained file.
	if _, err := s.write.ExecContext(ctx, `VACUUM INTO ?`, dest); err != nil {
		return fmt.Errorf("store: vacuum into %q: %w", dest, err)
	}
	if err := os.Chmod(dest, 0o600); err != nil {
		return fmt.Errorf("store: restrict backup permissions: %w", err)
	}
	return nil
}

// BackupName is the weekly backup file name for a timestamp.
func BackupName(at time.Time) string {
	return "app-" + at.UTC().Format("20060102T150405Z") + ".db"
}

// VerifyBackup opens a backup read-only and checks it is readable and intact.
// This is what makes a backup current: a restore that actually opens.
func VerifyBackup(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", dsn(path, true, DefaultBusyTimeout))
	if err != nil {
		return fmt.Errorf("store: open backup %q: %w", path, err)
	}
	defer func() { _ = db.Close() }()

	var integrity string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return fmt.Errorf("store: integrity check %q: %w", path, err)
	}
	if integrity != "ok" {
		return fmt.Errorf("store: backup %q is not intact: %s", path, integrity)
	}
	var settings int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM app_settings`).Scan(&settings); err != nil {
		return fmt.Errorf("store: read settings from backup %q: %w", path, err)
	}
	return nil
}
