package store

import (
	"context"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// TestLiveSessionsListsOnlyRecentlySampledOpenSessions pins what "watching now"
// may claim: a session the sampler saw inside the stale window and never
// closed. Closed rows, stale rows and paused players are all distinguished, and
// an episode carries enough of its show to render a row.
func TestLiveSessionsListsOnlyRecentlySampledOpenSessions(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)

	mustUpsertUser(t, s, "user-1", "Alice")
	season, episode := 2, 4
	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{
		{ID: "series-1", Type: "Series", Name: "Show A"},
		{ID: "ep-1", Type: "Episode", Name: "Episode 4", SeriesID: "series-1",
			SeasonNumber: &season, EpisodeNumber: &episode, RuntimeTicks: 24 * 60 * 10_000_000},
		{ID: "movie-1", Type: "Movie", Name: "Movie B"},
	}, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}

	// Running episode, sampled at base+40s.
	if err := s.SaveObservedSample(ctx, ports.ObservedSample{
		SessionKey: "running", UserID: "user-1", ItemID: "ep-1", SampleAt: base.Add(40 * time.Second),
		PositionTicks: 600 * 10_000_000, ObservedSeconds: 40,
		PlayMethod: "Transcode", DeviceName: "Télé du salon", ClientName: "Jellyfin Web", Active: true,
	}); err != nil {
		t.Fatalf("SaveObservedSample running: %v", err)
	}
	// Paused movie, still open and still sampled.
	if err := s.SaveObservedSample(ctx, ports.ObservedSample{
		SessionKey: "paused", UserID: "user-1", ItemID: "movie-1", SampleAt: base.Add(30 * time.Second),
		PositionTicks: 60 * 10_000_000, ObservedSeconds: 30,
		PlayMethod: "DirectPlay", DeviceName: "iPad", Active: true, Paused: true,
	}); err != nil {
		t.Fatalf("SaveObservedSample paused: %v", err)
	}
	// Closed session: the sampler saw it vanish.
	if err := s.SaveObservedSample(ctx, ports.ObservedSample{
		SessionKey: "closed", UserID: "user-1", ItemID: "movie-1", SampleAt: base.Add(20 * time.Second),
		ObservedSeconds: 20, Active: true,
	}); err != nil {
		t.Fatalf("SaveObservedSample closed: %v", err)
	}
	if err := s.SaveObservedSample(ctx, ports.ObservedSample{
		SessionKey: "closed", UserID: "user-1", ItemID: "movie-1", SampleAt: base.Add(50 * time.Second),
		ObservedSeconds: 20, Active: false,
	}); err != nil {
		t.Fatalf("SaveObservedSample closing: %v", err)
	}
	// Stale session: last sample is older than the window.
	if err := s.SaveObservedSample(ctx, ports.ObservedSample{
		SessionKey: "stale", UserID: "user-1", ItemID: "movie-1", SampleAt: base,
		ObservedSeconds: 10, Active: true,
	}); err != nil {
		t.Fatalf("SaveObservedSample stale: %v", err)
	}

	sessions, err := s.LiveSessions(ctx, base.Add(10*time.Second))
	if err != nil {
		t.Fatalf("LiveSessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions = %#v, want the running and paused rows", sessions)
	}
	if sessions[0].SessionKey != "paused" || sessions[1].SessionKey != "running" {
		t.Fatalf("order = %q, %q; want oldest start first", sessions[0].SessionKey, sessions[1].SessionKey)
	}

	paused := sessions[0]
	if !paused.Paused || paused.ItemName != "Movie B" || paused.ItemType != "Movie" || paused.SeriesID != "" {
		t.Fatalf("paused row = %#v", paused)
	}

	running := sessions[1]
	if running.Paused {
		t.Fatalf("running row reported paused: %#v", running)
	}
	if running.UserName != "Alice" || running.ItemName != "Episode 4" ||
		running.SeriesName != "Show A" || running.SeriesID != "series-1" {
		t.Fatalf("running row names = %#v", running)
	}
	if running.SeasonNumber == nil || *running.SeasonNumber != season ||
		running.EpisodeNumber == nil || *running.EpisodeNumber != episode {
		t.Fatalf("running row episode = %#v", running)
	}
	if running.RuntimeTicks != 24*60*10_000_000 || running.PositionTicks != 600*10_000_000 {
		t.Fatalf("running row progress = %d/%d", running.PositionTicks, running.RuntimeTicks)
	}
	if running.PlayMethod != "Transcode" || running.DeviceName != "Télé du salon" || running.ClientName != "Jellyfin Web" {
		t.Fatalf("running row playback = %#v", running)
	}
	if running.ObservedSeconds != 40 {
		t.Fatalf("observed seconds = %d", running.ObservedSeconds)
	}
}

// TestLiveSessionsToleratesUncataloguedItems keeps the panel honest when the
// item row is missing: the id and user still come through, with empty names the
// API can fall back on.
func TestLiveSessionsToleratesUncataloguedItems(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)

	if err := s.SaveObservedSample(ctx, ports.ObservedSample{
		SessionKey: "unknown", UserID: "user-9", ItemID: "item-9", SampleAt: base,
		ObservedSeconds: 0, Active: true,
	}); err != nil {
		t.Fatalf("SaveObservedSample: %v", err)
	}

	sessions, err := s.LiveSessions(ctx, base.Add(-time.Minute))
	if err != nil {
		t.Fatalf("LiveSessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("sessions = %#v", sessions)
	}
	if sessions[0].SessionKey != "unknown" || sessions[0].ItemID != "item-9" ||
		sessions[0].ItemName != "" || sessions[0].UserName != "" {
		t.Fatalf("row = %#v", sessions[0])
	}
	if sessions[0].SeasonNumber != nil || sessions[0].EpisodeNumber != nil {
		t.Fatalf("uncatalogued episode numbers = %#v", sessions[0])
	}
}
