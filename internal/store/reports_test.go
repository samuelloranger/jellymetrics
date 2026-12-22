package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/quality"
)

func openStoreAt(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(context.Background(), Options{Path: path})
	if err != nil {
		t.Fatalf("Open(%s): %v", path, err)
	}
	return s
}

func TestSaveObservedSampleCreditsDeltasAcrossRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "app.db")
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	s := openStoreAt(t, path)
	sample := func(at time.Time, observed int64) {
		t.Helper()
		if err := s.SaveObservedSample(ctx, ports.ObservedSample{
			SessionKey: "session-1", UserID: "user-1", ItemID: "item-1",
			SampleAt: at, ObservedSeconds: observed, Active: true,
		}); err != nil {
			t.Fatalf("SaveObservedSample(%v, %d): %v", at, observed, err)
		}
	}

	// A first sample with no watch time, then two increasing totals.
	sample(base, 0)
	sample(base.Add(20*time.Second), 20)
	sample(base.Add(40*time.Second), 50)
	// A replay of a total already credited adds nothing.
	sample(base.Add(40*time.Second), 50)

	assertSampleCount(t, s, 2)
	assertSampleSeconds(t, s, base, base.Add(90*time.Second), 50)
	assertSampleSeconds(t, s, base, base.Add(20*time.Second), 0)
	assertSampleSeconds(t, s, base.Add(20*time.Second), base.Add(40*time.Second), 20)
	assertSampleSeconds(t, s, base.Add(40*time.Second), base.Add(60*time.Second), 30)

	// Restart: the next total credits only the increase over the persisted one.
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s = openStoreAt(t, path)
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	sample(base.Add(60*time.Second), 80)
	// A stale replay cannot lower the running total or credit anything.
	sample(base.Add(70*time.Second), 45)

	assertSampleCount(t, s, 3)
	assertSampleSeconds(t, s, base, base.Add(120*time.Second), 80)

	var stored int64
	if err := s.read.QueryRowContext(ctx,
		`SELECT observed_seconds FROM observed_sessions WHERE session_key = ?`, "session-1").Scan(&stored); err != nil {
		t.Fatalf("read session total: %v", err)
	}
	if stored != 80 {
		t.Fatalf("session total = %d, want 80 (never shrinks)", stored)
	}

	total, err := s.WatchedSecondsInRange(ctx, base, base.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("WatchedSecondsInRange: %v", err)
	}
	if total != 80 {
		t.Fatalf("range total = %d, want 80", total)
	}
}

