package migrations_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"github.com/samuelloranger/jellymetrics/internal/migrations"
)

var requiredTables = []string{
	"app_settings", "users", "libraries", "media_items", "media_item_genres",
	"activity_log_entries", "observed_sessions", "observed_samples",
	"history_import_state", "history_gaps", "quality_findings", "job_runs",
}

func TestVersionsAreOrderedAndUnique(t *testing.T) {
	versions, err := migrations.Versions()
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if len(versions) == 0 {
		t.Fatal("no migrations embedded")
	}
	for i := 1; i < len(versions); i++ {
		if versions[i] <= versions[i-1] {
			t.Fatalf("versions not strictly ascending: %v", versions)
		}
	}
}

func TestMigrationsUpAndDown(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "migrations.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()

	provider, err := goose.NewProvider(goose.DialectSQLite3, db, migrations.FS)
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	results, err := provider.Up(ctx)
	if err != nil {
		t.Fatalf("Up: %v", err)
	}
	if len(results) != len(mustVersions(t)) {
		t.Fatalf("applied %d migrations, want %d", len(results), len(mustVersions(t)))
	}
	for _, table := range requiredTables {
		if !tableExists(t, ctx, db, table) {
			t.Fatalf("table %q missing after Up", table)
		}
	}
	assertIndexExists(t, ctx, db, "idx_activity_entries_occurred_at")
	assertIndexExists(t, ctx, db, "idx_observed_sessions_active")
	assertIndexExists(t, ctx, db, "idx_observed_samples_sample_at")
	assertIndexExists(t, ctx, db, "idx_observed_samples_user_time")
	assertIndexExists(t, ctx, db, "idx_observed_samples_session")

	// The data model seeds the singleton import row.
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM history_import_state WHERE id = 1`).Scan(&status); err != nil {
		t.Fatalf("read seeded import state: %v", err)
	}
	if status != "not_started" {
		t.Fatalf("seeded import status = %q, want not_started", status)
	}

	// Up is idempotent.
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("second Up: %v", err)
	}

	if _, err := provider.DownTo(ctx, 0); err != nil {
		t.Fatalf("DownTo: %v", err)
	}
	for _, table := range requiredTables {
		if tableExists(t, ctx, db, table) {
			t.Fatalf("table %q still present after DownTo(0)", table)
		}
	}
}

func TestMigrationNumberingMatchesFilenameConvention(t *testing.T) {
	entries, err := migrations.FS.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || len(name) < 4 || filepath.Ext(name) != ".sql" {
			t.Fatalf("unexpected embedded file %q", name)
		}
	}
}

func mustVersions(t *testing.T) []int64 {
	t.Helper()
	versions, err := migrations.Versions()
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	return versions
}

func tableExists(t *testing.T, ctx context.Context, db *sql.DB, table string) bool {
	t.Helper()
	var name string
	err := db.QueryRowContext(ctx,
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name)
	if err == sql.ErrNoRows {
		return false
	}
	if err != nil {
		t.Fatalf("table lookup %q: %v", table, err)
	}
	return true
}

func assertIndexExists(t *testing.T, ctx context.Context, db *sql.DB, index string) {
	t.Helper()
	var name string
	if err := db.QueryRowContext(ctx,
		`SELECT name FROM sqlite_master WHERE type = 'index' AND name = ?`, index).Scan(&name); err != nil {
		t.Fatalf("index %q missing: %v", index, err)
	}
}
