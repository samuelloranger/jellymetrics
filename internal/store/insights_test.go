package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
	"github.com/samuelloranger/jellymetrics/internal/ports"
)

func TestGenrePlaysInRangeCountsEachGenreAndDedupes(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	mustUpsertUser(t, s, "user-1", "Alice")
	mustUpsertUser(t, s, "user-2", "Bob")
	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{
		{ID: "item-1", Type: "Movie", Name: "Multi", Genres: []string{"Drama", "Comedy"}},
		{ID: "item-2", Type: "Movie", Name: "Single", Genres: []string{"Drama"}},
		{ID: "item-3", Type: "Movie", Name: "No genre"},
	}, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}
	if _, err := s.InsertActivityEntries(ctx, []ports.ActivityEntry{
		{SourceKey: "a1", Type: "playback.start", UserID: "user-1", ItemID: "item-1", OccurredAt: base},
		{SourceKey: "a2", Type: "playback.start", UserID: "user-1", ItemID: "item-2", OccurredAt: base.Add(10 * time.Minute)},
		{SourceKey: "a3", Type: "playback.start", UserID: "user-1", ItemID: "item-1", OccurredAt: base.Add(20 * time.Minute)},
		{SourceKey: "a4", Type: "playback.start", UserID: "user-2", ItemID: "item-2", OccurredAt: base.Add(30 * time.Minute)},
		{SourceKey: "a5", Type: "playback.start", UserID: "user-1", ItemID: "item-3", OccurredAt: base.Add(40 * time.Minute)},
	}); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}
	// One minute after a1: the same play observed live, never counted twice.
	if err := s.SaveObservedSample(ctx, ports.ObservedSample{
		SessionKey: "live-dup", UserID: "user-1", ItemID: "item-1",
		SampleAt: base.Add(time.Minute), ObservedSeconds: 60, Active: true,
	}); err != nil {
		t.Fatalf("SaveObservedSample: %v", err)
	}

	from, to := base.Add(-time.Hour), base.Add(time.Hour)
	counts, err := s.GenrePlaysInRange(ctx, from, to, "")
	if err != nil {
		t.Fatalf("GenrePlaysInRange: %v", err)
	}
	if counts.TotalPlays != 5 {
		t.Fatalf("total plays = %d, want 5 (the live duplicate is one play)", counts.TotalPlays)
	}
	want := []analytics.GenrePlays{
		{Genre: "Drama", Plays: 4},
		{Genre: "Comedy", Plays: 2},
	}
	if len(counts.Genres) != len(want) {
		t.Fatalf("genres = %#v, want %#v", counts.Genres, want)
	}
	for i := range want {
		if counts.Genres[i] != want[i] {
			t.Fatalf("genres = %#v, want %#v", counts.Genres, want)
		}
	}

	filtered, err := s.GenrePlaysInRange(ctx, from, to, "user-2")
	if err != nil {
		t.Fatalf("GenrePlaysInRange(user-2): %v", err)
	}
	if filtered.TotalPlays != 1 || len(filtered.Genres) != 1 ||
		filtered.Genres[0].Genre != "Drama" || filtered.Genres[0].Plays != 1 {
		t.Fatalf("user-2 genres = %#v", filtered)
	}

	empty, err := s.GenrePlaysInRange(ctx, to, to.Add(time.Hour), "")
	if err != nil {
		t.Fatalf("GenrePlaysInRange(empty): %v", err)
	}
	if empty.Genres == nil || len(empty.Genres) != 0 || empty.TotalPlays != 0 {
		t.Fatalf("empty genres = %#v", empty)
	}
}

