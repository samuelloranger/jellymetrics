package analytics

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestLiveReadsOnlyRecentlySampledSessions pins the live view: the stale cutoff
// is offset from the service clock, play methods are normalized for the API,
// and the payload is never nil-filled.
func TestLiveReadsOnlyRecentlySampledSessions(t *testing.T) {
	now := time.Date(2026, 12, 6, 21, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.live = []LiveSession{
		{SessionKey: "a", ItemName: "Movie", PlayMethod: "directplay"},
		{SessionKey: "b", ItemName: "Episode", PlayMethod: "weird"},
	}

	view, err := newTestService(store, now).Live(context.Background())
	if err != nil {
		t.Fatalf("Live: %v", err)
	}
	if !store.liveCutoff.Equal(now.Add(-LiveStaleAfter)) {
		t.Fatalf("stale cutoff = %v, want %v", store.liveCutoff, now.Add(-LiveStaleAfter))
	}
	if !view.GeneratedAt.Equal(now) {
		t.Fatalf("generated at = %v", view.GeneratedAt)
	}
	if len(view.Sessions) != 2 {
		t.Fatalf("sessions = %#v", view.Sessions)
	}
	if view.Sessions[0].PlayMethod != PlayMethodDirectPlay || view.Sessions[1].PlayMethod != PlayMethodUnknown {
		t.Fatalf("methods = %q, %q", view.Sessions[0].PlayMethod, view.Sessions[1].PlayMethod)
	}
}

func TestLiveReturnsAnEmptyListInsteadOfNil(t *testing.T) {
	now := time.Date(2026, 12, 6, 21, 0, 0, 0, time.UTC)
	view, err := newTestService(newServiceTestStore(now), now).Live(context.Background())
	if err != nil {
		t.Fatalf("Live: %v", err)
	}
	if view.Sessions == nil || len(view.Sessions) != 0 {
		t.Fatalf("sessions = %#v, want an empty slice", view.Sessions)
	}
}

func TestLivePropagatesStoreErrors(t *testing.T) {
	now := time.Date(2026, 12, 6, 21, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.err = errors.New("database is locked")
	if _, err := newTestService(store, now).Live(context.Background()); err == nil {
		t.Fatal("Live succeeded with a failing store")
	}
}
