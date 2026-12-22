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
	genres        GenrePlayCounts
	sessions      []SessionStat
	series        []SeriesPlays
	userRecent    []ActivityRow
	titleSeconds  map[string]int64

	live       []LiveSession
	liveCutoff time.Time

	exclusions  []QualityExclusion
	excluded    *QualityExclusion
	removedKind string
	removedID   string

	counts       CatalogCounts
	qualityCount int
	findings     []quality.Finding

	err        error
	lastFrom   time.Time
	lastTo     time.Time
	lastUserID string
	// filterPlays makes PlaysInRange honour the window (plays with a zero
	// StartAt always pass, matching the older fixtures).
	filterPlays bool
}

func (f *fakeStore) QualityExclusions(context.Context) ([]QualityExclusion, error) {
	return f.exclusions, f.err
}

func (f *fakeStore) ExcludeQualityItem(_ context.Context, itemID string) (QualityExclusion, error) {
	if f.err != nil {
		return QualityExclusion{}, f.err
	}
	if f.excluded == nil {
		return QualityExclusion{}, ports.ErrNotFound
	}
	return *f.excluded, nil
}

func (f *fakeStore) RemoveQualityExclusion(_ context.Context, kind, targetID string) error {
	f.removedKind, f.removedID = kind, targetID
	return f.err
}

func (f *fakeStore) LiveSessions(_ context.Context, staleBefore time.Time) ([]LiveSession, error) {
	f.liveCutoff = staleBefore
	return f.live, f.err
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
	if !f.filterPlays {
		return f.plays, f.err
	}
	out := make([]Play, 0, len(f.plays))
	for _, play := range f.plays {
		if play.StartAt.IsZero() || (!play.StartAt.Before(from) && play.StartAt.Before(to)) {
			out = append(out, play)
		}
	}
	return out, f.err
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

func (f *fakeStore) GenrePlaysInRange(_ context.Context, from, to time.Time, userID string) (GenrePlayCounts, error) {
	f.lastFrom, f.lastTo, f.lastUserID = from, to, userID
	return f.genres, f.err
}

func (f *fakeStore) SessionStatsInRange(_ context.Context, from, to time.Time, userID string) ([]SessionStat, error) {
	f.lastFrom, f.lastTo, f.lastUserID = from, to, userID
	return f.sessions, f.err
}

func (f *fakeStore) TitleWatchSecondsInRange(context.Context, time.Time, time.Time) (map[string]int64, error) {
	return f.titleSeconds, f.err
}

func (f *fakeStore) SeriesPlaysInRange(_ context.Context, from, to time.Time, userID string) ([]SeriesPlays, error) {
	f.lastFrom, f.lastTo, f.lastUserID = from, to, userID
	return f.series, f.err
}

func (f *fakeStore) RecentActivityForUser(_ context.Context, userID string, _ int) ([]ActivityRow, error) {
	f.lastUserID = userID
	return f.userRecent, f.err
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

// rangeReq builds a preset-only RangeRequest for the older call sites.
func rangeReq(rangeParam string) RangeRequest { return RangeRequest{Range: rangeParam} }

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

	view, err := newTestService(store, now).Overview(context.Background(), rangeReq("30d"))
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
	if _, err := newTestService(store, now).Overview(context.Background(), rangeReq("1y")); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("error = %v, want ErrInvalidRange", err)
	}
}

func TestPodiumLeavesWatchTimeNilWhenUntracked(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	delete(store.settings, SettingTrackingStartedAt)
	store.playCounts = []UserPlays{{UserID: "u1", UserName: "Alice", Plays: 3}}

	view, err := newTestService(store, now).Podium(context.Background(), rangeReq("7d"))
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
	view, err := newTestService(store, now).Podium(context.Background(), rangeReq("90d"))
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

	view, err := newTestService(store, now).Podium(context.Background(), rangeReq("7d"))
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

	view, err := newTestService(store, now).Podium(context.Background(), rangeReq("30d"))
	if err != nil {
		t.Fatalf("Podium: %v", err)
	}
	if len(view.Entries) != 2 || view.Entries[0].UserID != "m" {
		t.Fatalf("entries = %#v, want the longer observation first", view.Entries)
	}
	// Ties on time fall back to plays.
	store.watchedByUser = map[string]int64{"p": 60, "m": 60}
	view, err = newTestService(store, now).Podium(context.Background(), rangeReq("30d"))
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

	view, err := newTestService(store, now).Podium(context.Background(), rangeReq("30d"))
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

	view, err := newTestService(store, now).PeakHours(context.Background(), rangeReq("7d"))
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
	if _, err := newTestService(store, now).Overview(context.Background(), rangeReq("7d")); err == nil {
		t.Fatal("Overview swallowed a store error")
	}
	if _, err := newTestService(store, now).Catalog(context.Background()); err == nil {
		t.Fatal("Catalog swallowed a store error")
	}
}

