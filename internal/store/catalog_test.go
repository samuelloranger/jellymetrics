package store

import (
	"context"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// TestEnsureMediaItemRecordsUnknownItemsWithoutOverwritingCatalog covers the
// live-session path: a play of an item the daily sync has not seen still gets a
// name, type and show, while a synced row keeps its richer catalog data.
func TestEnsureMediaItemRecordsUnknownItemsWithoutOverwritingCatalog(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 23, 0, 0, 0, time.UTC)

	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{
		{ID: "movie-1", Type: "Movie", Name: "Catalog Name", Path: "/movies/movie.mkv"},
	}, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}

	if err := s.EnsureMediaItem(ctx, ports.MediaItemStub{
		ID: "movie-1", Name: "Session Name", Type: "Movie", SeenAt: base.Add(time.Hour),
	}); err != nil {
		t.Fatalf("EnsureMediaItem existing: %v", err)
	}
	if err := s.EnsureMediaItem(ctx, ports.MediaItemStub{
		ID: "ep-1", Name: "Episode 1", Type: "Episode",
		SeriesID: "series-1", SeriesName: "Show A", SeenAt: base.Add(time.Hour),
	}); err != nil {
		t.Fatalf("EnsureMediaItem new: %v", err)
	}

	var name, itemType, seriesName string
	if err := s.read.QueryRowContext(ctx, `
		SELECT m.name, m.type, COALESCE(s.name, '')
		FROM media_items m LEFT JOIN media_items s ON s.id = m.series_id
		WHERE m.id = 'movie-1'`).Scan(&name, &itemType, &seriesName); err != nil {
		t.Fatalf("read movie: %v", err)
	}
	if name != "Catalog Name" || itemType != "Movie" {
		t.Fatalf("movie row = %q/%q, want the catalog name", name, itemType)
	}

	if err := s.read.QueryRowContext(ctx, `
		SELECT m.name, m.type, COALESCE(s.name, '')
		FROM media_items m LEFT JOIN media_items s ON s.id = m.series_id
		WHERE m.id = 'ep-1'`).Scan(&name, &itemType, &seriesName); err != nil {
		t.Fatalf("read episode: %v", err)
	}
	if name != "Episode 1" || itemType != "Episode" || seriesName != "Show A" {
		t.Fatalf("episode row = %q/%q/%q", name, itemType, seriesName)
	}
}