func assertSampleCount(t *testing.T, s *Store, want int) {
	t.Helper()
	var count int
	if err := s.read.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM observed_samples`).Scan(&count); err != nil {
		t.Fatalf("count samples: %v", err)
	}
	if count != want {
		t.Fatalf("sample rows = %d, want %d", count, want)
	}
}

func assertSampleSeconds(t *testing.T, s *Store, from, to time.Time, want int64) {
	t.Helper()
	got, err := s.WatchedSecondsInRange(context.Background(), from, to)
	if err != nil {
		t.Fatalf("WatchedSecondsInRange(%v, %v): %v", from, to, err)
	}
	if got != want {
		t.Fatalf("watched [%v, %v) = %d, want %d", from, to, got, want)
	}
}

func TestPlaysInRangeDedupesLiveAgainstActivityLog(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	mustUpsertUser(t, s, "user-1", "Alice")
	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{
		{ID: "item-1", Type: "Movie", Name: "Movie"},
	}, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}
	if _, err := s.InsertActivityEntries(ctx, []ports.ActivityEntry{
		{SourceKey: "start-1", Type: "playback.start", ItemID: "item-1", UserID: "user-1", OccurredAt: base},
		{SourceKey: "stop-1", Type: "playback.stop", ItemID: "item-1", UserID: "user-1", OccurredAt: base.Add(30 * time.Minute)},
	}); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}

	// The live session starts one minute after the activity-log start: same play.
	if err := s.SaveObservedSample(ctx, ports.ObservedSample{
		SessionKey: "live-duplicate", UserID: "user-1", ItemID: "item-1",
		SampleAt: base.Add(time.Minute), ObservedSeconds: 60, Active: true,
	}); err != nil {
		t.Fatalf("SaveObservedSample: %v", err)
	}

	from, to := base.Add(-time.Hour), base.Add(time.Hour)
	plays, err := s.PlaysInRange(ctx, from, to)
	if err != nil {
		t.Fatalf("PlaysInRange: %v", err)
	}
	if len(plays) != 1 {
		t.Fatalf("plays = %#v, want 1 after dedupe", plays)
	}
	if plays[0].Source != analytics.SourceActivityLog || plays[0].ObservedSeconds != nil {
		t.Fatalf("historical play = %#v", plays[0])
	}

	// Ten minutes out, the live play is distinct.
	if err := s.SaveObservedSample(ctx, ports.ObservedSample{
		SessionKey: "live-distinct", UserID: "user-1", ItemID: "item-1",
		SampleAt: base.Add(10 * time.Minute), ObservedSeconds: 60, Active: true,
	}); err != nil {
		t.Fatalf("SaveObservedSample: %v", err)
	}
	plays, err = s.PlaysInRange(ctx, from, to)
	if err != nil {
		t.Fatalf("PlaysInRange: %v", err)
	}
	if len(plays) != 2 {
		t.Fatalf("plays = %d, want 2", len(plays))
	}
	live := plays[0]
	if live.Source != analytics.SourceLive || live.ObservedSeconds == nil || *live.ObservedSeconds != 60 {
		t.Fatalf("live play = %#v", live)
	}

	rows, err := s.ActivityRowsInRange(ctx, from, to)
	if err != nil {
		t.Fatalf("ActivityRowsInRange: %v", err)
	}
	types := map[string]int{}
	var merged *analytics.ActivityRow
	for i, row := range rows {
		types[row.Type]++
		if row.ID == "start-1" {
			merged = &rows[i]
		}
	}
	if types[analytics.EventPlaybackStart] != 2 || types[analytics.EventPlaybackStop] != 0 {
		t.Fatalf("activity types = %#v (rows %#v), want one row per watch and no stop rows", types, rows)
	}
	// The matched live session merges onto the activity start: the row keeps
	// the activity-log identity and start time, and carries the session's
	// observed seconds and in-progress status.
	if merged == nil || merged.Source != analytics.SourceActivityLog ||
		merged.DurationSeconds == nil || *merged.DurationSeconds != 60 ||
		merged.Status != analytics.WatchInProgress {
		t.Fatalf("merged row = %#v, want activity start with 60s observed, in progress", merged)
	}
}

// TestPlaysInRangeAcceptsJellyfinActivityTypes covers the real Jellyfin 12.4
// spellings. A server logs VideoPlayback/VideoPlaybackStopped, not the
// playback.start aliases the original fixtures used; both must count, and
// session lifecycle rows must not.
func TestPlaysInRangeAcceptsJellyfinActivityTypes(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	if _, err := s.InsertActivityEntries(ctx, []ports.ActivityEntry{
		{SourceKey: "jf-start", Type: "VideoPlayback", UserID: "user-1", ItemID: "item-1", OccurredAt: base},
		{SourceKey: "jf-stop", Type: "VideoPlaybackStopped", UserID: "user-1", ItemID: "item-1", OccurredAt: base.Add(45 * time.Minute)},
		{SourceKey: "jf-session", Type: "SessionStarted", UserID: "user-1", OccurredAt: base},
	}); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}

	from, to := base.Add(-time.Hour), base.Add(time.Hour)
	plays, err := s.PlaysInRange(ctx, from, to)
	if err != nil {
		t.Fatalf("PlaysInRange: %v", err)
	}
	if len(plays) != 1 || plays[0].ID != "jf-start" {
		t.Fatalf("plays = %#v, want the single VideoPlayback start", plays)
	}

	rows, err := s.ActivityRowsInRange(ctx, from, to)
	if err != nil {
		t.Fatalf("ActivityRowsInRange: %v", err)
	}
	types := map[string]int{}
	isSession := false
	for _, row := range rows {
		types[row.Type]++
		if row.ID == "jf-session" {
			isSession = true
		}
	}
	if types[analytics.EventPlaybackStart] != 1 || types[analytics.EventPlaybackStop] != 0 {
		t.Fatalf("activity types = %#v (rows %#v), want the start only, never a stop row", types, rows)
	}
	if isSession {
		t.Fatal("SessionStarted leaked into playback activity")
	}
}

func TestListUsersReturnsHiddenUsersSortedByName(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if err := s.UpsertUser(ctx, ports.User{ID: "u2", Name: "zoé", LastSeenAt: time.Now().UTC()}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if err := s.UpsertUser(ctx, ports.User{ID: "u1", Name: "Adam", IsHidden: true, LastSeenAt: time.Now().UTC()}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}

	users, err := s.ListUsers(ctx)
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if len(users) != 2 || users[0].UserID != "u1" || users[1].UserID != "u2" {
		t.Fatalf("users = %#v, want every user including hidden, sorted by name", users)
	}
	if users[0].Plays != 0 {
		t.Fatalf("plays = %d, want zero for a user row", users[0].Plays)
	}
}

func TestActivityAndQualityRowsCarrySeriesName(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{
		{ID: "series-1", Type: "Series", Name: "Le calendrier de l'avent"},
		{ID: "ep-1", Type: "Episode", Name: "5 décembre", SeriesID: "series-1", Width: 640, Height: 352},
		{ID: "movie-1", Type: "Movie", Name: "Solo movie", Width: 640, Height: 352},
	}, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}
	if _, err := s.InsertActivityEntries(ctx, []ports.ActivityEntry{
		{SourceKey: "ep-start", Type: "VideoPlayback", UserID: "user-1", ItemID: "ep-1", OccurredAt: base},
		{SourceKey: "mv-start", Type: "VideoPlayback", UserID: "user-1", ItemID: "movie-1", OccurredAt: base.Add(time.Minute)},
	}); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}

	rows, err := s.ActivityRowsInRange(ctx, base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil {
		t.Fatalf("ActivityRowsInRange: %v", err)
	}
	byItem := map[string]analytics.ActivityRow{}
	for _, row := range rows {
		byItem[row.ItemID] = row
	}
	if got := byItem["ep-1"].SeriesName; got != "Le calendrier de l'avent" {
		t.Fatalf("episode series name = %q, want the parent show", got)
	}
	if got := byItem["movie-1"].SeriesName; got != "" {
		t.Fatalf("movie series name = %q, want empty", got)
	}

	facts, err := s.MediaFacts(ctx, time.Time{})
	if err != nil {
		t.Fatalf("MediaFacts: %v", err)
	}
	findings := []quality.Finding{}
	for _, fact := range facts {
		findings = append(findings, quality.Evaluate(fact)...)
	}
	if err := s.ReplaceQualityFindings(ctx, findings, quality.RulesVersion, base); err != nil {
		t.Fatalf("ReplaceQualityFindings: %v", err)
	}
	stored, err := s.QualityFindings(ctx)
	if err != nil {
		t.Fatalf("QualityFindings: %v", err)
	}
	if len(stored) == 0 {
		t.Fatal("expected findings for the 640px items")
	}
	for _, finding := range stored {
		want := ""
		if finding.ItemID == "ep-1" {
			want = "Le calendrier de l'avent"
		}
		if finding.SeriesName != want {
			t.Fatalf("finding for %s series name = %q, want %q", finding.ItemID, finding.SeriesName, want)
		}
	}
}

func TestPlaybackItemIDsResolvesSeriesToEpisode(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{
		{ID: "series-1", Type: "Series", Name: "Le calendrier de l'avent"},
		{ID: "ep-1", Type: "Episode", Name: "5 décembre", SeriesID: "series-1"},
		{ID: "movie-1", Type: "Movie", Name: "Solo movie"},
	}, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}
	if _, err := s.InsertActivityEntries(ctx, []ports.ActivityEntry{
		{SourceKey: "ep-start", Type: "VideoPlayback", UserID: "user-1", ItemID: "ep-1", OccurredAt: base},
	}); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}
	mustUpsertUser(t, s, "user-1", "Alice")

	// JellyGlance stores the series id; the episode shares the name.
	ids, err := s.PlaybackItemIDs(ctx, "series-1", "5 décembre")
	if err != nil {
		t.Fatalf("PlaybackItemIDs: %v", err)
	}
	if len(ids) != 2 || ids[0] != "series-1" || ids[1] != "ep-1" {
		t.Fatalf("ids = %#v, want the series and its matching episode", ids)
	}
	movieIDs, err := s.PlaybackItemIDs(ctx, "movie-1", "Solo movie")
	if err != nil {
		t.Fatalf("PlaybackItemIDs movie: %v", err)
	}
	if len(movieIDs) != 1 || movieIDs[0] != "movie-1" {
		t.Fatalf("movie ids = %#v", movieIDs)
	}

	start, itemID, ok, err := s.LatestActivityStartBefore(ctx, "user-1", ids, base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil {
		t.Fatalf("LatestActivityStartBefore: %v", err)
	}
	if !ok || !start.Equal(base) || itemID != "ep-1" {
		t.Fatalf("start = %v item = %q ok=%v, want the episode start", start, itemID, ok)
	}

	if known, err := s.HasUser(ctx, "user-1"); err != nil || !known {
		t.Fatalf("HasUser known = %v err = %v", known, err)
	}
	if known, err := s.HasUser(ctx, "0"); err != nil || known {
		t.Fatalf("HasUser placeholder = %v err = %v", known, err)
	}
}

func TestPeakHoursInRangeBucketsLocalTime(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	toronto, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}

	entries := []ports.ActivityEntry{
		// Monday 2026-11-30 21:00 EST (2026-12-01 02:00 UTC), twice.
		{SourceKey: "a", Type: "playback_start", OccurredAt: time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)},
		{SourceKey: "b", Type: "Playback.Start", OccurredAt: time.Date(2026, 12, 1, 2, 30, 0, 0, time.UTC)},
		// Wednesday 2026-12-02 09:00 EST (14:00 UTC).
		{SourceKey: "c", Type: "playback.start", OccurredAt: time.Date(2026, 12, 2, 14, 0, 0, 0, time.UTC)},
	}
	if _, err := s.InsertActivityEntries(ctx, entries); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}

	from := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	cells, err := s.PeakHoursInRange(ctx, from, to, toronto)
	if err != nil {
		t.Fatalf("PeakHoursInRange: %v", err)
	}
	if len(cells) != analytics.DaysPerWeek*analytics.HoursPerDay {
		t.Fatalf("cells = %d", len(cells))
	}
	// Weekday 1 (Monday) is index 0; hour 21.
	if got := cells[21]; got.Weekday != 1 || got.Hour != 21 || got.Count != 2 {
		t.Fatalf("Monday 21 cell = %#v", got)
	}
	// Weekday 3 (Wednesday) hour 9.
	if got := cells[2*analytics.HoursPerDay+9]; got.Weekday != 3 || got.Hour != 9 || got.Count != 1 {
		t.Fatalf("Wednesday 09 cell = %#v", got)
	}
	if peak := analytics.PeakOf(cells); peak == nil || peak.Weekday != 1 || peak.Hour != 21 {
		t.Fatalf("peak = %#v", peak)
	}
}

func TestCatalogCountsAndQualityReads(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	synced := time.Date(2026, 12, 6, 3, 30, 0, 0, time.UTC)
	if err := s.SetSetting(ctx, "catalog_synced_at", synced.Format(time.RFC3339)); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	items := []CatalogItem{
		{ID: "hd", Type: "Movie", Name: "HD", Width: 1920, Height: 1080, VideoBitrate: 8_000_000, VideoCodec: "h264", Container: "mkv"},
		{ID: "dvd", Type: "Movie", Name: "DVD", Width: 720, Height: 480},
		{ID: "thin", Type: "Episode", Name: "Thin", Width: 1280, Height: 720, VideoBitrate: 750_000},
		{ID: "series", Type: "Series", Name: "Series"},
	}
	if _, err := s.UpsertCatalogItems(ctx, items, synced); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}

	counts, err := s.CatalogCounts(ctx)
	if err != nil {
		t.Fatalf("CatalogCounts: %v", err)
	}
	if counts.Total != 4 || counts.ResolutionKnown != 3 || counts.BitrateKnown != 2 {
		t.Fatalf("counts = %#v", counts)
	}
	if counts.LastSyncedAtValue == nil || !counts.LastSyncedAtValue.Equal(synced) {
		t.Fatalf("last synced = %v", counts.LastSyncedAtValue)
	}
	if len(counts.ByType) != 3 || counts.ByType[0].Type != "Movie" || counts.ByType[0].Count != 2 {
		t.Fatalf("by type = %#v", counts.ByType)
	}
	resolutions := map[string]int{}
	for _, row := range counts.ByResolution {
		resolutions[row.Resolution] = row.Count
	}
	if resolutions["1080p"] != 1 || resolutions["720p"] != 1 || resolutions["SD"] != 1 || resolutions["Unknown"] != 1 {
		t.Fatalf("by resolution = %#v", counts.ByResolution)
	}

	facts, err := s.MediaFacts(ctx, time.Time{})
	if err != nil {
		t.Fatalf("MediaFacts: %v", err)
	}
	if len(facts) != 3 {
		t.Fatalf("facts = %d, want 3 (unknown width excluded)", len(facts))
	}

	findings := []quality.Finding{}
	for _, fact := range facts {
		findings = append(findings, quality.Evaluate(fact)...)
	}
	quality.Sort(findings)
	if err := s.ReplaceQualityFindings(ctx, findings, quality.RulesVersion, synced); err != nil {
		t.Fatalf("ReplaceQualityFindings: %v", err)
	}
	count, err := s.CountQualityFindings(ctx)
	if err != nil {
		t.Fatalf("CountQualityFindings: %v", err)
	}
	if count != 2 {
		t.Fatalf("findings = %d, want 2", count)
	}

	stored, err := s.QualityFindings(ctx)
	if err != nil {
		t.Fatalf("QualityFindings: %v", err)
	}
	if len(stored) != 2 {
		t.Fatalf("stored findings = %#v", stored)
	}
	if stored[0].RuleID != quality.RuleSDWidth || stored[0].ItemName != "DVD" || stored[0].ItemType != "Movie" {
		t.Fatalf("first finding = %#v", stored[0])
	}
	if stored[0].Facts.Width == nil || *stored[0].Facts.Width != 720 {
		t.Fatalf("facts = %#v", stored[0].Facts)
	}
	if stored[1].RuleID != quality.RuleLowBitrate || stored[1].ItemName != "Thin" {
		t.Fatalf("second finding = %#v", stored[1])
	}

	version, err := s.QualityRuleVersion(ctx)
	if err != nil {
		t.Fatalf("QualityRuleVersion: %v", err)
	}
	if version != quality.RulesVersion {
		t.Fatalf("version = %q", version)
	}

	// Once a later sync no longer sees an item, it stops counting.
	resynced := synced.Add(24 * time.Hour)
	if _, err := s.UpsertCatalogItems(ctx, items[:1], resynced); err != nil {
		t.Fatalf("UpsertCatalogItems resync: %v", err)
	}
	if err := s.SetSetting(ctx, "catalog_synced_at", resynced.Format(time.RFC3339)); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if counts, err = s.CatalogCounts(ctx); err != nil || counts.Total != 1 || len(counts.ByType) != 1 || len(counts.ByResolution) != 1 {
		t.Fatalf("counts after removal = %#v, %v", counts, err)
	}
	if facts, err = s.MediaFacts(ctx, resynced); err != nil || len(facts) != 1 {
		t.Fatalf("facts after removal = %#v, %v", facts, err)
	}

	// Replacing findings removes stale rows rather than accumulating them.
	if err := s.ReplaceQualityFindings(ctx, findings[:1], quality.RulesVersion, synced); err != nil {
		t.Fatalf("ReplaceQualityFindings: %v", err)
	}
	if count, err := s.CountQualityFindings(ctx); err != nil || count != 1 {
		t.Fatalf("count after replace = %d, %v", count, err)
	}
}

func TestCatalogUpsertRefreshesGenresAndKeepsFirstSeen(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	first := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	second := first.AddDate(0, 0, 1)

	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{{
		ID: "item", Type: "Movie", Name: "Old name", Width: 1920, Genres: []string{"Drama", "Comedy"},
	}}, first); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{{
		ID: "item", Type: "Movie", Name: "New name", Width: 1920, Genres: []string{"Drama"},
	}}, second); err != nil {
		t.Fatalf("second upsert: %v", err)
	}

	var name, firstSeen, lastSeen string
	if err := s.read.QueryRowContext(ctx,
		`SELECT name, first_seen_at, last_seen_at FROM media_items WHERE id = 'item'`).
		Scan(&name, &firstSeen, &lastSeen); err != nil {
		t.Fatalf("read item: %v", err)
	}
	if name != "New name" {
		t.Fatalf("name = %q", name)
	}
	if firstSeen != formatTime(first) || lastSeen != formatTime(second) {
		t.Fatalf("seen = %q/%q", firstSeen, lastSeen)
	}

	var genres int
	if err := s.read.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM media_item_genres WHERE item_id = 'item'`).Scan(&genres); err != nil {
		t.Fatalf("count genres: %v", err)
	}
	if genres != 1 {
		t.Fatalf("genres = %d, want 1 after replace", genres)
	}
}

