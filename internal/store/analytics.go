package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// UpsertUser inserts or refreshes one Jellyfin user.
func (s *Store) UpsertUser(ctx context.Context, user ports.User) error {
	if user.ID == "" {
		return errors.New("store: user id is required")
	}
	_, err := s.write.ExecContext(ctx, `
		INSERT INTO users (id, name, is_hidden, last_seen_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			name = excluded.name,
			is_hidden = excluded.is_hidden,
			last_seen_at = excluded.last_seen_at`,
		user.ID, user.Name, boolInt(user.IsHidden), formatTime(user.LastSeenAt))
	if err != nil {
		return fmt.Errorf("store: upsert user %q: %w", user.ID, err)
	}
	return nil
}

// InsertActivityEntries imports activity-log rows, keyed by source_entry_key so
// re-importing the same history is a no-op. It returns how many rows were new.
func (s *Store) InsertActivityEntries(ctx context.Context, entries []ports.ActivityEntry) (int64, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: begin activity import: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO activity_log_entries
			(source_entry_key, jellyfin_entry_id, type, item_id, user_id, occurred_at, imported_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (source_entry_key) DO NOTHING`)
	if err != nil {
		return 0, fmt.Errorf("store: prepare activity insert: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	now := formatTime(time.Now().UTC())
	var inserted int64
	for _, entry := range entries {
		if entry.SourceKey == "" {
			return 0, errors.New("store: activity entry source key is required")
		}
		if entry.Type == "" {
			return 0, fmt.Errorf("store: activity entry %q type is required", entry.SourceKey)
		}
		result, err := stmt.ExecContext(ctx,
			entry.SourceKey,
			nullString(entry.JellyfinEntryID),
			entry.Type,
			nullString(entry.ItemID),
			nullString(entry.UserID),
			formatTime(entry.OccurredAt),
			now,
		)
		if err != nil {
			return 0, fmt.Errorf("store: insert activity entry %q: %w", entry.SourceKey, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("store: count activity insert %q: %w", entry.SourceKey, err)
		}
		inserted += affected
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit activity import: %w", err)
	}
	return inserted, nil
}

// ListResumableSessions returns sessions still marked active, plus those closed
// at or after closedSince. Oldest sample first, so a caller indexing by player
// keeps the most recent sitting.
func (s *Store) ListResumableSessions(ctx context.Context, closedSince time.Time) ([]ports.ObservedSession, error) {
	rows, err := s.read.QueryContext(ctx, `
		SELECT session_key, user_id, item_id, last_position_ticks, last_sample_at,
		       observed_seconds, is_active
		FROM observed_sessions
		WHERE is_active = 1 OR `+tsExpr("ended_at")+` >= ?
		ORDER BY is_active, `+tsExpr("last_sample_at"), rangeBound(closedSince))
	if err != nil {
		return nil, fmt.Errorf("store: list resumable sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var sessions []ports.ObservedSession
	for rows.Next() {
		var (
			session     ports.ObservedSession
			position    sql.NullInt64
			lastSample  sql.NullString
			isActiveInt int
		)
		if err := rows.Scan(
			&session.SessionKey,
			&session.UserID,
			&session.ItemID,
			&position,
			&lastSample,
			&session.ObservedSeconds,
			&isActiveInt,
		); err != nil {
			return nil, fmt.Errorf("store: scan resumable session: %w", err)
		}
		session.LastPositionTicks = position.Int64
		session.IsActive = isActiveInt != 0
		lastSampleAt, err := timePtr(lastSample)
		if err != nil {
			return nil, err
		}
		if lastSampleAt != nil {
			session.LastSampleAt = *lastSampleAt
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate resumable sessions: %w", err)
	}
	return sessions, nil
}

// SaveObservedSample upserts one session sample. observed_seconds is the
// running total computed by the sampler; this method credits only the increase
// since the previously persisted total into observed_samples, in one
// transaction with the session upsert.
//
// Reading the previous total from the database makes restarts and replayed
// samples safe: a cumulative value that did not grow credits nothing, so watch
// time is never double-counted. max_position_ticks only ever grows.
//
// Method, device and client keep their last known value: the sample that closes
// a vanished session cannot report them.
func (s *Store) SaveObservedSample(ctx context.Context, sample ports.ObservedSample) error {
	if sample.SessionKey == "" {
		return errors.New("store: observed sample session key is required")
	}
	if sample.UserID == "" || sample.ItemID == "" {
		return fmt.Errorf("store: observed sample %q user and item are required", sample.SessionKey)
	}
	sampleAt := formatTime(sample.SampleAt)

	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin observed sample: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var previous int64
	err = tx.QueryRowContext(ctx,
		`SELECT observed_seconds FROM observed_sessions WHERE session_key = ?`,
		sample.SessionKey).Scan(&previous)
	if errors.Is(err, sql.ErrNoRows) {
		previous = 0
	} else if err != nil {
		return fmt.Errorf("store: read prior observed total %q: %w", sample.SessionKey, err)
	}
	credited := sample.ObservedSeconds - previous
	if credited < 0 {
		// A cumulative total never shrinks; anything else is a stale replay.
		credited = 0
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO observed_sessions
			(id, session_key, user_id, item_id, started_at, ended_at, observed_seconds,
			 last_position_ticks, last_sample_at, max_position_ticks, play_method,
			 device_name, client_name, is_active, is_paused)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (session_key) DO UPDATE SET
			user_id = excluded.user_id,
			item_id = excluded.item_id,
			ended_at = excluded.ended_at,
			observed_seconds = max(observed_sessions.observed_seconds, excluded.observed_seconds),
			last_position_ticks = excluded.last_position_ticks,
			last_sample_at = excluded.last_sample_at,
			max_position_ticks = max(observed_sessions.max_position_ticks, excluded.max_position_ticks),
			play_method = COALESCE(excluded.play_method, observed_sessions.play_method),
			device_name = COALESCE(excluded.device_name, observed_sessions.device_name),
			client_name = COALESCE(excluded.client_name, observed_sessions.client_name),
			is_active = excluded.is_active,
			is_paused = excluded.is_paused`,
		newID(),
		sample.SessionKey,
		sample.UserID,
		sample.ItemID,
		sampleAt,
		endedAtFor(sample, sampleAt),
		sample.ObservedSeconds,
		sample.PositionTicks,
		sampleAt,
		max(sample.PositionTicks, 0),
		nullString(sample.PlayMethod),
		nullString(sample.DeviceName),
		nullString(sample.ClientName),
		boolInt(sample.Active),
		boolInt(sample.Paused),
	)
	if err != nil {
		return fmt.Errorf("store: save observed sample %q: %w", sample.SessionKey, err)
	}

	if credited > 0 {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO observed_samples
				(id, session_key, user_id, item_id, sample_at, credited_seconds,
				 play_method, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			newID(),
			sample.SessionKey,
			sample.UserID,
			sample.ItemID,
			formatSampleTime(sample.SampleAt),
			credited,
			nullString(sample.PlayMethod),
			formatTime(time.Now().UTC()),
		)
		if err != nil {
			return fmt.Errorf("store: insert observed sample %q: %w", sample.SessionKey, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit observed sample %q: %w", sample.SessionKey, err)
	}
	return nil
}

// formatSampleTime writes observed sample instants at fixed second precision.
// The column is range-filtered with plain string comparison, which only orders
// correctly when every value has the same width (formatTime trims zeros).
func formatSampleTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func endedAtFor(sample ports.ObservedSample, sampleAt string) any {
	if sample.Active {
		return nil
	}
	return sampleAt
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