func TestSessionStatsInRangeSplitsWatchTimeAndFallsBackToSampleMethod(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	mustUpsertUser(t, s, "user-1", "Alice")

	sample := func(key string, at time.Time, observed int64, method, device, client string) {
		t.Helper()
		if err := s.SaveObservedSample(ctx, ports.ObservedSample{
			SessionKey: key, UserID: "user-1", ItemID: "item-1",
			SampleAt: at, ObservedSeconds: observed, PlayMethod: method,
			DeviceName: device, ClientName: client, Active: true,
		}); err != nil {
			t.Fatalf("SaveObservedSample(%s, %v): %v", key, at, err)
		}
	}

	// The second sample clears the session's play method, but the first
	// sample already recorded Transcode, so the session keeps it.
	sample("s-transcode", base, 30, "Transcode", "TV", "Jellyfin")
	sample("s-transcode", base.Add(30*time.Second), 60, "", "TV", "Jellyfin")
	sample("s-direct", base.Add(time.Minute), 20, "DirectPlay", "Phone", "Jellyfin Web")
	sample("s-direct", base.Add(90*time.Second), 50, "DirectPlay", "Phone", "Jellyfin Web")
	// Outside the range: its credited seconds must not leak in.
	sample("s-direct", base.Add(2*time.Hour), 90, "DirectPlay", "Phone", "Jellyfin Web")

	from, to := base.Add(-time.Minute), base.Add(time.Hour)
	stats, err := s.SessionStatsInRange(ctx, from, to, "")
	if err != nil {
		t.Fatalf("SessionStatsInRange: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("stats = %#v, want one row per session", stats)
	}
	byKey := map[string]analytics.SessionStat{}
	for _, stat := range stats {
		byKey[stat.SessionKey] = stat
	}
	transcode := byKey["s-transcode"]
	if transcode.PlayMethod != "Transcode" || transcode.ObservedSeconds != 60 {
		t.Fatalf("transcode session = %#v", transcode)
	}
	if transcode.DeviceName != "TV" || transcode.ClientName != "Jellyfin" || transcode.UserName != "Alice" {
		t.Fatalf("transcode metadata = %#v", transcode)
	}
	direct := byKey["s-direct"]
	if direct.PlayMethod != "DirectPlay" || direct.ObservedSeconds != 50 {
		t.Fatalf("direct session = %#v", direct)
	}

	other, err := s.SessionStatsInRange(ctx, from, to, "user-2")
	if err != nil {
		t.Fatalf("SessionStatsInRange(user-2): %v", err)
	}
	if other == nil || len(other) != 0 {
		t.Fatalf("user-2 stats = %#v", other)
	}

	empty, err := s.SessionStatsInRange(ctx, to, to.Add(time.Hour), "")
	if err != nil {
		t.Fatalf("SessionStatsInRange(empty): %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty stats = %#v", empty)
	}
}

func TestSeriesPlaysInRangeGroupsEpisodesAndKeepsTopFive(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	mustUpsertUser(t, s, "user-1", "Alice")
	mustUpsertUser(t, s, "user-2", "Bob")

	items := []CatalogItem{
		{ID: "series-1", Type: "Series", Name: "Show A"},
		{ID: "ep-1", Type: "Episode", Name: "Episode 1", SeriesID: "series-1"},
		{ID: "ep-2", Type: "Episode", Name: "Episode 2", SeriesID: "series-1"},
		{ID: "movie-1", Type: "Movie", Name: "Movie B"},
	}
	for i := 0; i < 4; i++ {
		items = append(items, CatalogItem{
			ID: fmt.Sprintf("movie-%d", i+2), Type: "Movie", Name: fmt.Sprintf("Movie %c", 'C'+i),
		})
	}
	if _, err := s.UpsertCatalogItems(ctx, items, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}

	entries := []ports.ActivityEntry{}
	add := func(key, user, item string, at time.Time) {
		entries = append(entries, ports.ActivityEntry{
			SourceKey: key, Type: "playback.start", UserID: user, ItemID: item, OccurredAt: at,
		})
	}
	add("e1", "user-1", "ep-1", base)
	add("e2", "user-1", "ep-2", base.Add(time.Minute))
	add("e3", "user-1", "ep-1", base.Add(6*time.Minute))
	add("m1", "user-1", "movie-1", base.Add(3*time.Minute))
	add("m2", "user-1", "movie-1", base.Add(7*time.Minute))
	add("x1", "user-2", "movie-1", base.Add(5*time.Minute))
	for i := 0; i < 4; i++ {
		add(fmt.Sprintf("o%d", i), "user-1", fmt.Sprintf("movie-%d", i+2), base.Add(time.Duration(10+i)*time.Minute))
		// Three plays of an item the catalog no longer has: counted in the play
		// total, never ranked as an "Unknown item" show.
		add("g1", "user-1", "gone-1", base.Add(20*time.Minute))
		add("g2", "user-1", "gone-1", base.Add(25*time.Minute))
		add("g3", "user-1", "gone-1", base.Add(30*time.Minute))
	}
	if _, err := s.InsertActivityEntries(ctx, entries); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}

	from, to := base.Add(-time.Hour), base.Add(time.Hour)
	series, err := s.SeriesPlaysInRange(ctx, from, to, "user-1")
	if err != nil {
		t.Fatalf("SeriesPlaysInRange: %v", err)
	}
	want := []analytics.SeriesPlays{
		{Name: "Show A", Plays: 3},
		{Name: "Movie B", Plays: 2},
		{Name: "Movie C", Plays: 1},
		{Name: "Movie D", Plays: 1},
		{Name: "Movie E", Plays: 1},
	}
	if len(series) != len(want) {
		t.Fatalf("series = %#v, want %#v", series, want)
	}
	for i := range want {
		if series[i] != want[i] {
			t.Fatalf("series = %#v, want %#v", series, want)
		}
	}

	empty, err := s.SeriesPlaysInRange(ctx, to, to.Add(time.Hour), "user-1")
	if err != nil {
		t.Fatalf("SeriesPlaysInRange(empty): %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty series = %#v", empty)
	}
}