func mustUpsertUser(t *testing.T, s *Store, id, name string) {
	t.Helper()
	if err := s.UpsertUser(context.Background(), ports.User{ID: id, Name: name, LastSeenAt: time.Now().UTC()}); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
}

// TestActivityRowsMergeObservedWatch pins the one-row-per-watch feed: a live
// session matched to an activity start merges its observed seconds, status,
// furthest position and runtime onto that start's row (start/stop pairs never
// appear), a still-active session reads in progress, and a historical start
// with no session stays duration-free.
func TestActivityRowsMergeObservedWatch(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	const runtimeTicks = 3600 * 10_000_000

	mustUpsertUser(t, s, "user-1", "Alice")
	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{
		{ID: "ep-full", Type: "Episode", Name: "Full", RuntimeTicks: runtimeTicks},
		{ID: "ep-part", Type: "Episode", Name: "Partial", RuntimeTicks: runtimeTicks},
		{ID: "ep-live", Type: "Episode", Name: "Live", RuntimeTicks: runtimeTicks},
		{ID: "ep-hist", Type: "Episode", Name: "Historical", RuntimeTicks: runtimeTicks},
		{ID: "ep-dup", Type: "Episode", Name: "Duplicated", RuntimeTicks: runtimeTicks},
		{ID: "ep-recon", Type: "Episode", Name: "Reconnected", RuntimeTicks: runtimeTicks},
	}, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}
	if _, err := s.InsertActivityEntries(ctx, []ports.ActivityEntry{
		{SourceKey: "full-start", Type: "VideoPlayback", UserID: "user-1", ItemID: "ep-full", OccurredAt: base},
		{SourceKey: "full-stop", Type: "VideoPlaybackStopped", UserID: "user-1", ItemID: "ep-full", OccurredAt: base.Add(59 * time.Minute)},
		{SourceKey: "part-start", Type: "VideoPlayback", UserID: "user-1", ItemID: "ep-part", OccurredAt: base.Add(2 * time.Hour)},
		{SourceKey: "part-stop", Type: "VideoPlaybackStopped", UserID: "user-1", ItemID: "ep-part", OccurredAt: base.Add(2*time.Hour + 11*time.Minute)},
		{SourceKey: "live-start", Type: "VideoPlayback", UserID: "user-1", ItemID: "ep-live", OccurredAt: base.Add(4 * time.Hour)},
		{SourceKey: "hist-start", Type: "VideoPlayback", UserID: "user-1", ItemID: "ep-hist", OccurredAt: base.Add(6 * time.Hour)},
		{SourceKey: "dup-start", Type: "VideoPlayback", UserID: "user-1", ItemID: "ep-dup", OccurredAt: base.Add(8 * time.Hour)},
		{SourceKey: "recon-start", Type: "VideoPlayback", UserID: "user-1", ItemID: "ep-recon", OccurredAt: base.Add(10 * time.Hour)},
	}); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}

	sample := func(key, item string, at time.Time, observed, positionSeconds int64, active bool) {
		t.Helper()
		if err := s.SaveObservedSample(ctx, ports.ObservedSample{
			SessionKey: key, UserID: "user-1", ItemID: item, SampleAt: at,
			ObservedSeconds: observed, PositionTicks: positionSeconds * 10_000_000, Active: active,
		}); err != nil {
			t.Fatalf("SaveObservedSample(%s): %v", key, err)
		}
	}
	sample("sess-full", "ep-full", base.Add(time.Minute), 3500, 3550, false)
	sample("sess-part", "ep-part", base.Add(2*time.Hour+40*time.Second), 600, 650, false)
	sample("sess-live", "ep-live", base.Add(4*time.Hour+30*time.Second), 120, 300, true)

	// Two concurrent sessions measured the same half hour twice: the merged
	// watch must count it once, not sum to a full runtime.
	dupStart := base.Add(8 * time.Hour)
	sample("sess-dup-a", "ep-dup", dupStart.Add(30*time.Second), 900, 900, true)
	sample("sess-dup-a", "ep-dup", dupStart.Add(30*time.Minute), 1800, 1800, false)
	sample("sess-dup-b", "ep-dup", dupStart.Add(50*time.Second), 900, 900, true)
	sample("sess-dup-b", "ep-dup", dupStart.Add(28*time.Minute), 1800, 1800, false)

	// A client that reconnects moments later leaves two sequential sessions
	// under the same activity start: both count. Session B is first sampled
	// at the exact tick session A ended — a touching handoff, not an overlap.
	reconStart := base.Add(10 * time.Hour)
	sample("sess-recon-a", "ep-recon", reconStart.Add(80*time.Second), 60, 60, false)
	sample("sess-recon-b", "ep-recon", reconStart.Add(80*time.Second), 300, 360, true)
	sample("sess-recon-b", "ep-recon", reconStart.Add(10*time.Minute), 600, 660, false)

	rows, err := s.ActivityRowsInRange(ctx, base.Add(-time.Hour), base.Add(11*time.Hour))
	if err != nil {
		t.Fatalf("ActivityRowsInRange: %v", err)
	}
	if len(rows) != 6 {
		t.Fatalf("rows = %#v, want one per watch (stops merged away)", rows)
	}
	byItem := map[string]analytics.ActivityRow{}
	for _, row := range rows {
		byItem[row.ItemID] = row
	}

	full := byItem["ep-full"]
	if full.Status != analytics.WatchEnded || full.DurationSeconds == nil || *full.DurationSeconds != 3500 ||
		full.RuntimeSeconds == nil || *full.RuntimeSeconds != 3600 ||
		full.FurthestPositionSeconds == nil || *full.FurthestPositionSeconds != 3550 ||
		full.EndedAt == nil || !full.OccurredAt.Equal(base) {
		t.Fatalf("full row = %#v, want ended 3500s of 3600s, furthest 3550s, at the activity start", full)
	}
	part := byItem["ep-part"]
	if part.Status != analytics.WatchEnded || part.DurationSeconds == nil || *part.DurationSeconds != 600 ||
		part.FurthestPositionSeconds == nil || *part.FurthestPositionSeconds != 650 {
		t.Fatalf("partial row = %#v, want ended with 600s watched, furthest 650s", part)
	}
	live := byItem["ep-live"]
	if live.Status != analytics.WatchInProgress || live.EndedAt != nil ||
		live.DurationSeconds == nil || *live.DurationSeconds != 120 {
		t.Fatalf("live row = %#v, want in progress, no end, 120s so far", live)
	}
	hist := byItem["ep-hist"]
	if hist.Status != analytics.WatchUnknown || hist.DurationSeconds != nil ||
		hist.RuntimeSeconds != nil || hist.FurthestPositionSeconds != nil {
		t.Fatalf("historical row = %#v, want unknown with no duration or positions", hist)
	}
	dup := byItem["ep-dup"]
	if dup.DurationSeconds == nil || *dup.DurationSeconds != 1800 ||
		dup.FurthestPositionSeconds == nil || *dup.FurthestPositionSeconds != 1800 {
		t.Fatalf("duplicated row = %#v, want the shared half hour counted once (1800s)", dup)
	}
	recon := byItem["ep-recon"]
	if recon.DurationSeconds == nil || *recon.DurationSeconds != 660 ||
		recon.FurthestPositionSeconds == nil || *recon.FurthestPositionSeconds != 660 {
		t.Fatalf("reconnected row = %#v, want both sequential sessions summed (660s)", recon)
	}

	recent, err := s.RecentActivity(ctx, 10)
	if err != nil {
		t.Fatalf("RecentActivity: %v", err)
	}
	for _, row := range recent {
		if row.ItemID == "ep-full" && (row.DurationSeconds == nil || *row.DurationSeconds != 3500) {
			t.Fatalf("recent full row = %#v, want the merged observed watch", row)
		}
	}
}

