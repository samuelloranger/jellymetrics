// Package store implements ports.Store on top of a single SQLite database.
//
// The database lives at /data/app.db. Every connection uses WAL journaling,
// foreign keys, and a five-second busy timeout. Writes go through one
// serialized connection while reads fan out over a small read-only pool, which
// is the shape SQLite wants for one writer plus concurrent readers.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"github.com/samuelloranger/jellymetrics/internal/migrations"
	"github.com/samuelloranger/jellymetrics/internal/ports"
)

const (
	// DefaultBusyTimeout keeps concurrent readers and the writer from failing
	// instantly with SQLITE_BUSY under short lock contention.
	DefaultBusyTimeout = 5 * time.Second
	// DefaultReadConns is deliberately small: one app instance serves one
	// household, and extra connections only cost memory.
	DefaultReadConns = 4
)

// Options configures Open.
type Options struct {
	// Path is the database file path. Required.
	Path string
	// ReadConns is the read pool size. Zero means DefaultReadConns.
	ReadConns int
	// BusyTimeout is applied to every connection. Zero means DefaultBusyTimeout.
	BusyTimeout time.Duration
}

// Store implements ports.Store.
type Store struct {
	path  string
	write *sql.DB
	read  *sql.DB
}

var _ ports.Store = (*Store)(nil)

// Open creates the database directory if needed, opens both pools, and applies
// embedded migrations. Opening an existing database is idempotent.
func Open(ctx context.Context, opts Options) (*Store, error) {
	if strings.TrimSpace(opts.Path) == "" {
		return nil, errors.New("store: database path is required")
	}
	if opts.ReadConns <= 0 {
		opts.ReadConns = DefaultReadConns
	}
	if opts.BusyTimeout <= 0 {
		opts.BusyTimeout = DefaultBusyTimeout
	}
	if err := os.MkdirAll(filepath.Dir(opts.Path), 0o750); err != nil {
		return nil, fmt.Errorf("store: create database directory: %w", err)
	}

	write, err := sql.Open("sqlite", dsn(opts.Path, false, opts.BusyTimeout))
	if err != nil {
		return nil, fmt.Errorf("store: open writer: %w", err)
	}
	// One writer connection: SQLite allows exactly one writer, and serializing
	// here turns lock contention into a short wait instead of a busy error.
	write.SetMaxOpenConns(1)
	write.SetMaxIdleConns(1)
	write.SetConnMaxLifetime(0)

	if err := write.PingContext(ctx); err != nil {
		_ = write.Close()
		return nil, fmt.Errorf("store: ping writer: %w", err)
	}
	if err := applyMigrations(ctx, write); err != nil {
		_ = write.Close()
		return nil, err
	}

	read, err := sql.Open("sqlite", dsn(opts.Path, true, opts.BusyTimeout))
	if err != nil {
		_ = write.Close()
		return nil, fmt.Errorf("store: open reader: %w", err)
	}
	read.SetMaxOpenConns(opts.ReadConns)
	read.SetMaxIdleConns(opts.ReadConns)
	read.SetConnMaxLifetime(0)
	if err := read.PingContext(ctx); err != nil {
		_ = read.Close()
		_ = write.Close()
		return nil, fmt.Errorf("store: ping reader: %w", err)
	}

	return &Store{path: opts.Path, write: write, read: read}, nil
}

// applyMigrations runs the embedded goose migrations against the writer.
func applyMigrations(ctx context.Context, db *sql.DB) error {
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, migrations.FS)
	if err != nil {
		return fmt.Errorf("store: prepare migrations: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("store: apply migrations: %w", err)
	}
	return nil
}

// dsn builds a SQLite URI. Pragmas are repeated query parameters so modernc
// executes them on every new connection, not just the first one. Journal and
// sync pragmas are writer-only: a read-only connection cannot set them and
// SQLite reports that as a write on a readonly database.
func dsn(path string, readOnly bool, busyTimeout time.Duration) string {
	params := url.Values{}
	params.Add("_pragma", "foreign_keys(1)")
	params.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()))
	if readOnly {
		params.Set("mode", "ro")
		params.Add("_pragma", "query_only(1)")
	} else {
		params.Add("_pragma", "journal_mode(WAL)")
		params.Add("_pragma", "synchronous(NORMAL)")
		// Take the write lock up front instead of upgrading mid-transaction,
		// which is the classic SQLITE_BUSY deadlock between two writers.
		params.Set("_txlock", "immediate")
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: params.Encode()}
	return u.String()
}

// Path returns the database file path.
func (s *Store) Path() string { return s.path }

// Close closes both pools.
func (s *Store) Close() error {
	var errs []error
	if s.read != nil {
		errs = append(errs, s.read.Close())
	}
	if s.write != nil {
		errs = append(errs, s.write.Close())
	}
	return errors.Join(errs...)
}

// Ping verifies the writer and a reader respond.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.write.PingContext(ctx); err != nil {
		return fmt.Errorf("store: writer unavailable: %w", err)
	}
	if err := s.read.PingContext(ctx); err != nil {
		return fmt.Errorf("store: reader unavailable: %w", err)
	}
	return nil
}

// SchemaVersion reports the current goose migration version.
func (s *Store) SchemaVersion(ctx context.Context) (int64, error) {
	version, err := goose.GetDBVersionContext(ctx, s.write)
	if err != nil {
		return 0, fmt.Errorf("store: read schema version: %w", err)
	}
	return version, nil
}

// LatestSchemaVersion reports the newest version embedded in the binary.
func LatestSchemaVersion() (int64, error) {
	versions, err := migrations.Versions()
	if err != nil {
		return 0, err
	}
	if len(versions) == 0 {
		return 0, errors.New("store: no migrations embedded")
	}
	return versions[len(versions)-1], nil
}

// GetSetting returns one app_settings value.
func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var value string
	err := s.read.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ports.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: get setting %q: %w", key, err)
	}
	return value, nil
}

// GetSettings returns the known subset of the requested keys. Missing keys are
// absent from the result.
func (s *Store) GetSettings(ctx context.Context, keys ...string) (map[string]string, error) {
	result := make(map[string]string, len(keys))
	for _, key := range keys {
		value, err := s.GetSetting(ctx, key)
		if errors.Is(err, ports.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		result[key] = value
	}
	return result, nil
}

// SetSetting upserts one app_settings value.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	return s.SetSettings(ctx, map[string]string{key: value})
}

// SetSettings upserts several settings atomically. Setup uses this so a partial
// write can never leave a half-configured database behind.
func (s *Store) SetSettings(ctx context.Context, values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin settings transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO app_settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`)
	if err != nil {
		return fmt.Errorf("store: prepare settings upsert: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for key, value := range values {
		if _, err := stmt.ExecContext(ctx, key, value); err != nil {
			return fmt.Errorf("store: set setting %q: %w", key, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit settings: %w", err)
	}
	return nil
}

// formatTime stores instants as RFC3339 UTC strings.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// parseTime reads the RFC3339 UTC strings written by formatTime.
func parseTime(value string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: parse timestamp %q: %w", value, err)
	}
	return t.UTC(), nil
}

func nullTimeString(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTime(*t)
}

func nullString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// timePtr converts a nullable column into *time.Time.
func timePtr(value sql.NullString) (*time.Time, error) {
	if !value.Valid || value.String == "" {
		return nil, nil
	}
	t, err := parseTime(value.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// stringPtr converts a nullable column into "" when absent.
func stringPtr(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}
