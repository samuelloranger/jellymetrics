package maintenance

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/store"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func openStore(t *testing.T, dir string) *store.Store {
	t.Helper()
	database, err := store.Open(context.Background(), store.Options{Path: filepath.Join(dir, "app.db")})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func TestRunBackupVerifiesAndRetainsFour(t *testing.T) {
	dir := t.TempDir()
	database := openStore(t, dir)

	base := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	for week := 0; week < 6; week++ {
		at := base.Add(time.Duration(week) * 7 * 24 * time.Hour)
		path, err := RunBackup(context.Background(), database, dir, func() time.Time { return at }, testLogger())
		if err != nil {
			t.Fatalf("week %d backup: %v", week, err)
		}
		if err := store.VerifyBackup(context.Background(), path); err != nil {
			t.Fatalf("week %d backup does not verify: %v", week, err)
		}
	}

	entries, err := os.ReadDir(filepath.Join(dir, BackupDirName))
	if err != nil {
		t.Fatalf("read backups: %v", err)
	}
	if len(entries) != BackupRetention {
		t.Fatalf("kept %d backups, want %d", len(entries), BackupRetention)
	}
	// The two oldest weeks must be the ones pruned.
	for _, entry := range entries {
		if entry.Name() < store.BackupName(base.Add(2*7*24*time.Hour)) {
			t.Errorf("pruned the wrong copy: kept %s", entry.Name())
		}
	}
}

func TestRunBackupIsIdempotentWithinOneSecond(t *testing.T) {
	dir := t.TempDir()
	database := openStore(t, dir)
	at := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return at }

	first, err := RunBackup(context.Background(), database, dir, clock, testLogger())
	if err != nil {
		t.Fatalf("first backup: %v", err)
	}
	second, err := RunBackup(context.Background(), database, dir, clock, testLogger())
	if err != nil {
		t.Fatalf("repeat backup: %v", err)
	}
	if first != second {
		t.Fatalf("repeat wrote %q instead of reusing %q", second, first)
	}
}

func TestBackupJobRunsAndLogs(t *testing.T) {
	dir := t.TempDir()
	database := openStore(t, dir)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	job := BackupJob(database, dir, func() time.Time { return time.Now().UTC() }, logger)

	if job.Type != JobTypeBackup {
		t.Fatalf("job type = %q", job.Type)
	}
	if err := job.Run(context.Background()); err != nil {
		t.Fatalf("job run: %v", err)
	}
}
