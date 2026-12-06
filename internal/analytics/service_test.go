package analytics

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/quality"
)

type fakeStore struct {
	settings map[string]string
	state    ports.HistoryImportState
	gaps     []ports.HistoryGap

	plays         []Play
	activity      []ActivityRow
	recent        []ActivityRow
	viewers       int
	watched       int64
	watchedByUser map[string]int64
	playCounts    []UserPlays
	users         []UserPlays
	peak          []PeakCell

	counts       CatalogCounts
	qualityCount int
	findings     []quality.Finding

	err      error
	lastFrom time.Time
	lastTo   time.Time
}

func (f *fakeStore) GetSettings(_ context.Context, keys ...string) (map[string]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	values := map[string]string{}
	for _, key := range keys {
		if value, ok := f.settings[key]; ok {
			values[key] = value
		}
	}
	return values, nil
}

func (f *fakeStore) GetHistoryImportState(context.Context) (ports.HistoryImportState, error) {
	return f.state, f.err
}

func (f *fakeStore) ListHistoryGaps(context.Context) ([]ports.HistoryGap, error) {
	return f.gaps, f.err
}

func (f *fakeStore) PlaysInRange(_ context.Context, from, to time.Time) ([]Play, error) {
	f.lastFrom, f.lastTo = from, to
	return f.plays, f.err
}

func (f *fakeStore) ActivityRowsInRange(_ context.Context, from, to time.Time) ([]ActivityRow, error) {
	f.lastFrom, f.lastTo = from, to
	return f.activity, f.err
}

func (f *fakeStore) RecentActivity(context.Context, int) ([]ActivityRow, error) {
	return f.recent, f.err
}

func (f *fakeStore) CountActiveViewers(context.Context, time.Time, time.Time) (int, error) {
	return f.viewers, f.err
}

func (f *fakeStore) WatchedSecondsInRange(context.Context, time.Time, time.Time) (int64, error) {
	return f.watched, f.err
}

func (f *fakeStore) WatchedSecondsByUserInRange(context.Context, time.Time, time.Time) (map[string]int64, error) {
	return f.watchedByUser, f.err
}

func (f *fakeStore) PlayCountsByUser(context.Context, time.Time, time.Time) ([]UserPlays, error) {
	return f.playCounts, f.err
}

func (f *fakeStore) ListUsers(context.Context) ([]UserPlays, error) {
	return f.users, f.err
}

func (f *fakeStore) PeakHoursInRange(context.Context, time.Time, time.Time, *time.Location) ([]PeakCell, error) {
	return f.peak, f.err
}

func (f *fakeStore) CatalogCounts(context.Context) (CatalogCounts, error) {
	return f.counts, f.err
}

func (f *fakeStore) CountQualityFindings(context.Context) (int, error) {
	return f.qualityCount, f.err
}

func (f *fakeStore) QualityFindings(context.Context) ([]quality.Finding, error) {
	return f.findings, f.err
}

