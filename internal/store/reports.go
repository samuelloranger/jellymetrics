package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/quality"
)

// PlayDedupeWindow is how close two starts by the same user for the same item
// must be to count as one play, whether both come from the activity log or one
// is a live observed session. docs/analytics-rules.md specifies two minutes.
const PlayDedupeWindow = 2 * time.Minute

// rangeTimestampFormat matches SQLite's strftime('%Y-%m-%dT%H:%M:%f', …)
// output so range bounds compare as fixed-width text.
const rangeTimestampFormat = "2006-01-02T15:04:05.000"

// tsExpr normalises a stored RFC3339Nano column for range comparison and
// ordering. formatTime trims trailing zeros, so raw string comparison is not
// chronological; strftime pins every value to millisecond width. The dataset is
// one household, so the lost index range scan is cheap and correctness wins.
func tsExpr(column string) string {
	return "strftime('%Y-%m-%dT%H:%M:%f', " + column + ")"
}

func rangeBound(t time.Time) string { return t.UTC().Format(rangeTimestampFormat) }

// PlaysInRange returns unique playback starts in [from, to), merging the
// activity log with live observed sessions. A live session is dropped when an
// activity-log start for the same user and item sits within the dedupe window,
// so a play observed both ways counts once. Activity-log restarts inside that
// window collapse onto the first start.
func (s *Store) PlaysInRange(ctx context.Context, from, to time.Time) ([]analytics.Play, error) {
	lookback := from.Add(-PlayDedupeWindow)
	activityStarts, err := s.activityStarts(ctx, &lookback, &to, 0)
	if err != nil {
		return nil, err
	}
	live, err := s.livePlays(ctx, &from, &to, 0)
	if err != nil {
		return nil, err
	}
	kept := dedupeLivePlays(activityStarts, live)

	plays := make([]analytics.Play, 0, len(activityStarts)+len(kept))
	roots := playRoots(activityStarts)
	for i, play := range activityStarts {
		if roots[i] == i && !play.StartAt.Before(from) {
			plays = append(plays, play)
		}
	}
	plays = append(plays, kept...)
	sortPlaysDesc(plays)
	return plays, nil
}

// RecentActivity returns the newest watches across all time: one row per
// play, with any matched live session merged onto its activity-log start.
func (s *Store) RecentActivity(ctx context.Context, limit int) ([]analytics.ActivityRow, error) {
	if limit <= 0 {
		limit = 12
	}
	// Read a wider slice than the page so matching cannot empty it.
	fetch := limit * 4
	activityStarts, err := s.activityStarts(ctx, nil, nil, fetch)
	if err != nil {
		return nil, err
	}
	activityStarts = head(activityStarts, fetch)
	live, err := s.livePlays(ctx, nil, nil, fetch)
	if err != nil {
		return nil, err
	}

	rows := mergeWatchRows(activityStarts, live)
	sortRowsDesc(rows)
	return head(rows, limit), nil
}

// ActivityRowsInRange returns one row per watch that started in [from, to).
// Activity-log stop rows never become rows; a live session matched to a start
// within the dedupe window merges its observed watch onto that start's row.
func (s *Store) ActivityRowsInRange(ctx context.Context, from, to time.Time) ([]analytics.ActivityRow, error) {
	lookback := from.Add(-PlayDedupeWindow)
	starts, err := s.activityStarts(ctx, &lookback, &to, 0)
	if err != nil {
		return nil, err
	}
	// Live plays use the same lookback bound: a session first sampled just
	// before `from` can still be the match for a start just after it. The
	// OccurredAt filter below remains the range gate for rows.
	live, err := s.livePlays(ctx, &lookback, &to, 0)
	if err != nil {
		return nil, err
	}

	merged := mergeWatchRows(starts, live)
	rows := make([]analytics.ActivityRow, 0, len(merged))
	for _, row := range merged {
		if row.OccurredAt.Before(from) {
			continue
		}
		rows = append(rows, row)
	}
	sortRowsDesc(rows)
	return rows, nil
}

