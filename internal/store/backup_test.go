package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// TestBackupRestoreSmoke proves the weekly backup is usable: VACUUM INTO writes
// a self-contained file, the file opens read-only, the integrity check passes,
// and the restored copy still has the data.
func TestBackupRestoreSmoke(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := newTestStore(t)

	if err := src.SetSetting(ctx, "setup_complete", "true"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if err := src.SetSetting(ctx, "jellyfin_url", "http://jellyfin.lan:8096"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	occurred := time.Date(2026, 4, 1, 19, 30, 0, 0, time.UTC)
	if _, err := src.InsertActivityEntries(ctx, []ports.ActivityEntry{
		{SourceKey: "e1", Type: "playback_start", UserID: "u1", ItemID: "i1", OccurredAt: occurred},
	}); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}

	backupPath := filepath.Join(dir, "backups", BackupName(occurred))
	if err := src.Backup(ctx, backupPath); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	info, err := os.Stat(backupPath)
	if err != nil {
		t.Fatalf("stat backup: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("backup file is empty")
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("backup mode = %o, want 600", mode)
	}

	if err := src.Backup(ctx, backupPath); err == nil {
		t.Fatal("second Backup to the same path succeeded, want refusal")
	}

	if err := VerifyBackup(ctx, backupPath); err != nil {
		t.Fatalf("VerifyBackup: %v", err)
	}

	restored, err := Open(ctx, Options{Path: backupPath})
	if err != nil {
		t.Fatalf("open restored backup: %v", err)
	}
	t.Cleanup(func() { _ = restored.Close() })

	value, err := restored.GetSetting(ctx, "jellyfin_url")
	if err != nil {
		t.Fatalf("GetSetting from restored copy: %v", err)
	}
	if value != "http://jellyfin.lan:8096" {
		t.Fatalf("restored jellyfin_url = %q", value)
	}
	var count int
	if err := restored.read.QueryRowContext(ctx, `SELECT count(*) FROM activity_log_entries`).Scan(&count); err != nil {
		t.Fatalf("count restored activity: %v", err)
	}
	if count != 1 {
		t.Fatalf("restored activity rows = %d, want 1", count)
	}
}

func TestVerifyBackupRejectsGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.db")
	if err := os.WriteFile(path, []byte("not a database"), 0o600); err != nil {
		t.Fatalf("write garbage: %v", err)
	}
	if err := VerifyBackup(context.Background(), path); err == nil {
		t.Fatal("VerifyBackup accepted a non-database file, want error")
	}
}

func TestBackupRequiresEmptyDestination(t *testing.T) {
	s := newTestStore(t)
	path := filepath.Join(t.TempDir(), "existing.db")
	if err := os.WriteFile(path, []byte{}, 0o600); err != nil {
		t.Fatalf("write placeholder: %v", err)
	}
	if err := s.Backup(context.Background(), path); err == nil {
		t.Fatal("Backup over an existing file succeeded, want error")
	}
}

// TestMigrationsAreIdempotent opens the same database twice and confirms the
// second open neither re-runs migrations nor loses rows.
func TestMigrationsAreIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "app.db")

	first, err := Open(ctx, Options{Path: path})
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	if _, err := first.InsertActivityEntries(ctx, []ports.ActivityEntry{{
		SourceKey: "seed", Type: "playback_start", OccurredAt: time.Now().UTC(),
	}}); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}
	firstVersion, err := first.SchemaVersion(ctx)
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	second, err := Open(ctx, Options{Path: path})
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer func() { _ = second.Close() }()

	secondVersion, err := second.SchemaVersion(ctx)
	if err != nil {
		t.Fatalf("SchemaVersion after reopen: %v", err)
	}
	if firstVersion != secondVersion {
		t.Fatalf("schema version changed on reopen: %d -> %d", firstVersion, secondVersion)
	}
	var count int
	if err := second.read.QueryRowContext(ctx, `SELECT count(*) FROM activity_log_entries`).Scan(&count); err != nil {
		t.Fatalf("count activity: %v", err)
	}
	if count != 1 {
		t.Fatalf("activity rows = %d, want 1", count)
	}

	// goose keeps its version table; a third open must stay a no-op.
	provider, err := sql.Open("sqlite", dsn(path, true, DefaultBusyTimeout))
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	defer func() { _ = provider.Close() }()
	var gooseVersion int64
	if err := provider.QueryRowContext(ctx, `SELECT max(version_id) FROM goose_db_version`).Scan(&gooseVersion); err != nil {
		t.Fatalf("read goose version: %v", err)
	}
	if gooseVersion != secondVersion {
		t.Fatalf("goose version = %d, schema version = %d", gooseVersion, secondVersion)
	}
}

func TestMissingDatabaseDirectoryIsCreated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "data", "app.db")
	s, err := Open(context.Background(), Options{Path: path})
	if err != nil {
		t.Fatalf("Open with nested path: %v", err)
	}
	defer func() { _ = s.Close() }()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database file missing: %v", err)
	}
}

func TestOpenRejectsEmptyPath(t *testing.T) {
	if _, err := Open(context.Background(), Options{}); err == nil {
		t.Fatal("Open with empty path succeeded, want error")
	} else if errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("unexpected error: %v", err)
	}
}
