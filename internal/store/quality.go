package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// QualityExclusions lists the ignored titles, newest first.
func (s *Store) QualityExclusions(ctx context.Context) ([]analytics.QualityExclusion, error) {
	rows, err := s.read.QueryContext(ctx, `
		SELECT kind, target_id, label
		FROM quality_exclusions
		ORDER BY created_at DESC, label ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list quality exclusions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []analytics.QualityExclusion{}
	for rows.Next() {
		var exclusion analytics.QualityExclusion
		if err := rows.Scan(&exclusion.Kind, &exclusion.TargetID, &exclusion.Label); err != nil {
			return nil, fmt.Errorf("store: scan quality exclusion: %w", err)
		}
		out = append(out, exclusion)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read quality exclusions: %w", err)
	}
	return out, nil
}

// ExcludeQualityItem ignores a title on the review shortlist. An episode
// excluded this way ignores its whole show, because the finding is about the
// source, not one file; a movie ignores itself. The label is kept so the
// ignored list stays readable if the catalog row later changes.
func (s *Store) ExcludeQualityItem(ctx context.Context, itemID string) (analytics.QualityExclusion, error) {
	var (
		name       string
		itemType   string
		seriesID   string
		seriesName string
	)
	err := s.read.QueryRowContext(ctx, `
		SELECT COALESCE(m.name, ''), COALESCE(m.type, ''), COALESCE(m.series_id, ''), COALESCE(series.name, '')
		FROM media_items m
		LEFT JOIN media_items series ON series.id = m.series_id
		WHERE m.id = ?`, itemID).Scan(&name, &itemType, &seriesID, &seriesName)
	if errors.Is(err, sql.ErrNoRows) {
		return analytics.QualityExclusion{}, ports.ErrNotFound
	}
	if err != nil {
		return analytics.QualityExclusion{}, fmt.Errorf("store: read item %q for exclusion: %w", itemID, err)
	}

	exclusion := analytics.QualityExclusion{Kind: analytics.QualityExclusionItem, TargetID: itemID, Label: name}
	if itemType == "Episode" && seriesID != "" {
		label := seriesName
		if label == "" {
			label = name
		}
		exclusion = analytics.QualityExclusion{
			Kind:     analytics.QualityExclusionSeries,
			TargetID: seriesID,
			Label:    label,
		}
	}

	// Ignoring twice is a no-op, not an error: the button may be pressed on a
	// list the client has already refreshed.
	if _, err := s.write.ExecContext(ctx, `
		INSERT INTO quality_exclusions (kind, target_id, label, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (kind, target_id) DO NOTHING`,
		exclusion.Kind, exclusion.TargetID, exclusion.Label,
		formatTime(time.Now().UTC())); err != nil {
		return analytics.QualityExclusion{}, fmt.Errorf("store: insert quality exclusion: %w", err)
	}
	return exclusion, nil
}

// RemoveQualityExclusion restores the full shortlist for one ignored title.
// Removing an exclusion that is already gone is a no-op so a stale client cannot
// get stuck on an error.
func (s *Store) RemoveQualityExclusion(ctx context.Context, kind, targetID string) error {
	if _, err := s.write.ExecContext(ctx,
		`DELETE FROM quality_exclusions WHERE kind = ? AND target_id = ?`, kind, targetID); err != nil {
		return fmt.Errorf("store: delete quality exclusion: %w", err)
	}
	return nil
}
