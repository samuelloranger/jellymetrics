package analytics

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

func TestQualityPageCarriesExclusions(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.exclusions = []QualityExclusion{{Kind: QualityExclusionSeries, TargetID: "series-1", Label: "Show A"}}

	page, err := newTestService(store, now).Quality(context.Background(), "")
	if err != nil {
		t.Fatalf("Quality: %v", err)
	}
	if len(page.Exclusions) != 1 || page.Exclusions[0].TargetID != "series-1" {
		t.Fatalf("exclusions = %#v", page.Exclusions)
	}
}

func TestExcludeQualityItemReturnsTheStoredExclusion(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	stored := QualityExclusion{Kind: QualityExclusionSeries, TargetID: "series-1", Label: "Show A"}
	store.excluded = &stored

	exclusion, err := newTestService(store, now).ExcludeQualityItem(context.Background(), "ep-1")
	if err != nil {
		t.Fatalf("ExcludeQualityItem: %v", err)
	}
	if exclusion != stored {
		t.Fatalf("exclusion = %#v", exclusion)
	}
}

func TestExcludeQualityItemPropagatesNotFound(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	if _, err := newTestService(newServiceTestStore(now), now).
		ExcludeQualityItem(context.Background(), "gone"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("error = %v, want ports.ErrNotFound", err)
	}
}

func TestRemoveQualityExclusionValidatesKind(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	service := newTestService(store, now)

	if err := service.RemoveQualityExclusion(context.Background(), "collection", "x"); !errors.Is(err, ErrInvalidExclusionKind) {
		t.Fatalf("error = %v, want ErrInvalidExclusionKind", err)
	}
	if store.removedID != "" {
		t.Fatalf("store was called for an invalid kind: %q", store.removedID)
	}

	if err := service.RemoveQualityExclusion(context.Background(), QualityExclusionItem, "movie-1"); err != nil {
		t.Fatalf("RemoveQualityExclusion: %v", err)
	}
	if store.removedKind != QualityExclusionItem || store.removedID != "movie-1" {
		t.Fatalf("removed = %q %q", store.removedKind, store.removedID)
	}
}