// TestActivityRowsCarrySeriesIDForEpisodes pins the poster rule: an episode row
// names its parent show even when that series row is missing from the catalog,
// and a movie row carries no series id at all.
func TestActivityRowsCarrySeriesIDForEpisodes(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	if _, err := s.UpsertCatalogItems(ctx, []CatalogItem{
		{ID: "series-1", Type: "Series", Name: "Show A"},
		{ID: "ep-1", Type: "Episode", Name: "Episode 1", SeriesID: "series-1"},
		{ID: "ep-gone", Type: "Episode", Name: "Episode 2", SeriesID: "series-missing"},
		{ID: "movie-1", Type: "Movie", Name: "Movie B"},
	}, base); err != nil {
		t.Fatalf("UpsertCatalogItems: %v", err)
	}
	if _, err := s.InsertActivityEntries(ctx, []ports.ActivityEntry{
		{SourceKey: "e1", Type: "playback.start", UserID: "user-1", ItemID: "ep-1", OccurredAt: base},
		{SourceKey: "e2", Type: "playback.start", UserID: "user-1", ItemID: "ep-gone", OccurredAt: base.Add(time.Minute)},
		{SourceKey: "m1", Type: "playback.start", UserID: "user-1", ItemID: "movie-1", OccurredAt: base.Add(2 * time.Minute)},
	}); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}

	rows, err := s.ActivityRowsInRange(ctx, base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil {
		t.Fatalf("ActivityRowsInRange: %v", err)
	}
	want := map[string]string{
		"ep-1":    "series-1",
		"ep-gone": "series-missing",
		"movie-1": "",
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %#v", rows)
	}
	for _, row := range rows {
		if row.SeriesID != want[row.ItemID] {
			t.Fatalf("item %q series id = %q, want %q", row.ItemID, row.SeriesID, want[row.ItemID])
		}
		// The unsynced series has an id to fetch a poster with but no name.
		if row.ItemID == "ep-gone" && row.SeriesName != "" {
			t.Fatalf("ep-gone series name = %q, want empty", row.SeriesName)
		}
	}
}