func TestRecentActivityForUserMergesAndDedupes(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	mustUpsertUser(t, s, "user-1", "Alice")
	mustUpsertUser(t, s, "user-2", "Bob")
	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{
		{ID: "item-1", Type: "Movie", Name: "Movie"},
	}, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}
	if _, err := s.InsertActivityEntries(ctx, []ports.ActivityEntry{
		{SourceKey: "a1", Type: "VideoPlayback", UserID: "user-1", ItemID: "item-1", OccurredAt: base},
		{SourceKey: "a2", Type: "VideoPlayback", UserID: "user-2", ItemID: "item-1", OccurredAt: base.Add(time.Minute)},
	}); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}
	// The live session is the same play as a1 and must not appear twice.
	if err := s.SaveObservedSample(ctx, ports.ObservedSample{
		SessionKey: "live-dup", UserID: "user-1", ItemID: "item-1",
		SampleAt: base.Add(time.Minute), ObservedSeconds: 60, Active: true,
	}); err != nil {
		t.Fatalf("SaveObservedSample: %v", err)
	}

	rows, err := s.RecentActivityForUser(ctx, "user-1", 10)
	if err != nil {
		t.Fatalf("RecentActivityForUser: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != "a1" || rows[0].ItemName != "Movie" {
		t.Fatalf("rows = %#v, want only the activity-log play", rows)
	}

	none, err := s.RecentActivityForUser(ctx, "user-3", 10)
	if err != nil {
		t.Fatalf("RecentActivityForUser(user-3): %v", err)
	}
	if none == nil || len(none) != 0 {
		t.Fatalf("user-3 rows = %#v", none)
	}
}

// TestTitleWatchSecondsInRangeClipsBySampleTime pins the range rule for the
// most-watched leaderboard: seconds are clipped by sample_at, grouped by
// series for episodes, and a session straddling the window contributes only
// its in-window credited seconds.
func TestTitleWatchSecondsInRangeClipsBySampleTime(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	mustUpsertUser(t, s, "user-1", "Alice")

	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{
		{ID: "show-1", Type: "Series", Name: "Show A"},
		{ID: "ep-1", Type: "Episode", Name: "Episode 1", SeriesID: "show-1"},
		{ID: "ep-2", Type: "Episode", Name: "Episode 2", SeriesID: "show-1"},
		{ID: "movie-1", Type: "Movie", Name: "Movie B"},
	}, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}

	sample := func(key, itemID string, at time.Time, observed int64) {
		t.Helper()
		if err := s.SaveObservedSample(ctx, ports.ObservedSample{
			SessionKey: key, UserID: "user-1", ItemID: itemID,
			SampleAt: at, ObservedSeconds: observed, Active: true,
		}); err != nil {
			t.Fatalf("SaveObservedSample(%s, %v): %v", key, at, err)
		}
	}

	// One session straddling the window start: 600s credited before it
	// opens, 60s inside, and a long tail after it closes. Only the 60s
	// inside may count.
	sample("sess-ep1", "ep-1", base.Add(-30*time.Minute), 600)
	sample("sess-ep1", "ep-1", base.Add(10*time.Minute), 660)
	sample("sess-ep1", "ep-1", base.Add(2*time.Hour), 7200)
	// A second episode of the same show inside the window: 120s.
	sample("sess-ep2", "ep-2", base.Add(20*time.Minute), 120)
	// A movie inside the window: 45s.
	sample("sess-movie", "movie-1", base.Add(5*time.Minute), 45)

	seconds, err := s.TitleWatchSecondsInRange(ctx, base, base.Add(time.Hour))
	if err != nil {
		t.Fatalf("TitleWatchSecondsInRange: %v", err)
	}
	if len(seconds) != 2 || seconds["show-1"] != 180 || seconds["movie-1"] != 45 {
		t.Fatalf("seconds = %#v, want show-1:180 (60 clipped + 120) and movie-1:45", seconds)
	}

	empty, err := s.TitleWatchSecondsInRange(ctx, base.Add(3*time.Hour), base.Add(4*time.Hour))
	if err != nil {
		t.Fatalf("TitleWatchSecondsInRange(empty): %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty seconds = %#v, want none", empty)
	}
}