func TestGenresReport(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.genres = GenrePlayCounts{
		Genres:     []GenrePlays{{Genre: "Drama", Plays: 4}, {Genre: "Comedy", Plays: 2}},
		TotalPlays: 3,
	}

	view, err := newTestService(store, now).Genres(context.Background(), rangeReq("30d"))
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	if view.Range != "30d" || view.TotalPlays != 3 || len(view.Genres) != 2 {
		t.Fatalf("genres = %#v", view)
	}
	if view.Genres[0].Genre != "Drama" || view.Genres[0].Plays != 4 {
		t.Fatalf("first genre = %#v", view.Genres[0])
	}
	if view.Coverage.WatchTimeStatus != WatchTracked {
		t.Fatalf("coverage = %#v", view.Coverage)
	}
}

func TestGenresEmptyIsNonNil(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	view, err := newTestService(newServiceTestStore(now), now).Genres(context.Background(), rangeReq("7d"))
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	if view.Genres == nil || len(view.Genres) != 0 || view.TotalPlays != 0 {
		t.Fatalf("empty genres = %#v", view)
	}
}

func TestPlaybackSplitsSessions(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.sessions = []SessionStat{
		{SessionKey: "a", UserID: "u1", UserName: "Alice", DeviceName: "TV", ClientName: "Jellyfin", PlayMethod: "DirectPlay", ObservedSeconds: 100},
		{SessionKey: "b", UserID: "u1", UserName: "Alice", DeviceName: "TV", ClientName: "Jellyfin", PlayMethod: "Transcode", ObservedSeconds: 300},
		{SessionKey: "c", UserID: "u2", UserName: "Bob", DeviceName: "Phone", ClientName: "Web", PlayMethod: "", ObservedSeconds: 100},
		{SessionKey: "d", UserID: "u2", UserName: "Bob", DeviceName: "Phone", ClientName: "Web", PlayMethod: "Remux", ObservedSeconds: 100},
	}

	view, err := newTestService(store, now).Playback(context.Background(), rangeReq("7d"))
	if err != nil {
		t.Fatalf("Playback: %v", err)
	}
	if len(view.Methods) != 3 {
		t.Fatalf("methods = %#v", view.Methods)
	}
	wantMethods := []struct {
		method  string
		seconds int64
		share   float64
	}{
		{PlayMethodDirectPlay, 100, float64(100) * 100 / 600},
		{PlayMethodTranscode, 300, float64(300) * 100 / 600},
		{PlayMethodUnknown, 200, float64(200) * 100 / 600},
	}
	for i, want := range wantMethods {
		got := view.Methods[i]
		if got.Method != want.method || got.ObservedWatchSeconds != want.seconds || got.SharePercent != want.share {
			t.Fatalf("method %d = %#v, want %#v", i, got, want)
		}
	}
	if view.Methods[2].Sessions != 2 {
		t.Fatalf("unknown sessions = %d, want 2", view.Methods[2].Sessions)
	}
	if len(view.Devices) != 2 || view.Devices[0].DeviceName != "TV" || view.Devices[0].ObservedWatchSeconds != 400 || view.Devices[0].Sessions != 2 {
		t.Fatalf("devices = %#v", view.Devices)
	}
	if len(view.Users) != 2 || view.Users[0].UserID != "u1" || view.Users[0].TranscodedSeconds != 300 || view.Users[0].ObservedWatchSeconds != 400 {
		t.Fatalf("users = %#v", view.Users)
	}
}

