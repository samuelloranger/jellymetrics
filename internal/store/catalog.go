package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/quality"
)

// CatalogItem is one Jellyfin catalog row ready for persistence. Zero numbers
// mean unknown and are stored as NULL so metadata coverage can tell "unknown"
// from "zero".
type CatalogItem struct {
	ID            string
	LibraryID     string
	Type          string
	Name          string
	SeriesID      string
	SeasonNumber  *int
	EpisodeNumber *int
	RuntimeTicks  int64
	Container     string
	VideoCodec    string
	Width         int64
	Height        int64
	VideoBitrate  int64
	AudioCodecs   []string
	SizeBytes     int64
	Path          string
	DateCreated   string
	Genres        []string
}

// UpsertCatalogItems writes one catalog page in a single transaction. Rows are
// keyed by Jellyfin item id; first_seen_at survives, last_seen_at advances.
// Stale items are deliberately kept so historical activity keeps its display
// names after an item leaves the server.
func (s *Store) UpsertCatalogItems(ctx context.Context, items []CatalogItem, seenAt time.Time) (int, error) {
	if len(items) == 0 {
		return 0, nil
	}
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: begin catalog upsert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	upsert, err := tx.PrepareContext(ctx, `
		INSERT INTO media_items
			(id, library_id, type, name, series_id, season_number, episode_number,
			 runtime_ticks, container, video_codec, width, height, video_bitrate,
			 audio_codecs_json, size_bytes, path, date_created, first_seen_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			library_id = excluded.library_id,
			type = excluded.type,
			name = excluded.name,
			series_id = excluded.series_id,
			season_number = excluded.season_number,
			episode_number = excluded.episode_number,
			runtime_ticks = excluded.runtime_ticks,
			container = excluded.container,
			video_codec = excluded.video_codec,
			width = excluded.width,
			height = excluded.height,
			video_bitrate = excluded.video_bitrate,
			audio_codecs_json = excluded.audio_codecs_json,
			size_bytes = excluded.size_bytes,
			path = excluded.path,
			date_created = excluded.date_created,
			last_seen_at = excluded.last_seen_at`)
	if err != nil {
		return 0, fmt.Errorf("store: prepare catalog upsert: %w", err)
	}
	defer func() { _ = upsert.Close() }()

	deleteGenres, err := tx.PrepareContext(ctx, `DELETE FROM media_item_genres WHERE item_id = ?`)
	if err != nil {
		return 0, fmt.Errorf("store: prepare genre clear: %w", err)
	}
	defer func() { _ = deleteGenres.Close() }()

	insertGenre, err := tx.PrepareContext(ctx, `
		INSERT INTO media_item_genres (item_id, genre) VALUES (?, ?)
		ON CONFLICT (item_id, genre) DO NOTHING`)
	if err != nil {
		return 0, fmt.Errorf("store: prepare genre insert: %w", err)
	}
	defer func() { _ = insertGenre.Close() }()

	stamp := formatTime(seenAt)
	written := 0
	for _, item := range items {
		if item.ID == "" || item.Type == "" || item.Name == "" {
			continue
		}
		audio, err := json.Marshal(nonNilStrings(item.AudioCodecs))
		if err != nil {
			return 0, fmt.Errorf("store: encode audio codecs for %q: %w", item.ID, err)
		}
		if _, err := upsert.ExecContext(ctx,
			item.ID,
			nullString(item.LibraryID),
			item.Type,
			item.Name,
			nullString(item.SeriesID),
			nullableInt(item.SeasonNumber),
			nullableInt(item.EpisodeNumber),
			nullableInt64(item.RuntimeTicks),
			nullString(item.Container),
			nullString(item.VideoCodec),
			nullableInt64(item.Width),
			nullableInt64(item.Height),
			nullableInt64(item.VideoBitrate),
			string(audio),
			nullableInt64(item.SizeBytes),
			nullString(item.Path),
			nullString(item.DateCreated),
			stamp,
			stamp,
		); err != nil {
			return 0, fmt.Errorf("store: upsert media item %q: %w", item.ID, err)
		}
		if _, err := deleteGenres.ExecContext(ctx, item.ID); err != nil {
			return 0, fmt.Errorf("store: clear genres for %q: %w", item.ID, err)
		}
		for _, genre := range item.Genres {
			if genre == "" {
				continue
			}
			if _, err := insertGenre.ExecContext(ctx, item.ID, genre); err != nil {
				return 0, fmt.Errorf("store: insert genre for %q: %w", item.ID, err)
			}
		}
		written++
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit catalog upsert: %w", err)
	}
	return written, nil
}