func newServiceTestStore(now time.Time) *fakeStore {
	return &fakeStore{
		settings: map[string]string{
			SettingTimezone:          "America/Toronto",
			SettingTrackingStartedAt: now.AddDate(0, 0, -30).Format(time.RFC3339),
			SettingCatalogSyncedAt:   now.Add(-time.Hour).Format(time.RFC3339),
			SettingPollWatermark:     now.Add(-2 * time.Minute).Format(time.RFC3339),
			SettingSamplerAttempt:    now.Add(-20 * time.Second).Format(time.RFC3339),
		},
		state: ports.HistoryImportState{
			Status:        HistoryStatusComplete,
			ImportedCount: 120,
			OldestEntryAt: ptrTime(now.AddDate(0, 0, -60)),
			NewestEntryAt: ptrTime(now.Add(-time.Minute)),
		},
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

func newTestService(store Store, now time.Time) *Service {
	service := New(store)
	service.Now = func() time.Time { return now }
	return service
}

func TestOverview(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.plays = []Play{{ID: "a"}, {ID: "b"}}
	store.viewers = 2
	store.watched = 3600
	store.playCounts = []UserPlays{
		{UserID: "u1", UserName: "Alice", Plays: 2},
		{UserID: "ghost", UserName: "Ghost", Plays: 0},
	}
	store.watchedByUser = map[string]int64{"u1": 3600}
	store.recent = []ActivityRow{{ID: "recent", Type: EventPlaybackStart}}
	store.qualityCount = 3
	store.counts = CatalogCounts{Total: 4}

	view, err := newTestService(store, now).Overview(context.Background(), "30d")
	if err != nil {
		t.Fatalf("Overview: %v", err)
	}
	if view.Range != "30d" || view.Plays != 2 || view.ObservedWatchSeconds != 3600 || view.ActiveViewers != 2 {
		t.Fatalf("overview = %#v", view)
	}
	if !view.GeneratedAt.Equal(now) {
		t.Fatalf("generated at = %v", view.GeneratedAt)
	}
	if view.Coverage.HistoryStatus != HistoryObservedRange || view.Coverage.WatchTimeStatus != WatchTracked {
		t.Fatalf("coverage = %#v", view.Coverage)
	}
	if view.Freshness.CatalogSyncedAt == nil || view.Freshness.ActivityPolledAt == nil {
		t.Fatalf("freshness = %#v", view.Freshness)
	}
	if view.Freshness.LiveTrackingStartedAt == nil || view.Freshness.HistoryImportStatus != HistoryStatusComplete {
		t.Fatalf("freshness = %#v", view.Freshness)
	}
	if len(view.Podium) != 2 || view.Podium[0].UserID != "u1" || view.Podium[1].UserID != "ghost" {
		t.Fatalf("podium = %#v", view.Podium)
	}
	if view.Podium[1].Plays != 0 || view.Podium[1].ObservedWatchSeconds == nil || *view.Podium[1].ObservedWatchSeconds != 0 {
		t.Fatalf("zero-play podium row = %#v", view.Podium[1])
	}
	if view.Podium[0].ObservedWatchSeconds == nil || *view.Podium[0].ObservedWatchSeconds != 3600 {
		t.Fatalf("podium watch time = %v", view.Podium[0].ObservedWatchSeconds)
	}
	if len(view.RecentActivity) != 1 || view.QualityOpenCount != 3 {
		t.Fatalf("overview = %#v", view)
	}
}

func TestOverviewRejectsInvalidRange(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	if _, err := newTestService(store, now).Overview(context.Background(), "1y"); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("error = %v, want ErrInvalidRange", err)
	}
}

func TestPodiumLeavesWatchTimeNilWhenUntracked(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	delete(store.settings, SettingTrackingStartedAt)
	store.playCounts = []UserPlays{{UserID: "u1", UserName: "Alice", Plays: 3}}

	view, err := newTestService(store, now).Podium(context.Background(), "7d")
	if err != nil {
		t.Fatalf("Podium: %v", err)
	}
	if view.Coverage.WatchTimeStatus != WatchNotTracked {
		t.Fatalf("watch status = %q", view.Coverage.WatchTimeStatus)
	}
	if len(view.Entries) != 1 || view.Entries[0].ObservedWatchSeconds != nil {
		t.Fatalf("entries = %#v", view.Entries)
	}
}

func TestPodiumLimit(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	for i := 0; i < 60; i++ {
		store.playCounts = append(store.playCounts, UserPlays{UserID: "u", UserName: "U", Plays: 1})
	}
	view, err := newTestService(store, now).Podium(context.Background(), "90d")
	if err != nil {
		t.Fatalf("Podium: %v", err)
	}
	if len(view.Entries) != fullPodiumLimit {
		t.Fatalf("entries = %d, want %d", len(view.Entries), fullPodiumLimit)
	}
}

func TestPodiumIncludesUsersWithNoPlays(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.playCounts = []UserPlays{{UserID: "u1", UserName: "Alice", Plays: 4}}
	store.users = []UserPlays{
		{UserID: "u2", UserName: "Bob"},
		{UserID: "u1", UserName: "Alice"},
		{UserID: "u3", UserName: "Carol"},
	}
	store.watchedByUser = map[string]int64{"u1": 120}

	view, err := newTestService(store, now).Podium(context.Background(), "7d")
	if err != nil {
		t.Fatalf("Podium: %v", err)
	}
	if len(view.Entries) != 3 {
		t.Fatalf("entries = %#v, want every user", view.Entries)
	}
	if view.Entries[0].UserID != "u1" || view.Entries[0].Plays != 4 {
		t.Fatalf("first entry = %#v", view.Entries[0])
	}
	if view.Entries[1].UserID != "u2" || view.Entries[1].Plays != 0 || view.Entries[2].UserID != "u3" || view.Entries[2].Plays != 0 {
		t.Fatalf("zero-play entries = %#v", view.Entries[1:])
	}
	if view.Entries[1].ObservedWatchSeconds == nil || *view.Entries[1].ObservedWatchSeconds != 0 {
		t.Fatalf("zero-play watch time = %v", view.Entries[1].ObservedWatchSeconds)
	}
}

func TestPodiumRanksByObservedWatchTimeThenPlays(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.playCounts = []UserPlays{
		{UserID: "p", UserName: "Patricia", Plays: 11},
		{UserID: "m", UserName: "Myriam", Plays: 4},
	}
	store.watchedByUser = map[string]int64{"p": 7 * 60, "m": 103 * 60}

	view, err := newTestService(store, now).Podium(context.Background(), "30d")
	if err != nil {
		t.Fatalf("Podium: %v", err)
	}
	if len(view.Entries) != 2 || view.Entries[0].UserID != "m" {
		t.Fatalf("entries = %#v, want the longer observation first", view.Entries)
	}
	// Ties on time fall back to plays.
	store.watchedByUser = map[string]int64{"p": 60, "m": 60}
	view, err = newTestService(store, now).Podium(context.Background(), "30d")
	if err != nil {
		t.Fatalf("Podium: %v", err)
	}
	if view.Entries[0].UserID != "p" {
		t.Fatalf("entries = %#v, want the play count to break the time tie", view.Entries)
	}
}

func TestPodiumRanksByPlaysWhenWatchTimeUntracked(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	delete(store.settings, SettingTrackingStartedAt)
	store.playCounts = []UserPlays{
		{UserID: "p", UserName: "Patricia", Plays: 11},
		{UserID: "m", UserName: "Myriam", Plays: 4},
	}

	view, err := newTestService(store, now).Podium(context.Background(), "30d")
	if err != nil {
		t.Fatalf("Podium: %v", err)
	}
	if view.Coverage.WatchTimeStatus != WatchNotTracked || view.Entries[0].UserID != "p" {
		t.Fatalf("entries = %#v coverage = %q", view.Entries, view.Coverage.WatchTimeStatus)
	}
}

func TestPeakHoursFillsGridWhenStoreIsEmpty(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)

	view, err := newTestService(store, now).PeakHours(context.Background(), "7d")
	if err != nil {
		t.Fatalf("PeakHours: %v", err)
	}
	if len(view.Cells) != DaysPerWeek*HoursPerDay {
		t.Fatalf("cells = %d", len(view.Cells))
	}
	if view.Peak != nil {
		t.Fatalf("peak = %#v, want nil", view.Peak)
	}
	if view.Timezone != "America/Toronto" || view.Range != "7d" {
		t.Fatalf("report = %#v", view)
	}
}