func TestPlaybackEmptyIsNonNil(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	view, err := newTestService(newServiceTestStore(now), now).Playback(context.Background(), rangeReq("7d"))
	if err != nil {
		t.Fatalf("Playback: %v", err)
	}
	if view.Methods == nil || view.Devices == nil || view.Users == nil {
		t.Fatalf("empty playback = %#v", view)
	}
}

func TestUserDetailSummarizesOneUser(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.users = []UserPlays{
		{UserID: "u1", UserName: "Alice"},
		{UserID: "u2", UserName: "Bob"},
	}
	// Toronto is UTC-5 in December: 06:00Z is 01:00 local, 03:00Z is 22:00 the
	// previous local day.
	store.plays = []Play{
		{ID: "p3", UserID: "u1", ItemID: "i1", StartAt: time.Date(2026, 12, 6, 6, 0, 0, 0, time.UTC)},
		{ID: "p2", UserID: "u1", ItemID: "i1", StartAt: time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)},
		{ID: "p1", UserID: "u1", ItemID: "i1", StartAt: time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)},
		{ID: "other", UserID: "u2", ItemID: "i2", StartAt: time.Date(2026, 12, 6, 5, 0, 0, 0, time.UTC)},
	}
	store.sessions = []SessionStat{
		{SessionKey: "s1", UserID: "u1", UserName: "Alice", DeviceName: "TV", ClientName: "Jellyfin", PlayMethod: "Transcode", ObservedSeconds: 120},
		{SessionKey: "s2", UserID: "u1", UserName: "Alice", DeviceName: "TV", ClientName: "Jellyfin", PlayMethod: "DirectPlay", ObservedSeconds: 60},
	}
	store.genres = GenrePlayCounts{Genres: []GenrePlays{{Genre: "Drama", Plays: 2}}, TotalPlays: 3}
	store.series = []SeriesPlays{{Name: "Show", Plays: 2}}
	store.userRecent = []ActivityRow{{ID: "recent", Type: EventPlaybackStart}}

	view, err := newTestService(store, now).UserDetail(context.Background(), "u1", rangeReq("7d"))
	if err != nil {
		t.Fatalf("UserDetail: %v", err)
	}
	if view.UserID != "u1" || view.UserName != "Alice" || view.Range != "7d" {
		t.Fatalf("identity = %#v", view)
	}
	if view.Plays != 3 || view.ObservedWatchSeconds != 180 || view.ActiveDays != 3 {
		t.Fatalf("metrics = plays %d watched %d days %d", view.Plays, view.ObservedWatchSeconds, view.ActiveDays)
	}
	if view.PeakHour == nil || *view.PeakHour != 22 {
		t.Fatalf("peak hour = %v", view.PeakHour)
	}
	wantLast := time.Date(2026, 12, 6, 6, 0, 0, 0, time.UTC)
	if view.LastWatchedAt == nil || !view.LastWatchedAt.Equal(wantLast) {
		t.Fatalf("last watched = %v", view.LastWatchedAt)
	}
	if len(view.Devices) != 1 || view.Devices[0].Sessions != 2 || view.Devices[0].ObservedWatchSeconds != 180 {
		t.Fatalf("devices = %#v", view.Devices)
	}
	if len(view.PlayMethods) != 2 || len(view.Series) != 1 || len(view.Genres) != 1 || len(view.RecentActivity) != 1 {
		t.Fatalf("detail lists = %#v", view)
	}
	if store.lastUserID != "u1" {
		t.Fatalf("user filter passed = %q", store.lastUserID)
	}
}

func TestUserDetailUnknownUser(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	_, err := newTestService(newServiceTestStore(now), now).UserDetail(context.Background(), "ghost", rangeReq("7d"))
	if !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("error = %v, want ErrUserNotFound", err)
	}
}

