// Package maintenance holds the operational jobs that keep /data recoverable.
package maintenance

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/jobs"
	"github.com/samuelloranger/jellymetrics/internal/store"
)

const (
	// JobTypeBackup is the weekly SQLite online backup.
	JobTypeBackup = "db.backup"
	// BackupInterval is one week: the database grows by plays, not bytes, and a
	// week of history is small enough to lose if the volume dies.
	BackupInterval = 7 * 24 * time.Hour
	// BackupRetention keeps four verified copies, one month of weekly backups.
	BackupRetention = 4
	// backupTimeout bounds VACUUM INTO plus the integrity check.
	backupTimeout = 10 * time.Minute
	// BackupDirName is the subdirectory of /data that holds the copies.
	BackupDirName = "backups"
)

// BackupJob schedules the weekly backup. The runner's overdue rule makes the
// first one run at boot, which gives every install a restore point immediately.
func BackupJob(database *store.Store, dataDir string, now func() time.Time, logger *slog.Logger) jobs.Job {
	return jobs.Job{
		Type:     JobTypeBackup,
		Interval: BackupInterval,
		Timeout:  backupTimeout,
		Run: func(ctx context.Context) error {
			path, err := RunBackup(ctx, database, dataDir, now)
			if err != nil {
				return err
			}
			logger.Info("database backup verified", slog.String("path", path))
			return nil
		},
	}
}

// RunBackup writes one verified backup and prunes older copies beyond the
// retention count. A backup is only reported after VerifyBackup opens it.
func RunBackup(ctx context.Context, database *store.Store, dataDir string, now func() time.Time) (string, error) {
	dir := filepath.Join(dataDir, BackupDirName)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("maintenance: create backup directory: %w", err)
	}

	at := now().UTC()
	name := store.BackupName(at)
	dest := filepath.Join(dir, name)
	// A retry within the same second would collide; two callers at once is the
	// job runner's TryLock, so a taken name means the copy already exists.
	if _, err := os.Stat(dest); err == nil {
		if err := store.VerifyBackup(ctx, dest); err == nil {
			return dest, nil
		}
		return "", fmt.Errorf("maintenance: backup %q exists but does not verify", dest)
	}

	if err := database.Backup(ctx, dest); err != nil {
		return "", fmt.Errorf("maintenance: write backup: %w", err)
	}
	if err := store.VerifyBackup(ctx, dest); err != nil {
		return "", fmt.Errorf("maintenance: verify backup: %w", err)
	}
	if err := prune(dir, BackupRetention); err != nil {
		// The new backup is good; failing to prune is a warning, not a lost run.
		return dest, fmt.Errorf("maintenance: prune old backups: %w", err)
	}
	return dest, nil
}

// prune deletes the oldest backups until at most keep remain.
func prune(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, "app-") && strings.HasSuffix(name, ".db") {
			names = append(names, name)
		}
	}
	if len(names) <= keep {
		return nil
	}
	// Names carry a UTC timestamp, so lexical order is chronological order.
	sort.Strings(names)
	for _, name := range names[:len(names)-keep] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}