func TestActivityPagination(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	// The store returns rows newest-first, the order the cursor keyset assumes.
	store.activity = []ActivityRow{
		{ID: "row-c", OccurredAt: now},
		{ID: "row-b", OccurredAt: now.Add(-time.Minute)},
		{ID: "row-a", OccurredAt: now.Add(-2 * time.Minute)},
	}
	service := newTestService(store, now)

	first, err := service.Activity(context.Background(), ActivityQuery{
		From: now.Add(-time.Hour), To: now.Add(time.Second), Limit: 2,
	})
	if err != nil {
		t.Fatalf("Activity page 1: %v", err)
	}
	if len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("page 1 = %#v", first)
	}

	second, err := service.Activity(context.Background(), ActivityQuery{
		From: now.Add(-time.Hour), To: now.Add(time.Second), Limit: 2, Cursor: first.NextCursor,
	})
	if err != nil {
		t.Fatalf("Activity page 2: %v", err)
	}
	if len(second.Items) != 1 || second.NextCursor != "" || second.Items[0].ID != "row-a" {
		t.Fatalf("page 2 = %#v", second)
	}
}

// TestActivityPaginationSurvivesInserts is the reason the cursor is a keyset:
// a live sample inserted above the cursor between page loads must not shift
// page 2 into repeating a row or skipping one.
func TestActivityPaginationSurvivesInserts(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.activity = []ActivityRow{
		{ID: "row-d", OccurredAt: now},
		{ID: "row-c", OccurredAt: now.Add(-time.Minute)},
		{ID: "row-b", OccurredAt: now.Add(-2 * time.Minute)},
		{ID: "row-a", OccurredAt: now.Add(-3 * time.Minute)},
	}
	service := newTestService(store, now)
	query := ActivityQuery{From: now.Add(-time.Hour), To: now.Add(time.Second), Limit: 2}

	first, err := service.Activity(context.Background(), query)
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}

	// A new play arrives at the top of the list between the two requests.
	store.activity = append([]ActivityRow{{ID: "row-inserted", OccurredAt: now.Add(time.Second)}}, store.activity...)

	query.Cursor = first.NextCursor
	second, err := service.Activity(context.Background(), query)
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	var ids []string
	for _, row := range second.Items {
		ids = append(ids, row.ID)
	}
	if len(ids) != 2 || ids[0] != "row-b" || ids[1] != "row-a" {
		t.Fatalf("page 2 ids = %v, want [row-b row-a]", ids)
	}
}

