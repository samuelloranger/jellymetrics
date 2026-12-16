package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
)

// GenrePlaysInRange counts one play per genre of every merged, deduplicated
// play in the range. An empty userID means every user. TotalPlays is the unique
// play count, so genre shares may overlap it.
func (s *Store) GenrePlaysInRange(ctx context.Context, from, to time.Time, userID string) (analytics.GenrePlayCounts, error) {
	plays, err := s.PlaysInRange(ctx, from, to)
	if err != nil {
		return analytics.GenrePlayCounts{}, err
	}
	genresByItem, err := s.genresByItem(ctx)
	if err != nil {
		return analytics.GenrePlayCounts{}, err
	}
	counts := map[string]int{}
	total := 0
	for _, play := range plays {
		if userID != "" && play.UserID != userID {
			continue
		}
		total++
		for _, genre := range genresByItem[play.ItemID] {
			if genre == "" {
				continue
			}
			counts[genre]++
		}
	}
	out := make([]analytics.GenrePlays, 0, len(counts))
	for genre, plays := range counts {
		out = append(out, analytics.GenrePlays{Genre: genre, Plays: plays})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Plays != out[j].Plays {
			return out[i].Plays > out[j].Plays
		}
		return out[i].Genre < out[j].Genre
	})
	return analytics.GenrePlayCounts{Genres: out, TotalPlays: total}, nil
}

// genresByItem loads the whole genre table once. The catalog is small (a few
// thousand rows), so one query beats a join per play.
func (s *Store) genresByItem(ctx context.Context) (map[string][]string, error) {
	rows, err := s.read.QueryContext(ctx,
		`SELECT item_id, genre FROM media_item_genres ORDER BY item_id, genre`)
	if err != nil {
		return nil, fmt.Errorf("store: list item genres: %w", err)
	}
	defer func() { _ = rows.Close() }()

	byItem := map[string][]string{}
	for rows.Next() {
		var itemID, genre string
		if err := rows.Scan(&itemID, &genre); err != nil {
			return nil, fmt.Errorf("store: scan item genre: %w", err)
		}
		byItem[itemID] = append(byItem[itemID], genre)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate item genres: %w", err)
	}
	return byItem, nil
}

// SessionStatsInRange groups observed samples by session inside the range.
// Play method falls back to the samples because a session row can have none
// while its samples recorded one. Device and client names stay "" when the
// session never reported them.
func (s *Store) SessionStatsInRange(ctx context.Context, from, to time.Time, userID string) ([]analytics.SessionStat, error) {
	where := []string{"ob.sample_at >= ?", "ob.sample_at < ?"}
	args := []any{formatSampleTime(from), formatSampleTime(to)}
	if userID != "" {
		where = append(where, "s.user_id = ?")
		args = append(args, userID)
	}
	rows, err := s.read.QueryContext(ctx, `
		SELECT s.session_key, s.user_id, COALESCE(u.name, ''),
		       COALESCE(s.device_name, ''), COALESCE(s.client_name, ''),
		       COALESCE(NULLIF(s.play_method, ''), MAX(ob.play_method), ''),
		       COALESCE(SUM(ob.credited_seconds), 0)
		FROM observed_samples ob
		JOIN observed_sessions s ON s.session_key = ob.session_key
		LEFT JOIN users u ON u.id = s.user_id
		WHERE `+strings.Join(where, " AND ")+`
		GROUP BY s.session_key, s.user_id, u.name, s.device_name, s.client_name, s.play_method
		ORDER BY s.session_key`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list session stats: %w", err)
	}
	defer func() { _ = rows.Close() }()

	stats := []analytics.SessionStat{}
	for rows.Next() {
		var stat analytics.SessionStat
		if err := rows.Scan(&stat.SessionKey, &stat.UserID, &stat.UserName,
			&stat.DeviceName, &stat.ClientName, &stat.PlayMethod, &stat.ObservedSeconds); err != nil {
			return nil, fmt.Errorf("store: scan session stat: %w", err)
		}
		stats = append(stats, stat)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate session stats: %w", err)
	}
	return stats, nil
}

// SeriesPlaysInRange groups one user's merged, deduplicated plays by show for
// episodes (falling back to the item name when the series row is not synced)
// and by item name for everything else, then keeps the top five.
func (s *Store) SeriesPlaysInRange(ctx context.Context, from, to time.Time, userID string) ([]analytics.SeriesPlays, error) {
	plays, err := s.PlaysInRange(ctx, from, to)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, play := range plays {
		if userID != "" && play.UserID != userID {
			continue
		}
		name := play.ItemName
		if play.SeriesName != "" {
			name = play.SeriesName
		}
		// Plays whose item is no longer in the catalog have no name to show;
		// ranking them as one "Unknown item" would top the list without saying
		// anything. They still count in the play total.
		if name == "" {
			continue
		}
		counts[name]++
	}
	out := make([]analytics.SeriesPlays, 0, len(counts))
	for name, plays := range counts {
		out = append(out, analytics.SeriesPlays{Name: name, Plays: plays})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Plays != out[j].Plays {
			return out[i].Plays > out[j].Plays
		}
		return out[i].Name < out[j].Name
	})
	return head(out, analytics.SeriesPlaysLimit), nil
}