// ReplaceQualityFindings swaps the whole read-only shortlist for a freshly
// computed one and persists the rule version that produced it. Replacing all
// findings is correct because catalog sync is the only writer and rules are
// global: a fact change can add, move, or remove a finding.
func (s *Store) ReplaceQualityFindings(ctx context.Context, findings []quality.Finding, ruleVersion string, updatedAt time.Time) error {
	if ruleVersion == "" {
		return errors.New("store: quality rule version is required")
	}
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin quality replace: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM quality_findings`); err != nil {
		return fmt.Errorf("store: clear quality findings: %w", err)
	}
	insert, err := tx.PrepareContext(ctx, `
		INSERT INTO quality_findings
			(id, item_id, rule_id, rule_version, confidence, score, reason, facts_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("store: prepare quality insert: %w", err)
	}
	defer func() { _ = insert.Close() }()

	stamp := formatTime(updatedAt)
	for _, finding := range findings {
		if finding.ID == "" || finding.ItemID == "" || finding.RuleID == "" {
			return fmt.Errorf("store: quality finding is incomplete: %+v", finding)
		}
		facts, err := json.Marshal(finding.Facts)
		if err != nil {
			return fmt.Errorf("store: encode quality facts for %q: %w", finding.ID, err)
		}
		if _, err := insert.ExecContext(ctx,
			finding.ID, finding.ItemID, finding.RuleID, finding.RuleVersion,
			finding.Confidence, finding.Score, finding.Reason, string(facts), stamp,
		); err != nil {
			return fmt.Errorf("store: insert quality finding %q: %w", finding.ID, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO app_settings (key, value) VALUES ('quality_rules_version', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, ruleVersion); err != nil {
		return fmt.Errorf("store: save quality rule version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit quality replace: %w", err)
	}
	return nil
}

// QualityRuleVersion reads the rule version recorded by the last recompute.
func (s *Store) QualityRuleVersion(ctx context.Context) (string, error) {
	return s.GetSetting(ctx, "quality_rules_version")
}

func nullableInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableInt64(value int64) any {
	if value <= 0 {
		return nil
	}
	return value
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// EnsureMediaItem records the item a live session is playing so a play of an
// item the daily catalog sync has not seen yet still renders its real name,
// type and show. Existing rows are left untouched: the catalog owns them and
// carries far more detail than one session snapshot.
func (s *Store) EnsureMediaItem(ctx context.Context, item ports.MediaItemStub) error {
	if item.ID == "" || item.Name == "" {
		return nil
	}
	if item.SeenAt.IsZero() {
		item.SeenAt = time.Now().UTC()
	}
	now := formatTime(item.SeenAt)
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin media stub: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if item.SeriesID != "" && item.SeriesName != "" {
		// The parent show usually arrives in the same session payload, so a
		// stub series row lets the activity row print the show name before the
		// next catalog sync fills in the rest.
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO media_items (id, type, name, first_seen_at, last_seen_at)
			VALUES (?, 'Series', ?, ?, ?)
			ON CONFLICT (id) DO NOTHING`,
			item.SeriesID, item.SeriesName, now, now); err != nil {
			return fmt.Errorf("store: insert series stub: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO media_items (id, type, name, series_id, first_seen_at, last_seen_at)
		VALUES (?, ?, ?, NULLIF(?, ''), ?, ?)
		ON CONFLICT (id) DO NOTHING`,
		item.ID, item.Type, item.Name, item.SeriesID, now, now); err != nil {
		return fmt.Errorf("store: insert media stub: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit media stub: %w", err)
	}
	return nil
}
