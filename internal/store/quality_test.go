package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/quality"
)

// seedQualityLibrary writes two movies, one show and one of its episodes, each
// with an SD-width finding.
func seedQualityLibrary(t *testing.T, s *Store) time.Time {
	t.Helper()
	ctx := context.Background()
	base := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	season, episode := 1, 2
	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{
		{ID: "movie-keep", Type: "Movie", Name: "Keep Me"},
		{ID: "movie-drop", Type: "Movie", Name: "Drop Me"},
		{ID: "series-1", Type: "Series", Name: "The Show"},
		{ID: "ep-1", Type: "Episode", Name: "The Episode", SeriesID: "series-1",
			SeasonNumber: &season, EpisodeNumber: &episode},
	}, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}
	findings := make([]quality.Finding, 0, 3)
	for _, item := range []struct{ id, name, itemType, seriesName string }{
		{"movie-keep", "Keep Me", "Movie", ""},
		{"movie-drop", "Drop Me", "Movie", ""},
		{"ep-1", "The Episode", "Episode", "The Show"},
	} {
		findings = append(findings, quality.Finding{
			ID: item.id + ":sd-width:v1", ItemID: item.id, ItemName: item.name,
			ItemType: item.itemType, SeriesName: item.seriesName,
			RuleID: "sd-width", RuleVersion: "v1", Confidence: "high", Score: 90,
			Reason: "Video width is 720px or lower.",
		})
	}
	if err := s.ReplaceQualityFindings(ctx, findings, "v1", base); err != nil {
		t.Fatalf("ReplaceQualityFindings: %v", err)
	}
	return base
}

// TestQualityExclusionsDropFindingsWithoutDeletingThem is the promise of the
// ignore button: the shortlist and its count shrink, but a restore brings the
// same findings back. An episode ignores its whole show, so other episodes of
// that show are covered too.
func TestQualityExclusionsDropFindingsWithoutDeletingThem(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	seedQualityLibrary(t, s)

	if count, err := s.CountQualityFindings(ctx); err != nil || count != 3 {
		t.Fatalf("count before = %d, %v", count, err)
	}

	exclusion, err := s.ExcludeQualityItem(ctx, "ep-1")
	if err != nil {
		t.Fatalf("ExcludeQualityItem episode: %v", err)
	}
	if exclusion.Kind != analytics.QualityExclusionSeries || exclusion.TargetID != "series-1" ||
		exclusion.Label != "The Show" {
		t.Fatalf("episode exclusion = %#v, want the show", exclusion)
	}

	movie, err := s.ExcludeQualityItem(ctx, "movie-drop")
	if err != nil {
		t.Fatalf("ExcludeQualityItem movie: %v", err)
	}
	if movie.Kind != analytics.QualityExclusionItem || movie.TargetID != "movie-drop" ||
		movie.Label != "Drop Me" {
		t.Fatalf("movie exclusion = %#v", movie)
	}

	if count, err := s.CountQualityFindings(ctx); err != nil || count != 1 {
		t.Fatalf("count after = %d, %v; want only the kept movie", count, err)
	}
	findings, err := s.QualityFindings(ctx)
	if err != nil {
		t.Fatalf("QualityFindings: %v", err)
	}
	if len(findings) != 1 || findings[0].ItemID != "movie-keep" {
		t.Fatalf("findings = %#v", findings)
	}

	listed, err := s.QualityExclusions(ctx)
	if err != nil {
		t.Fatalf("QualityExclusions: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("exclusions = %#v", listed)
	}

	if err := s.RemoveQualityExclusion(ctx, analytics.QualityExclusionSeries, "series-1"); err != nil {
		t.Fatalf("RemoveQualityExclusion: %v", err)
	}
	if count, err := s.CountQualityFindings(ctx); err != nil || count != 2 {
		t.Fatalf("count after restore = %d, %v", count, err)
	}
}

// TestExcludeQualityItemIsIdempotent keeps a double press from erroring and from
// duplicating the ignored list.
func TestExcludeQualityItemIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	seedQualityLibrary(t, s)

	if _, err := s.ExcludeQualityItem(ctx, "movie-drop"); err != nil {
		t.Fatalf("first exclude: %v", err)
	}
	if _, err := s.ExcludeQualityItem(ctx, "movie-drop"); err != nil {
		t.Fatalf("second exclude: %v", err)
	}
	listed, err := s.QualityExclusions(ctx)
	if err != nil {
		t.Fatalf("QualityExclusions: %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("exclusions = %#v, want one row", listed)
	}

	if err := s.RemoveQualityExclusion(ctx, analytics.QualityExclusionItem, "movie-drop"); err != nil {
		t.Fatalf("first restore: %v", err)
	}
	if err := s.RemoveQualityExclusion(ctx, analytics.QualityExclusionItem, "movie-drop"); err != nil {
		t.Fatalf("second restore: %v", err)
	}
}

// TestExcludeQualityItemRejectsUnknownItem stops the endpoint from ignoring an
// id nobody can read back.
func TestExcludeQualityItemRejectsUnknownItem(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	seedQualityLibrary(t, s)

	if _, err := s.ExcludeQualityItem(ctx, "gone"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("error = %v, want ports.ErrNotFound", err)
	}
}

// TestExcludeMovieDoesNotHideItsSiblings keeps the unit of exclusion honest: an
// episode ignores its show, never the whole library.
func TestExcludeMovieDoesNotHideItsSiblings(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	seedQualityLibrary(t, s)

	if _, err := s.ExcludeQualityItem(ctx, "movie-drop"); err != nil {
		t.Fatalf("ExcludeQualityItem: %v", err)
	}
	findings, err := s.QualityFindings(ctx)
	if err != nil {
		t.Fatalf("QualityFindings: %v", err)
	}
	found := map[string]bool{}
	for _, finding := range findings {
		found[finding.ItemID] = true
	}
	if !found["movie-keep"] || !found["ep-1"] {
		t.Fatalf("findings = %#v, want the other movie and the episode", findings)
	}
}