// TitleWatchSecondsInRange sums credited sample seconds per top-titles
// group (series id for episodes, else the item id). Samples are clipped to
// the window by sample_at — the same rule every range total follows — so a
// session straddling a boundary contributes only its in-window seconds.
// Grouping needs the catalog row for series_id; items no longer in the
// catalog group under their own id and simply never rank.
func (s *Store) TitleWatchSecondsInRange(ctx context.Context, from, to time.Time) (map[string]int64, error) {
	rows, err := s.read.QueryContext(ctx, `
		SELECT COALESCE(NULLIF(m.series_id, ''), s.item_id) AS group_id,
		       COALESCE(SUM(ob.credited_seconds), 0)
		FROM observed_samples ob
		JOIN observed_sessions s ON s.session_key = ob.session_key
		LEFT JOIN media_items m ON m.id = s.item_id
		WHERE ob.sample_at >= ? AND ob.sample_at < ?
		GROUP BY group_id`, formatSampleTime(from), formatSampleTime(to))
	if err != nil {
		return nil, fmt.Errorf("store: title watch seconds: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := map[string]int64{}
	for rows.Next() {
		var groupID string
		var seconds int64
		if err := rows.Scan(&groupID, &seconds); err != nil {
			return nil, fmt.Errorf("store: scan title watch seconds: %w", err)
		}
		out[groupID] = seconds
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate title watch seconds: %w", err)
	}
	return out, nil
}

// RecentActivityForUser mirrors RecentActivity for one user: newest watches,
// one row per play, live sessions merged onto their activity-log start.
func (s *Store) RecentActivityForUser(ctx context.Context, userID string, limit int) ([]analytics.ActivityRow, error) {
	if limit <= 0 {
		limit = analytics.UserDetailRecentLimit
	}
	// Read a wider slice than the page so matching cannot empty it.
	fetch := limit * 4
	activityStarts, err := s.activityStartsForUser(ctx, userID, fetch)
	if err != nil {
		return nil, err
	}
	live, err := s.livePlaysForUser(ctx, userID, fetch)
	if err != nil {
		return nil, err
	}

	rows := mergeWatchRows(activityStarts, live)
	sortRowsDesc(rows)
	return head(rows, limit), nil
}

// activityStartsForUser is activityStarts scoped to one user.
func (s *Store) activityStartsForUser(ctx context.Context, userID string, limit int) ([]analytics.Play, error) {
	rows, err := s.read.QueryContext(ctx, `
		SELECT a.source_entry_key, COALESCE(a.user_id, ''), COALESCE(u.name, ''),
		       COALESCE(a.item_id, ''), COALESCE(m.name, ''), COALESCE(m.type, ''),
		       COALESCE(series.name, ''), COALESCE(m.series_id, ''), a.occurred_at
		FROM activity_log_entries a
		LEFT JOIN users u ON u.id = a.user_id
		LEFT JOIN media_items m ON m.id = a.item_id
		LEFT JOIN media_items series ON series.id = m.series_id
		WHERE COALESCE(a.user_id, '') = ?
		  AND REPLACE(LOWER(a.type), '_', '.') IN ('playback.start', 'videoplayback')
		ORDER BY `+tsExpr("a.occurred_at")+` DESC, a.source_entry_key DESC
		LIMIT ?`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list user activity starts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	plays := []analytics.Play{}
	for rows.Next() {
		var (
			play     analytics.Play
			occurred string
		)
		if err := rows.Scan(&play.ID, &play.UserID, &play.UserName, &play.ItemID,
			&play.ItemName, &play.ItemType, &play.SeriesName, &play.SeriesID, &occurred); err != nil {
			return nil, fmt.Errorf("store: scan user activity start: %w", err)
		}
		if play.StartAt, err = parseTime(occurred); err != nil {
			return nil, err
		}
		play.Source = analytics.SourceActivityLog
		plays = append(plays, play)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate user activity starts: %w", err)
	}
	return plays, nil
}

// livePlaysForUser is livePlays scoped to one user.
func (s *Store) livePlaysForUser(ctx context.Context, userID string, limit int) ([]analytics.Play, error) {
	rows, err := s.read.QueryContext(ctx, `
		SELECT s.session_key, s.user_id, COALESCE(u.name, ''), s.item_id,
		       COALESCE(m.name, ''), COALESCE(m.type, ''), COALESCE(series.name, ''),
		       COALESCE(m.series_id, ''), s.started_at, COALESCE(o.seconds, 0),
		       s.ended_at, s.is_active, s.max_position_ticks, COALESCE(m.runtime_ticks, 0)
		FROM observed_sessions s
		LEFT JOIN users u ON u.id = s.user_id
		LEFT JOIN media_items m ON m.id = s.item_id
		LEFT JOIN media_items series ON series.id = m.series_id
		LEFT JOIN (
			SELECT session_key, SUM(credited_seconds) AS seconds
			FROM observed_samples
			GROUP BY session_key
		) o ON o.session_key = s.session_key
		WHERE s.user_id = ?
		ORDER BY `+tsExpr("s.started_at")+` DESC, s.session_key DESC
		LIMIT ?`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list user live plays: %w", err)
	}
	defer func() { _ = rows.Close() }()

	plays := []analytics.Play{}
	for rows.Next() {
		var (
			play     analytics.Play
			started  string
			observed int64
			ended    sql.NullString
			active   int
		)
		if err := rows.Scan(&play.SessionKey, &play.UserID, &play.UserName, &play.ItemID,
			&play.ItemName, &play.ItemType, &play.SeriesName, &play.SeriesID, &started, &observed,
			&ended, &active, &play.MaxPositionTicks, &play.RuntimeTicks); err != nil {
			return nil, fmt.Errorf("store: scan user live play: %w", err)
		}
		if play.StartAt, err = parseTime(started); err != nil {
			return nil, err
		}
		play.ID = "live:" + play.SessionKey
		play.Source = analytics.SourceLive
		play.ObservedSeconds = &observed
		play.Active = active != 0
		if play.EndedAt, err = timePtr(ended); err != nil {
			return nil, err
		}
		plays = append(plays, play)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate user live plays: %w", err)
	}
	return plays, nil
}
