package store

import (
	"context"
	"fmt"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
)

// LiveSessions lists the observed sessions whose last sample is at or after
// staleBefore and that the sampler has not closed. Rows are ordered oldest
// start first, so the longest-running playback reads at the top.
func (s *Store) LiveSessions(ctx context.Context, staleBefore time.Time) ([]analytics.LiveSession, error) {
	rows, err := s.read.QueryContext(ctx, `
		SELECT s.session_key, s.user_id, COALESCE(u.name, ''), s.item_id,
		       COALESCE(m.name, ''), COALESCE(m.type, ''), COALESCE(m.series_id, ''),
		       COALESCE(series.name, ''), m.season_number, m.episode_number,
		       COALESCE(s.last_position_ticks, 0), COALESCE(m.runtime_ticks, 0),
		       COALESCE(s.play_method, ''), COALESCE(s.device_name, ''), COALESCE(s.client_name, ''),
		       s.is_paused, s.started_at, s.last_sample_at, s.observed_seconds
		FROM observed_sessions s
		LEFT JOIN users u ON u.id = s.user_id
		LEFT JOIN media_items m ON m.id = s.item_id
		LEFT JOIN media_items series ON series.id = m.series_id
		WHERE s.is_active = 1 AND s.last_sample_at >= ?
		ORDER BY `+tsExpr("s.started_at")+` ASC, s.session_key ASC`,
		rangeBound(staleBefore))
	if err != nil {
		return nil, fmt.Errorf("store: list live sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []analytics.LiveSession{}
	for rows.Next() {
		var (
			session         analytics.LiveSession
			season, episode *int64
			paused          int64
			started         string
			lastSample      string
		)
		if err := rows.Scan(&session.SessionKey, &session.UserID, &session.UserName, &session.ItemID,
			&session.ItemName, &session.ItemType, &session.SeriesID, &session.SeriesName,
			&season, &episode, &session.PositionTicks, &session.RuntimeTicks,
			&session.PlayMethod, &session.DeviceName, &session.ClientName,
			&paused, &started, &lastSample, &session.ObservedSeconds); err != nil {
			return nil, fmt.Errorf("store: scan live session: %w", err)
		}
		session.SeasonNumber = intPtr(season)
		session.EpisodeNumber = intPtr(episode)
		session.Paused = paused != 0
		if session.StartedAt, err = parseTime(started); err != nil {
			return nil, err
		}
		if session.LastSampleAt, err = parseTime(lastSample); err != nil {
			return nil, err
		}
		out = append(out, session)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read live sessions: %w", err)
	}
	return out, nil
}

// intPtr narrows a nullable SQLite integer to the pointer the API uses to tell
// "unknown" from zero.
func intPtr(value *int64) *int {
	if value == nil {
		return nil
	}
	narrowed := int(*value)
	return &narrowed
}