func TestRestartsWithinTheWindowAreOnePlay(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	mustUpsertUser(t, s, "user-1", "Alice")

	entry := func(key, item string, after time.Duration) ports.ActivityEntry {
		return ports.ActivityEntry{SourceKey: key, Type: "playback.start", ItemID: item, UserID: "user-1", OccurredAt: base.Add(after)}
	}
	if _, err := s.InsertActivityEntries(ctx, []ports.ActivityEntry{
		entry("open", "item-1", 0),
		entry("restart-1", "item-1", 90*time.Second),
		entry("restart-2", "item-1", 180*time.Second),
		entry("other", "item-2", 100*time.Second),
		entry("again", "item-1", time.Hour),
	}); err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}
	// Near the last restart, but more than two minutes after the opening start.
	if err := s.SaveObservedSample(ctx, ports.ObservedSample{
		SessionKey: "live", UserID: "user-1", ItemID: "item-1",
		SampleAt: base.Add(200 * time.Second), ObservedSeconds: 60, Active: true,
	}); err != nil {
		t.Fatalf("SaveObservedSample: %v", err)
	}

	count := func(from, to time.Time) int {
		t.Helper()
		plays, err := s.PlaysInRange(ctx, from, to)
		if err != nil {
			t.Fatalf("PlaysInRange: %v", err)
		}
		return len(plays)
	}
	end := base.Add(2 * time.Hour)
	if got := count(base, end); got != 3 {
		t.Fatalf("plays = %d, want 3", got)
	}
	// Splitting the range anywhere must not change the total.
	for _, cut := range []time.Duration{time.Minute, 2 * time.Minute, 170 * time.Second, 10 * time.Minute} {
		if got := count(base, base.Add(cut)) + count(base.Add(cut), end); got != 3 {
			t.Fatalf("plays split at %s = %d, want 3", cut, got)
		}
	}

	rows, err := s.ActivityRowsInRange(ctx, base, end)
	if err != nil {
		t.Fatalf("ActivityRowsInRange: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %#v, want 3", rows)
	}
	opening := rows[len(rows)-1]
	if opening.ID != "open" || opening.DurationSeconds == nil || *opening.DurationSeconds != 60 {
		t.Fatalf("opening row = %#v, want the live watch merged onto it", opening)
	}
}