func TestUserDetailEmptyListsAreNonNil(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.users = []UserPlays{{UserID: "u1", UserName: "Alice"}}

	view, err := newTestService(store, now).UserDetail(context.Background(), "u1", rangeReq("7d"))
	if err != nil {
		t.Fatalf("UserDetail: %v", err)
	}
	if view.Series == nil || view.Genres == nil || view.Devices == nil || view.PlayMethods == nil || view.RecentActivity == nil {
		t.Fatalf("empty lists = %#v", view)
	}
	if view.PeakHour != nil || view.LastWatchedAt != nil {
		t.Fatalf("empty pointers = peak %v last %v", view.PeakHour, view.LastWatchedAt)
	}
	if view.Plays != 0 || view.ObservedWatchSeconds != 0 || view.ActiveDays != 0 {
		t.Fatalf("empty metrics = %#v", view)
	}
}

func int64Ptr(value int64) *int64 { return &value }

func TestTopTitles(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.plays = []Play{
		// Episodes of one series from two viewers. Note the plays carry no
		// ObservedSeconds: in the real store a matched live session merges
		// onto the activity row and the live play is dropped, so seconds
		// must come from the sample-clipped per-title sums (titleSeconds).
		{ID: "1", UserID: "u1", ItemID: "ep1", ItemName: "Pilot", ItemType: "Episode", SeriesID: "s1", SeriesName: "Example Show"},
		{ID: "2", UserID: "u2", ItemID: "ep2", ItemName: "Second", ItemType: "Episode", SeriesID: "s1", SeriesName: "Example Show"},
		{ID: "3", UserID: "u1", ItemID: "ep3", ItemName: "Third", ItemType: "Episode", SeriesID: "s1", SeriesName: "Example Show"},
		// A movie watched twice by the same viewer: plays 2, viewers 1.
		{ID: "4", UserID: "u2", ItemID: "m1", ItemName: "Example Film", ItemType: "Movie"},
		{ID: "5", UserID: "u2", ItemID: "m1", ItemName: "Example Film", ItemType: "Movie"},
		// Removed from the catalog: counted in the total, never ranked.
		{ID: "6", UserID: "u1", ItemID: "gone", ItemName: "", ItemType: ""},
		// Series row not synced: series id but no series name to rank under.
		{ID: "7", UserID: "u1", ItemID: "ep9", ItemName: "Orphan Episode", ItemType: "Episode", SeriesID: "s2"},
	}
	store.titleSeconds = map[string]int64{"s1": 4500}

	view, err := newTestService(store, now).TopTitles(context.Background(), rangeReq("7d"))
	if err != nil {
		t.Fatalf("TopTitles: %v", err)
	}
	if view.Range != "7d" || view.TotalPlays != 7 {
		t.Fatalf("report = %#v", view)
	}
	if len(view.Titles) != 2 {
		t.Fatalf("titles = %#v, want series + film only", view.Titles)
	}
	show := view.Titles[0]
	if show.ID != "s1" || show.Name != "Example Show" || show.SeriesID != "s1" ||
		show.ItemType != "Series" || show.Plays != 3 || show.UniqueViewers != 2 {
		t.Fatalf("show row = %#v", show)
	}
	if show.ObservedWatchSeconds == nil || *show.ObservedWatchSeconds != 4500 {
		t.Fatalf("show observed = %v, want 4500", show.ObservedWatchSeconds)
	}
	film := view.Titles[1]
	if film.ID != "m1" || film.Name != "Example Film" || film.ItemType != "Movie" ||
		film.Plays != 2 || film.UniqueViewers != 1 || film.SeriesID != "" {
		t.Fatalf("film row = %#v", film)
	}
}

func TestInvalidRangeRejectedBeforeStorageRead(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.err = errors.New("database down")

	// A client error must surface as itself even when storage would fail:
	// validation runs before the persisted context is loaded.
	if _, err := newTestService(store, now).Overview(context.Background(), rangeReq("1y")); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("error = %v, want ErrInvalidRange", err)
	}
	badPair := RangeRequest{From: "2026-11-01T00:00:00Z"}
	if _, err := newTestService(store, now).Overview(context.Background(), badPair); !errors.Is(err, ErrInvalidWindow) {
		t.Fatalf("error = %v, want ErrInvalidWindow", err)
	}
}