// CountActiveViewers counts distinct users with at least one play in the range.
func (s *Store) CountActiveViewers(ctx context.Context, from, to time.Time) (int, error) {
	plays, err := s.PlaysInRange(ctx, from, to)
	if err != nil {
		return 0, err
	}
	seen := map[string]struct{}{}
	for _, play := range plays {
		if play.UserID != "" {
			seen[play.UserID] = struct{}{}
		}
	}
	return len(seen), nil
}

// WatchedSecondsInRange sums credited sample seconds whose timestamp lands in
// the half-open range. Sessions crossing a boundary contribute only the samples
// inside it, never an apportioned session total.
func (s *Store) WatchedSecondsInRange(ctx context.Context, from, to time.Time) (int64, error) {
	var total int64
	err := s.read.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(credited_seconds), 0)
		FROM observed_samples
		WHERE sample_at >= ? AND sample_at < ?`,
		formatSampleTime(from), formatSampleTime(to)).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("store: sum watched seconds: %w", err)
	}
	return total, nil
}

// WatchedSecondsByUserInRange sums credited seconds per user in the range.
func (s *Store) WatchedSecondsByUserInRange(ctx context.Context, from, to time.Time) (map[string]int64, error) {
	rows, err := s.read.QueryContext(ctx, `
		SELECT user_id, COALESCE(SUM(credited_seconds), 0)
		FROM observed_samples
		WHERE sample_at >= ? AND sample_at < ?
		GROUP BY user_id`,
		formatSampleTime(from), formatSampleTime(to))
	if err != nil {
		return nil, fmt.Errorf("store: sum watched seconds by user: %w", err)
	}
	defer func() { _ = rows.Close() }()

	totals := map[string]int64{}
	for rows.Next() {
		var userID string
		var seconds int64
		if err := rows.Scan(&userID, &seconds); err != nil {
			return nil, fmt.Errorf("store: scan per-user watch time: %w", err)
		}
		totals[userID] = seconds
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate per-user watch time: %w", err)
	}
	return totals, nil
}

// PlayCountsByUser ranks users by play count descending, then name ascending.
func (s *Store) PlayCountsByUser(ctx context.Context, from, to time.Time) ([]analytics.UserPlays, error) {
	plays, err := s.PlaysInRange(ctx, from, to)
	if err != nil {
		return nil, err
	}
	counts := map[string]*analytics.UserPlays{}
	for _, play := range plays {
		if play.UserID == "" {
			continue
		}
		row, ok := counts[play.UserID]
		if !ok {
			row = &analytics.UserPlays{UserID: play.UserID}
			counts[play.UserID] = row
		}
		row.Plays++
		if row.UserName == "" && play.UserName != "" {
			row.UserName = play.UserName
		}
	}
	out := make([]analytics.UserPlays, 0, len(counts))
	for _, row := range counts {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Plays != out[j].Plays {
			return out[i].Plays > out[j].Plays
		}
		if out[i].UserName != out[j].UserName {
			return out[i].UserName < out[j].UserName
		}
		return out[i].UserID < out[j].UserID
	})
	return out, nil
}

// ListUsers returns every synced Jellyfin user as a zero-play row so the podium
// can show people with no plays in the range. Hidden users are included: the
// household asked to see everyone.
func (s *Store) ListUsers(ctx context.Context) ([]analytics.UserPlays, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT id, name FROM users ORDER BY name ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list users: %w", err)
	}
	defer func() { _ = rows.Close() }()

	users := []analytics.UserPlays{}
	for rows.Next() {
		var user analytics.UserPlays
		if err := rows.Scan(&user.UserID, &user.UserName); err != nil {
			return nil, fmt.Errorf("store: scan user: %w", err)
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate users: %w", err)
	}
	return users, nil
}

// PeakHoursInRange buckets deduplicated play starts by local weekday and hour
// and always returns all 168 cells.
func (s *Store) PeakHoursInRange(ctx context.Context, from, to time.Time, loc *time.Location) ([]analytics.PeakCell, error) {
	plays, err := s.PlaysInRange(ctx, from, to)
	if err != nil {
		return nil, err
	}
	return analytics.PeakCells(plays, loc), nil
}

// ListHistoryGaps returns every known hole in the imported history.
func (s *Store) ListHistoryGaps(ctx context.Context) ([]ports.HistoryGap, error) {
	rows, err := s.read.QueryContext(ctx, `
		SELECT from_at, to_at, reason FROM history_gaps ORDER BY from_at`)
	if err != nil {
		return nil, fmt.Errorf("store: list history gaps: %w", err)
	}
	defer func() { _ = rows.Close() }()

	gaps := []ports.HistoryGap{}
	for rows.Next() {
		var fromRaw, toRaw, reason string
		if err := rows.Scan(&fromRaw, &toRaw, &reason); err != nil {
			return nil, fmt.Errorf("store: scan history gap: %w", err)
		}
		from, err := parseTime(fromRaw)
		if err != nil {
			return nil, err
		}
		to, err := parseTime(toRaw)
		if err != nil {
			return nil, err
		}
		gaps = append(gaps, ports.HistoryGap{FromAt: from, ToAt: to, Reason: reason})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate history gaps: %w", err)
	}
	return gaps, nil
}

// CatalogCounts reads the library aggregate and metadata coverage. Items the last
// completed sync did not see have left the server: their rows only stay to name
// old plays, so they are not counted.
func (s *Store) CatalogCounts(ctx context.Context) (analytics.CatalogCounts, error) {
	var counts analytics.CatalogCounts
	var syncedSince time.Time
	raw, err := s.GetSetting(ctx, "catalog_synced_at")
	if err != nil && !errors.Is(err, ports.ErrNotFound) {
		return analytics.CatalogCounts{}, fmt.Errorf("store: read catalog sync time: %w", err)
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		syncedSince = parsed.UTC()
		counts.LastSyncedAtValue = &syncedSince
	}
	inLibrary := tsExpr("last_seen_at") + " >= ?"
	since := rangeBound(syncedSince)

	err = s.read.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN width > 0 THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN video_bitrate > 0 THEN 1 ELSE 0 END), 0)
		FROM media_items
		WHERE `+inLibrary, since).Scan(&counts.Total, &counts.ResolutionKnown, &counts.BitrateKnown)
	if err != nil {
		return analytics.CatalogCounts{}, fmt.Errorf("store: count catalog: %w", err)
	}

	typeRows, err := s.read.QueryContext(ctx, `
		SELECT type, COUNT(*) FROM media_items
		WHERE `+inLibrary+`
		GROUP BY type
		ORDER BY COUNT(*) DESC, type`, since)
	if err != nil {
		return analytics.CatalogCounts{}, fmt.Errorf("store: count catalog by type: %w", err)
	}
	counts.ByType = []analytics.TypeCount{}
	for typeRows.Next() {
		var row analytics.TypeCount
		if err := typeRows.Scan(&row.Type, &row.Count); err != nil {
			_ = typeRows.Close()
			return analytics.CatalogCounts{}, fmt.Errorf("store: scan catalog type: %w", err)
		}
		counts.ByType = append(counts.ByType, row)
	}
	if err := typeRows.Err(); err != nil {
		_ = typeRows.Close()
		return analytics.CatalogCounts{}, fmt.Errorf("store: iterate catalog types: %w", err)
	}
	_ = typeRows.Close()

	resRows, err := s.read.QueryContext(ctx, `
		SELECT CASE
		         WHEN width IS NULL OR width <= 0 THEN 'Unknown'
		         WHEN width >= 3840 THEN '4K'
		         WHEN width >= 1920 THEN '1080p'
		         WHEN width >= 1280 THEN '720p'
		         ELSE 'SD'
		       END AS resolution,
		       COUNT(*)
		FROM media_items
		WHERE `+inLibrary+`
		GROUP BY resolution`, since)
	if err != nil {
		return analytics.CatalogCounts{}, fmt.Errorf("store: count catalog by resolution: %w", err)
	}
	buckets := map[string]int{}
	for resRows.Next() {
		var label string
		var count int
		if err := resRows.Scan(&label, &count); err != nil {
			_ = resRows.Close()
			return analytics.CatalogCounts{}, fmt.Errorf("store: scan catalog resolution: %w", err)
		}
		buckets[label] = count
	}
	if err := resRows.Err(); err != nil {
		_ = resRows.Close()
		return analytics.CatalogCounts{}, fmt.Errorf("store: iterate catalog resolutions: %w", err)
	}
	_ = resRows.Close()
	counts.ByResolution = []analytics.ResolutionCount{}
	for _, label := range []string{"4K", "1080p", "720p", "SD", "Unknown"} {
		if count, ok := buckets[label]; ok {
			counts.ByResolution = append(counts.ByResolution, analytics.ResolutionCount{Resolution: label, Count: count})
		}
	}

	return counts, nil
}

