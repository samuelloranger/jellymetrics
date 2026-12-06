package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// StatusNotStarted is the history-import status before the first run.
const StatusNotStarted = "not_started"

// GetHistoryImportState returns the singleton import state. A missing row (for
// example after a manual truncate) reads as "not_started", not an error.
func (s *Store) GetHistoryImportState(ctx context.Context) (ports.HistoryImportState, error) {
	var (
		state   ports.HistoryImportState
		cursor  sql.NullString
		oldest  sql.NullString
		newest  sql.NullString
		polled  sql.NullString
		lastErr sql.NullString
		updated string
	)
	err := s.read.QueryRowContext(ctx, `
		SELECT status, cursor, imported_count, oldest_entry_at, newest_entry_at,
		       last_polled_at, last_error, updated_at
		FROM history_import_state
		WHERE id = 1`).Scan(
		&state.Status, &cursor, &state.ImportedCount, &oldest, &newest,
		&polled, &lastErr, &updated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.HistoryImportState{Status: StatusNotStarted, UpdatedAt: time.Now().UTC()}, nil
	}
	if err != nil {
		return ports.HistoryImportState{}, fmt.Errorf("store: get history import state: %w", err)
	}
	state.Cursor = stringPtr(cursor)
	state.LastError = stringPtr(lastErr)
	if state.OldestEntryAt, err = timePtr(oldest); err != nil {
		return ports.HistoryImportState{}, err
	}
	if state.NewestEntryAt, err = timePtr(newest); err != nil {
		return ports.HistoryImportState{}, err
	}
	if state.LastPolledAt, err = timePtr(polled); err != nil {
		return ports.HistoryImportState{}, err
	}
	if state.UpdatedAt, err = parseTime(updated); err != nil {
		return ports.HistoryImportState{}, err
	}
	return state, nil
}

// SaveHistoryImportState upserts the singleton import state row.
func (s *Store) SaveHistoryImportState(ctx context.Context, state ports.HistoryImportState) error {
	if state.Status == "" {
		return errors.New("store: history import status is required")
	}
	updatedAt := state.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	_, err := s.write.ExecContext(ctx, `
		INSERT INTO history_import_state
			(id, status, cursor, imported_count, oldest_entry_at, newest_entry_at,
			 last_polled_at, last_error, updated_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			status = excluded.status,
			cursor = excluded.cursor,
			imported_count = excluded.imported_count,
			oldest_entry_at = excluded.oldest_entry_at,
			newest_entry_at = excluded.newest_entry_at,
			last_polled_at = excluded.last_polled_at,
			last_error = excluded.last_error,
			updated_at = excluded.updated_at`,
		state.Status,
		nullString(state.Cursor),
		state.ImportedCount,
		nullTimeString(state.OldestEntryAt),
		nullTimeString(state.NewestEntryAt),
		nullTimeString(state.LastPolledAt),
		nullString(state.LastError),
		formatTime(updatedAt),
	)
	if err != nil {
		return fmt.Errorf("store: save history import state: %w", err)
	}
	return nil
}

// InsertHistoryGap records one known hole in the imported history.
func (s *Store) InsertHistoryGap(ctx context.Context, gap ports.HistoryGap) error {
	if gap.Reason == "" {
		return errors.New("store: history gap reason is required")
	}
	_, err := s.write.ExecContext(ctx, `
		INSERT INTO history_gaps (from_at, to_at, reason, created_at)
		VALUES (?, ?, ?, ?)`,
		formatTime(gap.FromAt), formatTime(gap.ToAt), gap.Reason, formatTime(time.Now().UTC()))
	if err != nil {
		return fmt.Errorf("store: insert history gap: %w", err)
	}
	return nil
}