func TestTopTitlesNoWatchTimeTracked(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	delete(store.settings, SettingTrackingStartedAt)
	store.state.OldestEntryAt = nil
	store.plays = []Play{
		{ID: "1", UserID: "u1", ItemID: "m1", ItemName: "Example Film", ItemType: "Movie"},
	}

	view, err := newTestService(store, now).TopTitles(context.Background(), rangeReq("7d"))
	if err != nil {
		t.Fatalf("TopTitles: %v", err)
	}
	if view.Coverage.WatchTimeStatus != WatchNotTracked {
		t.Fatalf("coverage = %#v, want not_tracked", view.Coverage)
	}
	if len(view.Titles) != 1 || view.Titles[0].ObservedWatchSeconds != nil {
		t.Fatalf("titles = %#v, want observed nil", view.Titles)
	}
}

func TestOverviewPreviousPeriodAndCustomWindow(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := newServiceTestStore(now)
	store.filterPlays = true
	store.plays = []Play{
		{ID: "cur1", StartAt: now.AddDate(0, 0, -1)},
		{ID: "cur2", StartAt: now.AddDate(0, 0, -2)},
		{ID: "prev1", StartAt: now.AddDate(0, 0, -31)},
	}
	store.viewers = 2
	store.watched = 3600

	service := newTestService(store, now)
	view, err := service.Overview(context.Background(), rangeReq("30d"))
	if err != nil {
		t.Fatalf("Overview: %v", err)
	}
	if view.Plays != 2 {
		t.Fatalf("plays = %d, want 2 in the current window", view.Plays)
	}
	if view.Previous == nil {
		t.Fatal("previous = nil, want the prior 30d window")
	}
	if view.Previous.Plays != 1 {
		t.Fatalf("previous plays = %d, want 1", view.Previous.Plays)
	}
	if want := now.AddDate(0, 0, -30); !view.Previous.To.Equal(want) ||
		!view.Previous.From.Equal(want.AddDate(0, 0, -30)) {
		t.Fatalf("previous window = %+v, want [%v, %v)", view.Previous, want.AddDate(0, 0, -30), want)
	}

	// A custom from/to pair overrides the preset and labels itself custom.
	custom := RangeRequest{Range: "7d", From: "2026-11-01T00:00:00Z", To: "2026-12-01T00:00:00Z"}
	view, err = service.Overview(context.Background(), custom)
	if err != nil {
		t.Fatalf("Overview custom: %v", err)
	}
	if view.Range != string(RangeCustom) {
		t.Fatalf("range = %q, want custom", view.Range)
	}
	// Only prev1 (2026-11-05) falls inside the custom November window.
	if view.Plays != 1 {
		t.Fatalf("custom plays = %d, want 1", view.Plays)
	}

	// All-time has no previous period to compare against.
	view, err = service.Overview(context.Background(), rangeReq("all"))
	if err != nil {
		t.Fatalf("Overview all: %v", err)
	}
	if view.Previous != nil {
		t.Fatalf("previous = %#v, want nil for all-time", view.Previous)
	}
}

func TestOverviewPreviousNeedsFullCoverage(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	overview := func(oldest, tracking time.Time) Overview {
		t.Helper()
		store := newServiceTestStore(now)
		store.watched = 3600
		store.state.OldestEntryAt = &oldest
		store.settings[SettingTrackingStartedAt] = tracking.Format(time.RFC3339)
		view, err := newTestService(store, now).Overview(context.Background(), rangeReq("30d"))
		if err != nil {
			t.Fatalf("Overview: %v", err)
		}
		return view
	}
	daysAgo := func(days int) time.Time { return now.AddDate(0, 0, -days) }

	if view := overview(daysAgo(45), daysAgo(45)); view.Previous != nil {
		t.Fatalf("previous = %#v, want nil when history starts inside it", view.Previous)
	}
	if view := overview(daysAgo(90), daysAgo(45)); view.Previous == nil || view.Previous.ObservedWatchSeconds != nil {
		t.Fatalf("previous = %#v, want plays without watch time", view.Previous)
	}
	if view := overview(daysAgo(90), daysAgo(60)); view.Previous == nil || view.Previous.ObservedWatchSeconds == nil {
		t.Fatalf("previous = %#v, want watch time when fully tracked", view.Previous)
	}
}