// CountQualityFindings returns the size of the read-only quality shortlist.
func (s *Store) CountQualityFindings(ctx context.Context) (int, error) {
	var count int
	if err := s.read.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM quality_findings f
		LEFT JOIN media_items m ON m.id = f.item_id
		WHERE NOT EXISTS (
			SELECT 1 FROM quality_exclusions e
			WHERE (e.kind = 'item' AND e.target_id = f.item_id)
			   OR (e.kind = 'series' AND e.target_id = m.series_id)
		)`).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count quality findings: %w", err)
	}
	return count, nil
}

// QualityFindings returns findings joined with current item names, sorted by
// score descending then item name.
func (s *Store) QualityFindings(ctx context.Context) ([]quality.Finding, error) {
	rows, err := s.read.QueryContext(ctx, `
		SELECT f.id, f.item_id, COALESCE(m.name, ''), COALESCE(m.type, ''),
		       COALESCE(series.name, ''), COALESCE(m.series_id, ''),
		       f.rule_id, f.rule_version, f.confidence, f.score, f.reason, f.facts_json
		FROM quality_findings f
		LEFT JOIN media_items m ON m.id = f.item_id
		LEFT JOIN media_items series ON series.id = m.series_id
		WHERE NOT EXISTS (
			SELECT 1 FROM quality_exclusions e
			WHERE (e.kind = 'item' AND e.target_id = f.item_id)
			   OR (e.kind = 'series' AND e.target_id = m.series_id)
		)`)
	if err != nil {
		return nil, fmt.Errorf("store: list quality findings: %w", err)
	}
	defer func() { _ = rows.Close() }()

	findings := []quality.Finding{}
	for rows.Next() {
		var (
			finding  quality.Finding
			factsRaw string
		)
		if err := rows.Scan(&finding.ID, &finding.ItemID, &finding.ItemName, &finding.ItemType,
			&finding.SeriesName, &finding.SeriesID, &finding.RuleID, &finding.RuleVersion, &finding.Confidence,
			&finding.Score, &finding.Reason, &factsRaw); err != nil {
			return nil, fmt.Errorf("store: scan quality finding: %w", err)
		}
		if factsRaw != "" {
			if err := json.Unmarshal([]byte(factsRaw), &finding.Facts); err != nil {
				return nil, fmt.Errorf("store: decode quality facts for %q: %w", finding.ID, err)
			}
		}
		findings = append(findings, finding)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate quality findings: %w", err)
	}
	quality.Sort(findings)
	return findings, nil
}

// MediaFacts returns items the quality rules can evaluate: a known positive
// width is the precondition for both versioned rules. Items last seen before
// seenSince have left the library and are not worth reviewing.
func (s *Store) MediaFacts(ctx context.Context, seenSince time.Time) ([]quality.Media, error) {
	rows, err := s.read.QueryContext(ctx, `
		SELECT id, name, type, width, COALESCE(height, 0),
		       COALESCE(video_bitrate, 0), COALESCE(video_codec, ''), COALESCE(container, '')
		FROM media_items
		WHERE width IS NOT NULL AND width > 0 AND `+tsExpr("last_seen_at")+` >= ?`, rangeBound(seenSince))
	if err != nil {
		return nil, fmt.Errorf("store: list media facts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := []quality.Media{}
	for rows.Next() {
		var item quality.Media
		if err := rows.Scan(&item.ItemID, &item.ItemName, &item.ItemType, &item.Width,
			&item.Height, &item.Bitrate, &item.Codec, &item.Container); err != nil {
			return nil, fmt.Errorf("store: scan media facts: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate media facts: %w", err)
	}
	return items, nil
}

// activityStarts reads activity-log playback starts, newest first. Nil bounds
// mean "no bound"; a positive limit caps the newest rows read.
func (s *Store) activityStarts(ctx context.Context, from, to *time.Time, limit int) ([]analytics.Play, error) {
	query, args := activityQuery(`
		SELECT a.source_entry_key, COALESCE(a.user_id, ''), COALESCE(u.name, ''),
		       COALESCE(a.item_id, ''), COALESCE(m.name, ''), COALESCE(m.type, ''),
		       COALESCE(series.name, ''), COALESCE(m.series_id, ''), a.occurred_at
		FROM activity_log_entries a
		LEFT JOIN users u ON u.id = a.user_id
		LEFT JOIN media_items m ON m.id = a.item_id
		LEFT JOIN media_items series ON series.id = m.series_id`,
		`REPLACE(LOWER(a.type), '_', '.') IN ('playback.start', 'videoplayback')`, from, to, limit)
	rows, err := s.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list activity starts: %w", err)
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
			return nil, fmt.Errorf("store: scan activity start: %w", err)
		}
		if play.StartAt, err = parseTime(occurred); err != nil {
			return nil, err
		}
		play.Source = analytics.SourceActivityLog
		plays = append(plays, play)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate activity starts: %w", err)
	}
	return plays, nil
}

// LatestActivityStartBefore returns the newest activity-log playback start for
// one user across itemIDs in [since, before), along with the item id that row
// names. It anchors an imported session to the play the activity log already
// counts, so the session is deduplicated instead of adding a second play; the
// returned item id must label the session's samples or the dedupe cannot pair
// them.
func (s *Store) LatestActivityStartBefore(ctx context.Context, userID string, itemIDs []string, since, before time.Time) (time.Time, string, bool, error) {
	if userID == "" || len(itemIDs) == 0 {
		return time.Time{}, "", false, nil
	}
	args := make([]any, 0, len(itemIDs)+3)
	args = append(args, userID)
	for _, id := range itemIDs {
		args = append(args, id)
	}
	args = append(args, rangeBound(since), rangeBound(before))

	var (
		occurred string
		itemID   string
	)
	err := s.read.QueryRowContext(ctx, `
		SELECT a.occurred_at, COALESCE(a.item_id, '')
		FROM activity_log_entries a
		WHERE COALESCE(a.user_id, '') = ?
		  AND a.item_id IN (?`+strings.Repeat(", ?", len(itemIDs)-1)+`)
		  AND REPLACE(LOWER(a.type), '_', '.') IN ('playback.start', 'videoplayback')
		  AND `+tsExpr("a.occurred_at")+` >= ? AND `+tsExpr("a.occurred_at")+` < ?
		ORDER BY `+tsExpr("a.occurred_at")+` DESC
		LIMIT 1`,
		args...).Scan(&occurred, &itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, "", false, nil
	}
	if err != nil {
		return time.Time{}, "", false, fmt.Errorf("store: read activity start near %s: %w", before.Format(time.RFC3339), err)
	}
	start, err := parseTime(occurred)
	if err != nil {
		return time.Time{}, "", false, err
	}
	return start, itemID, true, nil
}

// PlaybackItemIDs resolves the catalog ids a session may reference. JellyGlance
// stores the series id for episodes (its now-playing payload carries the series
// while the name is the episode), so the episode of that series with the same
// name is a second candidate. Movies keep just their own id.
func (s *Store) PlaybackItemIDs(ctx context.Context, itemID, itemName string) ([]string, error) {
	ids := []string{itemID}
	rows, err := s.read.QueryContext(ctx, `
		SELECT id FROM media_items
		WHERE type = 'Episode' AND series_id = ? AND name = ?`,
		itemID, itemName)
	if err != nil {
		return nil, fmt.Errorf("store: resolve episode ids for series %q: %w", itemID, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan episode id: %w", err)
		}
		if id != itemID {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate episode ids: %w", err)
	}
	return ids, nil
}

// HasUser reports whether the synced users table knows this id, so an import
// never writes a session for a placeholder or deleted account.
func (s *Store) HasUser(ctx context.Context, userID string) (bool, error) {
	var one int
	err := s.read.QueryRowContext(ctx, `SELECT 1 FROM users WHERE id = ?`, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: read user %q: %w", userID, err)
	}
	return true, nil
}

func activityQuery(selectFrom, predicate string, from, to *time.Time, limit int) (string, []any) {
	where := []string{predicate}
	args := []any{}
	if from != nil {
		where = append(where, tsExpr("a.occurred_at")+" >= ?")
		args = append(args, rangeBound(*from))
	}
	if to != nil {
		where = append(where, tsExpr("a.occurred_at")+" < ?")
		args = append(args, rangeBound(*to))
	}
	query := selectFrom + "\nWHERE " + strings.Join(where, " AND ") +
		"\nORDER BY " + tsExpr("a.occurred_at") + " DESC, a.source_entry_key DESC"
	if limit > 0 {
		query += "\nLIMIT ?"
		args = append(args, limit)
	}
	return query, args
}

// livePlays reads observed sessions as play starts, with their credited sample
// seconds. Nil bounds mean "no bound".
func (s *Store) livePlays(ctx context.Context, from, to *time.Time, limit int) ([]analytics.Play, error) {
	where := []string{}
	args := []any{}
	if from != nil {
		where = append(where, tsExpr("s.started_at")+" >= ?")
		args = append(args, rangeBound(*from))
	}
	if to != nil {
		where = append(where, tsExpr("s.started_at")+" < ?")
		args = append(args, rangeBound(*to))
	}
	query := `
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
		) o ON o.session_key = s.session_key`
	if len(where) > 0 {
		query += "\nWHERE " + strings.Join(where, " AND ")
	}
	query += "\nORDER BY " + tsExpr("s.started_at") + " DESC, s.session_key DESC"
	if limit > 0 {
		query += "\nLIMIT ?"
		args = append(args, limit)
	}

	rows, err := s.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list live plays: %w", err)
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
			return nil, fmt.Errorf("store: scan live play: %w", err)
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
		return nil, fmt.Errorf("store: iterate live plays: %w", err)
	}
	return plays, nil
}

// playRoots maps every activity-log start to the index of the start that opens
// its play. Jellyfin logs a new start when a player restarts the stream (a track
// or quality change), so a start within PlayDedupeWindow of the previous one for
// the same user and item continues that play. Comparing with the immediately
// previous start keeps the answer independent of the range being read, as long
// as the caller looks back one window.
func playRoots(starts []analytics.Play) []int {
	order := make([]int, len(starts))
	roots := make([]int, len(starts))
	for i := range starts {
		order[i], roots[i] = i, i
	}
	sort.SliceStable(order, func(a, b int) bool {
		return starts[order[a]].StartAt.Before(starts[order[b]].StartAt)
	})
	type playKey struct{ user, item string }
	last := map[playKey]int{}
	for _, i := range order {
		key := playKey{starts[i].UserID, starts[i].ItemID}
		if key.user == "" || key.item == "" {
			continue
		}
		if previous, ok := last[key]; ok &&
			starts[i].StartAt.Sub(starts[previous].StartAt) <= PlayDedupeWindow {
			roots[i] = roots[previous]
		}
		last[key] = i
	}
	return roots
}

// dedupeLivePlays drops a live play when an activity-log start for the same
// user and item falls inside the dedupe window.
func dedupeLivePlays(activityStarts, live []analytics.Play) []analytics.Play {
	kept := make([]analytics.Play, 0, len(live))
	for _, candidate := range live {
		duplicate := false
		for _, start := range activityStarts {
			if start.UserID == "" || start.UserID != candidate.UserID || start.ItemID != candidate.ItemID {
				continue
			}
			delta := start.StartAt.Sub(candidate.StartAt)
			if delta < 0 {
				delta = -delta
			}
			if delta <= PlayDedupeWindow {
				duplicate = true
				break
			}
		}
		if !duplicate {
			kept = append(kept, candidate)
		}
	}
	return kept
}

func playToActivityRow(play analytics.Play) analytics.ActivityRow {
	return analytics.ActivityRow{
		ID:              play.ID,
		Type:            analytics.EventPlaybackStart,
		UserID:          play.UserID,
		UserName:        play.UserName,
		ItemID:          play.ItemID,
		ItemName:        play.ItemName,
		ItemType:        play.ItemType,
		SeriesName:      play.SeriesName,
		SeriesID:        play.SeriesID,
		OccurredAt:      play.StartAt,
		DurationSeconds: play.ObservedSeconds,
		Source:          play.Source,
		Status:          analytics.WatchUnknown,
	}
}

// watchSpan is one live session's contribution to a merged watch.
type watchSpan struct {
	start        time.Time
	end          time.Time // session end; unused while open
	open         bool      // session still active: its interval has no end yet
	seconds      int64
	furthestTick int64
	runtimeTicks int64
	active       bool
	endedAt      *time.Time
}

var watchFarFuture = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

func (s watchSpan) endOrFarFuture() time.Time {
	if s.open {
		return watchFarFuture
	}
	return s.end
}

// watchAgg folds every live session matched to one activity start into the
// single watch the feed shows for it. Sequential sessions (a client reconnects
// mid-episode) add their seconds; overlapping sessions — two clients, or a
// duplicate registration — measured the same minutes twice, so an overlapping
// cluster contributes only its largest session instead of the sum.
type watchAgg struct {
	spans []watchSpan
}

func spanFromPlay(play analytics.Play) watchSpan {
	span := watchSpan{
		start: play.StartAt, open: play.Active, active: play.Active,
		endedAt: play.EndedAt, furthestTick: play.MaxPositionTicks,
		runtimeTicks: play.RuntimeTicks,
	}
	if play.EndedAt != nil {
		span.end = *play.EndedAt
	} else {
		span.end = play.StartAt
	}
	if play.ObservedSeconds != nil {
		span.seconds = *play.ObservedSeconds
	}
	return span
}

func (a *watchAgg) add(play analytics.Play) {
	a.spans = append(a.spans, spanFromPlay(play))
}

// totalSeconds sums sequential spans and takes the largest span of each
// overlapping cluster.
func (a watchAgg) totalSeconds() int64 {
	spans := append([]watchSpan(nil), a.spans...)
	sort.SliceStable(spans, func(i, j int) bool {
		if !spans[i].start.Equal(spans[j].start) {
			return spans[i].start.Before(spans[j].start)
		}
		return spans[i].endOrFarFuture().Before(spans[j].endOrFarFuture())
	})
	var total int64
	for i := 0; i < len(spans); {
		best := spans[i].seconds
		clusterEnd := spans[i].endOrFarFuture()
		j := i + 1
		// Strict overlap only: a session starting at the exact tick another
		// ended is a sequential handoff (the sampler closes vanished sessions
		// and records new ones in the same tick), so touching spans sum.
		for j < len(spans) && spans[j].start.Before(clusterEnd) {
			if spans[j].seconds > best {
				best = spans[j].seconds
			}
			if end := spans[j].endOrFarFuture(); end.After(clusterEnd) {
				clusterEnd = end
			}
			j++
		}
		total += best
		i = j
	}
	return total
}

// applyTo stamps the merged watch onto row. An active session wins over ended
// ones: a sitting still being sampled somewhere is in progress, full stop.
func (a watchAgg) applyTo(row *analytics.ActivityRow) {
	seconds := a.totalSeconds()
	row.DurationSeconds = &seconds

	var furthestTick, runtimeTicks int64
	var endedAt *time.Time
	active := false
	for _, span := range a.spans {
		active = active || span.active
		if span.furthestTick > furthestTick {
			furthestTick = span.furthestTick
		}
		if runtimeTicks == 0 {
			runtimeTicks = span.runtimeTicks
		}
		if span.endedAt != nil && (endedAt == nil || span.endedAt.After(*endedAt)) {
			ended := *span.endedAt
			endedAt = &ended
		}
	}
	if active {
		row.Status = analytics.WatchInProgress
		row.EndedAt = nil
	} else {
		row.Status = analytics.WatchEnded
		row.EndedAt = endedAt
	}
	if runtimeTicks > 0 {
		runtime := jellyfin.TicksToSeconds(runtimeTicks)
		row.RuntimeSeconds = &runtime
	}
	if furthestTick > 0 {
		furthest := jellyfin.TicksToSeconds(furthestTick)
		row.FurthestPositionSeconds = &furthest
	}
}

// mergeWatchRows turns activity starts and live sessions into one row per
// watch. A live session joins the closest start by the same user for the same
// item inside the dedupe window instead of becoming its own row; unmatched
// live sessions stand alone. Restarts collapse onto the start that opened the
// play, along with their live sessions. Starts with no live session stay
// historical: status unknown, no duration, nothing inferred.
func mergeWatchRows(starts, live []analytics.Play) []analytics.ActivityRow {
	roots := playRoots(starts)
	matched := make([]*watchAgg, len(starts))
	unmatched := make([]analytics.Play, 0, len(live))
	for _, candidate := range live {
		best := -1
		var bestDelta time.Duration
		for i, start := range starts {
			if start.UserID == "" || start.UserID != candidate.UserID || start.ItemID != candidate.ItemID {
				continue
			}
			delta := start.StartAt.Sub(candidate.StartAt)
			if delta < 0 {
				delta = -delta
			}
			if delta > PlayDedupeWindow || (best >= 0 && delta >= bestDelta) {
				continue
			}
			best, bestDelta = i, delta
		}
		if best < 0 {
			unmatched = append(unmatched, candidate)
			continue
		}
		best = roots[best]
		if matched[best] == nil {
			agg := watchAgg{}
			matched[best] = &agg
		}
		matched[best].add(candidate)
	}

	rows := make([]analytics.ActivityRow, 0, len(starts)+len(unmatched))
	for i, start := range starts {
		if roots[i] != i {
			continue
		}
		row := playToActivityRow(start)
		if matched[i] != nil {
			matched[i].applyTo(&row)
		}
		rows = append(rows, row)
	}
	for _, play := range unmatched {
		row := playToActivityRow(play)
		agg := watchAgg{}
		agg.add(play)
		agg.applyTo(&row)
		rows = append(rows, row)
	}
	return rows
}

func sortPlaysDesc(plays []analytics.Play) {
	sort.SliceStable(plays, func(i, j int) bool {
		if !plays[i].StartAt.Equal(plays[j].StartAt) {
			return plays[i].StartAt.After(plays[j].StartAt)
		}
		return plays[i].ID > plays[j].ID
	})
}

func sortRowsDesc(rows []analytics.ActivityRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		if !rows[i].OccurredAt.Equal(rows[j].OccurredAt) {
			return rows[i].OccurredAt.After(rows[j].OccurredAt)
		}
		return rows[i].ID > rows[j].ID
	})
}

func head[T any](values []T, limit int) []T {
	if limit <= 0 || len(values) <= limit {
		return values
	}
	return values[:limit]
}