func TestActivityRejectsBadInput(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	service := newTestService(newServiceTestStore(now), now)

	if _, err := service.Activity(context.Background(), ActivityQuery{Cursor: "!!!"}); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cursor error = %v, want ErrInvalidCursor", err)
	}
	if _, err := service.Activity(context.Background(), ActivityQuery{From: now, To: now.Add(-time.Hour)}); !errors.Is(err, ErrInvalidWindow) {
		t.Fatalf("window error = %v, want ErrInvalidWindow", err)
	}
}

func TestCatalogPercentages(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	synced := now.Add(-time.Hour)
	store.counts = CatalogCounts{
		Total:             4,
		ByType:            []TypeCount{{Type: "Movie", Count: 3}, {Type: "Series", Count: 1}},
		ByResolution:      []ResolutionCount{{Resolution: "1080p", Count: 2}},
		ResolutionKnown:   3,
		BitrateKnown:      1,
		LastSyncedAtValue: &synced,
	}

	view, err := newTestService(store, now).Catalog(context.Background())
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	if view.TotalItems != 4 || view.ResolutionKnownPct != 75 || view.BitrateKnownPct != 25 {
		t.Fatalf("catalog = %#v", view)
	}
	if view.LastSyncedAt == nil || !view.LastSyncedAt.Equal(synced) {
		t.Fatalf("last synced = %v", view.LastSyncedAt)
	}

	store.counts = CatalogCounts{}
	empty, err := newTestService(store, now).Catalog(context.Background())
	if err != nil {
		t.Fatalf("empty catalog: %v", err)
	}
	if empty.ResolutionKnownPct != 0 || empty.BitrateKnownPct != 0 {
		t.Fatalf("empty catalog = %#v", empty)
	}
}

func TestQualityPagination(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	for i := 0; i < 60; i++ {
		store.findings = append(store.findings, quality.Finding{ID: string(rune('a' + i%26))})
	}
	service := newTestService(store, now)

	first, err := service.Quality(context.Background(), "")
	if err != nil {
		t.Fatalf("Quality page 1: %v", err)
	}
	if len(first.Items) != 50 || first.NextCursor == "" {
		t.Fatalf("page 1 = %d items, cursor %q", len(first.Items), first.NextCursor)
	}
	second, err := service.Quality(context.Background(), first.NextCursor)
	if err != nil {
		t.Fatalf("Quality page 2: %v", err)
	}
	if len(second.Items) != 10 || second.NextCursor != "" {
		t.Fatalf("page 2 = %d items, cursor %q", len(second.Items), second.NextCursor)
	}
	if _, err := service.Quality(context.Background(), "nope"); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("error = %v, want ErrInvalidCursor", err)
	}
}

func TestHistoryStatusReport(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.state = ports.HistoryImportState{
		Status:        HistoryStatusRunning,
		ImportedCount: 42,
		OldestEntryAt: ptrTime(now.AddDate(0, 0, -50)),
		NewestEntryAt: ptrTime(now.Add(-time.Hour)),
		LastError:     "backfill paused",
	}
	store.gaps = []ports.HistoryGap{{
		FromAt: now.AddDate(0, 0, -20), ToAt: now.AddDate(0, 0, -19), Reason: "hole",
	}}

	view, err := newTestService(store, now).HistoryStatus(context.Background())
	if err != nil {
		t.Fatalf("HistoryStatus: %v", err)
	}
	if view.Source != "jellyfin_activity_log" || view.Status != HistoryStatusRunning || view.ImportedCount != 42 {
		t.Fatalf("status = %#v", view)
	}
	if view.LastError != "backfill paused" || len(view.Gaps) != 1 {
		t.Fatalf("status = %#v", view)
	}
	if view.TrackingStartedAt == nil {
		t.Fatal("tracking started missing")
	}

	store.gaps = nil
	store.state = ports.HistoryImportState{}
	empty, err := newTestService(store, now).HistoryStatus(context.Background())
	if err != nil {
		t.Fatalf("empty history: %v", err)
	}
	if empty.Status != HistoryNotStarted || empty.Gaps == nil || len(empty.Gaps) != 0 {
		t.Fatalf("empty history = %#v", empty)
	}
}

func TestServicePropagatesStoreErrors(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.err = errors.New("disk on fire")
	if _, err := newTestService(store, now).Overview(context.Background(), "7d"); err == nil {
		t.Fatal("Overview swallowed a store error")
	}
	if _, err := newTestService(store, now).Catalog(context.Background()); err == nil {
		t.Fatal("Catalog swallowed a store error")
	}
}
