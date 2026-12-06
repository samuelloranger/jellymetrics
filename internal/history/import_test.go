package history

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// fakeStore implements only the ports.Store surface the importer uses. Every
// other method panics through the nil embedded interface, which keeps a test
// from accidentally depending on unowned behaviour.
type fakeStore struct {
	ports.Store

	mu       sync.Mutex
	settings map[string]string
	entries  map[string]ports.ActivityEntry
	order    []string
	state    ports.HistoryImportState
	hasState bool
	gaps     []ports.HistoryGap
	failSave bool
	failIns  bool
}

func newFakeStore() *fakeStore {
	return &fakeStore{settings: map[string]string{}, entries: map[string]ports.ActivityEntry{}}
}

func (f *fakeStore) GetSetting(_ context.Context, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.settings[key]
	if !ok {
		return "", ports.ErrNotFound
	}
	return v, nil
}

func (f *fakeStore) SetSetting(_ context.Context, key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settings[key] = value
	return nil
}

func (f *fakeStore) InsertActivityEntries(_ context.Context, entries []ports.ActivityEntry) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failIns {
		return 0, errors.New("insert exploded")
	}
	var inserted int64
	for _, e := range entries {
		if _, ok := f.entries[e.SourceKey]; ok {
			continue
		}
		f.entries[e.SourceKey] = e
		f.order = append(f.order, e.SourceKey)
		inserted++
	}
	return inserted, nil
}

func (f *fakeStore) GetHistoryImportState(context.Context) (ports.HistoryImportState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.hasState {
		return ports.HistoryImportState{}, ports.ErrNotFound
	}
	return f.state, nil
}

func (f *fakeStore) SaveHistoryImportState(_ context.Context, state ports.HistoryImportState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSave {
		return errors.New("save exploded")
	}
	f.state = state
	f.hasState = true
	return nil
}

func (f *fakeStore) InsertHistoryGap(_ context.Context, gap ports.HistoryGap) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gaps = append(f.gaps, gap)
	return nil
}

func (f *fakeStore) setState(t *testing.T, state ports.HistoryImportState) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = state
	f.hasState = true
}

func (f *fakeStore) entryCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.entries)
}

// memSource reproduces Jellyfin's activity-log query semantics over an
// in-memory log: inclusive date window, date sort, startIndex/limit paging.
type memSource struct {
	mu      sync.Mutex
	entries []jellyfin.ActivityEntry
	queries []jellyfin.ActivityQuery
	failAt  int // 1-based call number to fail on; 0 disables
	calls   int
	err     error
	// hook runs before each query is answered, outside the source lock. It lets
	// a test trigger a concurrent operation at a precise point of a walk.
	hook func(q jellyfin.ActivityQuery)
}

func (m *memSource) ActivityLogEntries(_ context.Context, q jellyfin.ActivityQuery) (jellyfin.ActivityPage, error) {
	if m.hook != nil {
		m.hook(q)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	m.queries = append(m.queries, q)
	if m.err != nil {
		return jellyfin.ActivityPage{}, m.err
	}
	if m.failAt > 0 && m.calls == m.failAt {
		return jellyfin.ActivityPage{}, fmt.Errorf("jellyfin: simulated failure on call %d", m.calls)
	}

	window := make([]jellyfin.ActivityEntry, 0, len(m.entries))
	for _, e := range m.entries {
		if !q.MinDate.IsZero() && e.Date.Before(q.MinDate) {
			continue
		}
		if !q.MaxDate.IsZero() && e.Date.After(q.MaxDate) {
			continue
		}
		window = append(window, e)
	}
	sort.SliceStable(window, func(a, b int) bool {
		if q.Ascending {
			return window[a].Date.Before(window[b].Date)
		}
		return window[a].Date.After(window[b].Date)
	})

	total := len(window)
	start := q.StartIndex
	if start > total {
		start = total
	}
	end := start + q.Limit
	if end > total {
		end = total
	}
	items := append([]jellyfin.ActivityEntry(nil), window[start:end]...)
	return jellyfin.ActivityPage{Items: items, TotalRecordCount: total, StartIndex: q.StartIndex}, nil
}

func (m *memSource) lastQuery(t *testing.T) jellyfin.ActivityQuery {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.queries) == 0 {
		t.Fatal("no query recorded")
	}
	return m.queries[len(m.queries)-1]
}

var baseTime = time.Date(2025, 7, 12, 20, 0, 0, 0, time.UTC)

func at(offset time.Duration) time.Time { return baseTime.Add(offset) }

func entry(id int64, typ, user, item string, when time.Time) jellyfin.ActivityEntry {
	return jellyfin.ActivityEntry{ID: id, Type: typ, UserID: user, ItemID: item, Date: when, Name: typ}
}

func testImporter(store ports.Store, src ActivitySource, pageSize int) *Importer {
	return &Importer{
		Store:    store,
		Source:   src,
		Now:      func() time.Time { return baseTime },
		PageSize: pageSize,
	}
}

func TestBackfillImportsWholeLogAndCompletes(t *testing.T) {
	// Two plays (start+stop each) plus a system event. The stops and starts must
	// survive as separate rows: pairing them would invent duration.
	items := []jellyfin.ActivityEntry{
		entry(6, "playback.stop", "user-a", "item-1", at(0)),
		entry(5, "playback.start", "user-a", "item-1", at(-30*time.Minute)),
		entry(4, "library.new", "", "item-2", at(-90*time.Minute)),
		entry(3, "playback.stop", "user-b", "item-3", at(-24*time.Hour)),
		entry(2, "playback.start", "user-b", "item-3", at(-24*time.Hour-5*time.Minute)),
		entry(1, "session.start", "user-a", "", at(-48*time.Hour)),
	}
	store := newFakeStore()
	src := &memSource{entries: items}
	imp := testImporter(store, src, 2)

	res, err := imp.Backfill(context.Background())
	if err != nil {
		t.Fatalf("Backfill: %v", err)
	}
	if !res.Complete || res.Status != StatusComplete {
		t.Fatalf("result = %+v, want complete", res)
	}
	if res.Fetched != 6 || res.Inserted != 6 {
		t.Fatalf("fetched/inserted = %d/%d, want 6/6", res.Fetched, res.Inserted)
	}
	if store.entryCount() != 6 {
		t.Fatalf("stored %d entries, want 6", store.entryCount())
	}
	if res.Oldest == nil || !res.Oldest.Equal(items[5].Date) {
		t.Fatalf("oldest = %v, want %s", res.Oldest, items[5].Date)
	}
	if res.Newest == nil || !res.Newest.Equal(items[0].Date) {
		t.Fatalf("newest = %v, want %s", res.Newest, items[0].Date)
	}

	state := store.state
	if state.Status != StatusComplete || state.ImportedCount != 6 {
		t.Fatalf("state = %+v", state)
	}
	if state.Cursor == "" {
		t.Fatal("completed import must keep a checkpoint so re-runs are cheap")
	}
	if state.LastError != "" {
		t.Fatalf("last error = %q", state.LastError)
	}

	// One play produced two rows with distinct keys and no duration anywhere.
	var stops, starts int
	for _, e := range store.entries {
		if !e.OccurredAt.Equal(e.OccurredAt.UTC()) {
			t.Fatalf("occurred_at not UTC: %v", e.OccurredAt)
		}
		switch e.Type {
		case "playback.stop":
			stops++
		case "playback.start":
			starts++
		}
	}
	if stops != 2 || starts != 2 {
		t.Fatalf("stops/starts = %d/%d, want 2/2", stops, starts)
	}
	if _, ok := store.entries["activity:5"]; !ok {
		t.Fatal("playback.start 5 missing")
	}
	if _, ok := store.entries["activity:6"]; !ok {
		t.Fatal("playback.stop 6 missing")
	}

	// Pages must be requested newest-first, with maxDate only after page one.
	for n, q := range src.queries {
		if q.Ascending {
			t.Fatalf("query %d ascending, want descending", n)
		}
		if q.Limit != 2 {
			t.Fatalf("query %d limit = %d, want 2", n, q.Limit)
		}
	}
	if !src.queries[0].MaxDate.IsZero() {
		t.Fatalf("first page must be unbounded, got maxDate %s", src.queries[0].MaxDate)
	}
}

func TestBackfillIsIdempotent(t *testing.T) {
	items := []jellyfin.ActivityEntry{
		entry(3, "playback.stop", "user-a", "item-1", at(0)),
		entry(2, "playback.start", "user-a", "item-1", at(-time.Minute)),
		entry(1, "playback.start", "user-a", "item-1", at(-time.Hour)),
	}
	store := newFakeStore()
	src := &memSource{entries: items}
	imp := testImporter(store, src, 2)

	if _, err := imp.Backfill(context.Background()); err != nil {
		t.Fatalf("first Backfill: %v", err)
	}
	second, err := imp.Backfill(context.Background())
	if err != nil {
		t.Fatalf("second Backfill: %v", err)
	}
	if second.Inserted != 0 {
		t.Fatalf("second run inserted %d rows, want 0", second.Inserted)
	}
	if store.entryCount() != 3 {
		t.Fatalf("stored %d entries, want 3", store.entryCount())
	}
	if !second.Complete {
		t.Fatal("second run must still report complete")
	}
	if store.state.ImportedCount != 3 {
		t.Fatalf("imported count drifted to %d", store.state.ImportedCount)
	}
}

func TestBackfillResumesAfterFailure(t *testing.T) {
	items := []jellyfin.ActivityEntry{
		entry(5, "playback.stop", "user-a", "item-1", at(0)),
		entry(4, "playback.start", "user-a", "item-1", at(-time.Minute)),
		entry(3, "playback.stop", "user-b", "item-2", at(-time.Hour)),
		entry(2, "playback.start", "user-b", "item-2", at(-2*time.Hour)),
		entry(1, "session.start", "user-b", "", at(-3*time.Hour)),
	}
	store := newFakeStore()
	// Fail on the third page, after two pages have been imported and saved.
	src := &memSource{entries: items, failAt: 3}
	imp := testImporter(store, src, 2)

	if _, err := imp.Backfill(context.Background()); err == nil {
		t.Fatal("want error from failed page")
	}
	if store.state.Status != StatusFailed {
		t.Fatalf("status = %q, want failed", store.state.Status)
	}
	if store.state.LastError == "" {
		t.Fatal("failure must be recorded on the import state")
	}
	if store.entryCount() != 4 {
		t.Fatalf("stored %d entries after failure, want 4", store.entryCount())
	}
	checkpoint, err := decodeCheckpoint(store.state.Cursor)
	if err != nil {
		t.Fatalf("decode checkpoint: %v", err)
	}
	if checkpoint.Date.IsZero() {
		t.Fatal("failed run must persist a usable checkpoint")
	}

	// Restart with a healthy server: the walk continues from the checkpoint.
	resumeSrc := &memSource{entries: items}
	resumeImp := testImporter(store, resumeSrc, 2)
	res, err := resumeImp.Backfill(context.Background())
	if err != nil {
		t.Fatalf("resume Backfill: %v", err)
	}
	if !res.Resumed {
		t.Fatal("resumed run must report Resumed")
	}
	if res.Inserted != 1 {
		t.Fatalf("resumed run inserted %d rows, want 1", res.Inserted)
	}
	if store.entryCount() != 5 {
		t.Fatalf("stored %d entries after resume, want 5", store.entryCount())
	}
	if !res.Complete || store.state.Status != StatusComplete {
		t.Fatalf("resume did not complete: %+v", res)
	}
	if store.state.LastError != "" {
		t.Fatalf("last error kept after success: %q", store.state.LastError)
	}
}

func TestBackfillHandlesTiedTimestamps(t *testing.T) {
	// Three entries share one instant and the page size is two, so the walk has
	// to page inside a single timestamp without skipping or stalling.
	tied := at(-time.Hour)
	items := []jellyfin.ActivityEntry{
		entry(5, "playback.stop", "user-a", "item-1", at(0)),
		entry(4, "playback.stop", "user-b", "item-2", tied),
		entry(3, "playback.stop", "user-c", "item-3", tied),
		entry(2, "playback.stop", "user-d", "item-4", tied),
		entry(1, "playback.start", "user-e", "item-5", at(-2*time.Hour)),
	}
	store := newFakeStore()
	src := &memSource{entries: items}
	imp := testImporter(store, src, 2)

	res, err := imp.Backfill(context.Background())
	if err != nil {
		t.Fatalf("Backfill: %v", err)
	}
	if res.Inserted != 5 || store.entryCount() != 5 {
		t.Fatalf("inserted %d, stored %d, want 5", res.Inserted, store.entryCount())
	}
	for _, id := range []int64{1, 2, 3, 4, 5} {
		if _, ok := store.entries[fmt.Sprintf("activity:%d", id)]; !ok {
			t.Fatalf("entry %d was skipped by tied-timestamp paging", id)
		}
	}
	if len(src.queries) > 6 {
		t.Fatalf("paging took %d requests, expected a short walk", len(src.queries))
	}
}

func TestEntriesToRowsCanonicalizesJellyfinTypes(t *testing.T) {
	at := baseTime
	rows := entriesToRows([]jellyfin.ActivityEntry{
		{ID: 1, Type: "VideoPlayback", Date: at},
		{ID: 2, Type: "VideoPlaybackStopped", Date: at.Add(time.Minute)},
		{ID: 3, Type: "SessionStarted", Date: at},
		{ID: 4, Type: "playback.start", Date: at},
	})
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	want := []string{"playback.start", "playback.stop", "SessionStarted", "playback.start"}
	for i, row := range rows {
		if row.Type != want[i] {
			t.Fatalf("row %d type = %q, want %q", i, row.Type, want[i])
		}
	}
}

func TestPollOverlapNeverDoubleCounts(t *testing.T) {
	now := baseTime
	old := entry(10, "playback.start", "user-a", "item-1", now.Add(-8*time.Minute))
	fresh := entry(11, "playback.start", "user-b", "item-2", now.Add(-time.Minute))
	lastPoll := now.Add(-5 * time.Minute)

	store := newFakeStore()
	// The overlap row was already imported by the previous poll.
	store.entries[SourceKey(old)] = ports.ActivityEntry{
		SourceKey: SourceKey(old), Type: old.Type, UserID: old.UserID, ItemID: old.ItemID, OccurredAt: old.Date,
	}
	store.setState(t, ports.HistoryImportState{
		Status:        StatusComplete,
		ImportedCount: 1,
		LastPolledAt:  &lastPoll,
		OldestEntryAt: &old.Date,
		NewestEntryAt: &old.Date,
	})
	src := &memSource{entries: []jellyfin.ActivityEntry{old, fresh}}
	imp := testImporter(store, src, 200)

	res, err := imp.Poll(context.Background())
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if res.Fetched != 2 {
		t.Fatalf("fetched %d, want the 10-minute overlap plus the new row", res.Fetched)
	}
	if res.Inserted != 1 {
		t.Fatalf("inserted %d, want 1 (overlap row already stored)", res.Inserted)
	}
	if store.entryCount() != 2 {
		t.Fatalf("stored %d, want 2", store.entryCount())
	}
	if res.Status != StatusComplete || !res.Complete {
		t.Fatalf("poll clobbered import status: %+v", res)
	}
	if store.state.Status != StatusComplete {
		t.Fatalf("state status = %q, want complete", store.state.Status)
	}

	q := src.lastQuery(t)
	if !q.Ascending {
		t.Fatal("poll must walk the window oldest first")
	}
	if want := lastPoll.Add(-PollOverlap); !q.MinDate.Equal(want) {
		t.Fatalf("minDate = %s, want %s (10-minute overlap)", q.MinDate, want)
	}
	if !q.MaxDate.Equal(now) {
		t.Fatalf("maxDate = %s, want %s", q.MaxDate, now)
	}

	if got := store.settings[ActivityPollWatermarkKey]; got != "2025-07-12T20:00:00Z" {
		t.Fatalf("%s = %q", ActivityPollWatermarkKey, got)
	}
	if store.state.LastPolledAt == nil || !store.state.LastPolledAt.Equal(now) {
		t.Fatalf("last polled = %v, want %s", store.state.LastPolledAt, now)
	}
	if store.state.NewestEntryAt == nil || !store.state.NewestEntryAt.Equal(fresh.Date) {
		t.Fatalf("newest = %v, want %s", store.state.NewestEntryAt, fresh.Date)
	}
}

func TestPollFirstRunUsesOverlapWindow(t *testing.T) {
	store := newFakeStore()
	src := &memSource{}
	imp := testImporter(store, src, 200)

	res, err := imp.Poll(context.Background())
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if res.Status != StatusNotStarted {
		t.Fatalf("status = %q, want not_started (poll must not claim an import)", res.Status)
	}
	q := src.lastQuery(t)
	if want := baseTime.Add(-2 * PollOverlap); !q.MinDate.Equal(want) {
		t.Fatalf("minDate = %s, want %s", q.MinDate, want)
	}
	if store.state.Status != StatusNotStarted {
		t.Fatalf("state status = %q", store.state.Status)
	}
}

func TestPollFailureDoesNotUncompleteImport(t *testing.T) {
	lastPoll := baseTime.Add(-5 * time.Minute)
	store := newFakeStore()
	store.setState(t, ports.HistoryImportState{Status: StatusComplete, LastPolledAt: &lastPoll})
	src := &memSource{err: errSimulated}
	imp := testImporter(store, src, 200)

	if _, err := imp.Poll(context.Background()); err == nil {
		t.Fatal("want error")
	}
	if store.state.Status != StatusComplete {
		t.Fatalf("status = %q, want complete", store.state.Status)
	}
	if store.state.LastError == "" {
		t.Fatal("poll failure must be recorded")
	}
	if store.state.LastPolledAt == nil || !store.state.LastPolledAt.Equal(lastPoll) {
		t.Fatal("failed poll must not advance the watermark")
	}
}

var errSimulated = errors.New("simulated source failure")

func TestResumedImportRecordsPrunedGap(t *testing.T) {
	// The checkpoint points at a window Jellyfin no longer retains: the log now
	// starts a week later, so everything in between is unrecoverable.
	cursorDate := at(-30 * 24 * time.Hour)
	store := newFakeStore()
	store.setState(t, ports.HistoryImportState{Status: StatusRunning, Cursor: encodeCheckpoint(checkpoint{Date: cursorDate})})
	retained := at(-7 * 24 * time.Hour)
	src := &memSource{entries: []jellyfin.ActivityEntry{
		entry(2, "playback.start", "user-a", "item-1", retained),
		entry(1, "playback.stop", "user-a", "item-1", retained.Add(time.Hour)),
	}}
	imp := testImporter(store, src, 200)

	res, err := imp.Backfill(context.Background())
	if err != nil {
		t.Fatalf("Backfill: %v", err)
	}
	if res.Inserted != 0 {
		t.Fatalf("inserted %d, want 0 (everything left is newer than the checkpoint)", res.Inserted)
	}
	if len(res.Gaps) != 1 || len(store.gaps) != 1 {
		t.Fatalf("gaps = %+v / %+v, want one recorded gap", res.Gaps, store.gaps)
	}
	gap := store.gaps[0]
	if gap.Reason != GapPrunedBeforeImport {
		t.Fatalf("gap reason = %q", gap.Reason)
	}
	if !gap.FromAt.Equal(cursorDate) || !gap.ToAt.Equal(retained) {
		t.Fatalf("gap = %s..%s, want %s..%s", gap.FromAt, gap.ToAt, cursorDate, retained)
	}
}

func TestPollAfterLongDowntimeRecordsPrunedGap(t *testing.T) {
	lastPoll := baseTime.Add(-3 * 24 * time.Hour)
	store := newFakeStore()
	store.setState(t, ports.HistoryImportState{Status: StatusComplete, LastPolledAt: &lastPoll})
	retained := baseTime.Add(-2 * time.Hour)
	src := &memSource{entries: []jellyfin.ActivityEntry{
		entry(1, "playback.start", "user-a", "item-1", retained),
	}}
	imp := testImporter(store, src, 200)

	res, err := imp.Poll(context.Background())
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if len(store.gaps) != 1 {
		t.Fatalf("gaps = %+v, want one", store.gaps)
	}
	if got := store.gaps[0]; got.Reason != GapPrunedBeforePoll || !got.FromAt.Equal(lastPoll) || !got.ToAt.Equal(retained) {
		t.Fatalf("gap = %+v", got)
	}
	if len(res.Gaps) != 1 {
		t.Fatalf("result gaps = %+v", res.Gaps)
	}
}

func TestPollAfterDowntimeWithoutPruningRecordsNoGap(t *testing.T) {
	lastPoll := baseTime.Add(-3 * 24 * time.Hour)
	store := newFakeStore()
	store.setState(t, ports.HistoryImportState{Status: StatusComplete, LastPolledAt: &lastPoll})
	// Jellyfin still retains entries from before the watermark, so no history was
	// lost while the app was off.
	src := &memSource{entries: []jellyfin.ActivityEntry{
		entry(2, "playback.start", "user-a", "item-1", lastPoll.Add(-4*time.Hour)),
		entry(1, "playback.start", "user-b", "item-2", baseTime.Add(-time.Hour)),
	}}
	imp := testImporter(store, src, 200)

	if _, err := imp.Poll(context.Background()); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if len(store.gaps) != 0 {
		t.Fatalf("gaps = %+v, want none", store.gaps)
	}
}

func TestSourceKeyIsStable(t *testing.T) {
	withID := entry(42, "playback.start", "user-a", "item-1", baseTime)
	if got, want := SourceKey(withID), "activity:42"; got != want {
		t.Fatalf("SourceKey = %q, want %q", got, want)
	}

	noID := entry(0, "playback.start", "user-a", "item-1", baseTime)
	first := SourceKey(noID)
	if first == "" || first == "activity:0" {
		t.Fatalf("fallback key = %q", first)
	}
	if second := SourceKey(noID); second != first {
		t.Fatalf("fallback key not stable: %q vs %q", first, second)
	}
	other := noID
	other.Date = baseTime.Add(time.Nanosecond)
	if SourceKey(other) == first {
		t.Fatal("fallback key must include the instant")
	}
	if SourceKey(noID) == SourceKey(withID) {
		t.Fatal("fallback key collides with numeric-id key")
	}
}

// TestFixtureBackfill drives the real client against the sanitized 12.4.0
// fixtures, proving PascalCase decoding, query shape and the walk together.
func TestFixtureBackfill(t *testing.T) {
	fixtures := map[string][]byte{
		"page1": readTestdata(t, "activity_log_page1.json"),
		"page2": readTestdata(t, "activity_log_page2.json"),
		"empty": readTestdata(t, "activity_log_empty.json"),
	}
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if got := r.Header.Get("Authorization"); got != `MediaBrowser Token="fixture-key"` {
			t.Errorf("Authorization = %q", got)
		}
		q := r.URL.Query()
		switch requests {
		case 1:
			if _, ok := q["maxDate"]; ok {
				t.Errorf("first page must be unbounded: %s", r.URL.RawQuery)
			}
			_, _ = w.Write(fixtures["page1"])
		case 2:
			if got := q.Get("maxDate"); got != "2025-07-12T19:00:00Z" {
				t.Errorf("maxDate = %q", got)
			}
			if got := q.Get("startIndex"); got != "1" {
				t.Errorf("startIndex = %q, want 1 (the boundary instant was already read)", got)
			}
			_, _ = w.Write(fixtures["page2"])
		case 3:
			if got := q.Get("maxDate"); got != "2025-07-10T08:00:00Z" {
				t.Errorf("maxDate = %q", got)
			}
			if got := q.Get("startIndex"); got != "1" {
				t.Errorf("startIndex = %q", got)
			}
			_, _ = w.Write(fixtures["empty"])
		default:
			t.Errorf("unexpected request %d: %s", requests, r.URL)
		}
	}))
	t.Cleanup(srv.Close)

	client, err := jellyfin.NewClient(jellyfin.Config{BaseURL: srv.URL, APIKey: "fixture-key"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	store := newFakeStore()
	imp := testImporter(store, client, 3)

	res, err := imp.Backfill(context.Background())
	if err != nil {
		t.Fatalf("Backfill: %v", err)
	}
	if requests != 3 {
		t.Fatalf("requests = %d, want 3", requests)
	}
	if res.Inserted != 6 || store.entryCount() != 6 {
		t.Fatalf("inserted %d, stored %d, want 6", res.Inserted, store.entryCount())
	}
	// The hidden user's plays and the system rows survive the import.
	for _, key := range []string{"activity:9001", "activity:9002", "activity:9003", "activity:9004", "activity:9005", "activity:9006"} {
		if _, ok := store.entries[key]; !ok {
			t.Fatalf("missing %s", key)
		}
	}
	if got := store.entries["activity:9003"].UserID; got != "8f0c0d00-3333-4333-8333-00000000000b" {
		t.Fatalf("hidden user row = %q", got)
	}
	if got := store.entries["activity:9001"].OccurredAt; !got.Equal(time.Date(2025, 7, 10, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("row instant = %s", got)
	}
	if store.state.OldestEntryAt == nil || !store.state.OldestEntryAt.Equal(time.Date(2025, 7, 10, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("oldest = %v", store.state.OldestEntryAt)
	}
	if store.state.NewestEntryAt == nil || !store.state.NewestEntryAt.Equal(time.Date(2025, 7, 12, 21, 42, 11, 123456700, time.UTC)) {
		t.Fatalf("newest = %v", store.state.NewestEntryAt)
	}
}

func TestBackfillPageGuardDoesNotClaimComplete(t *testing.T) {
	// A walk that stops on the page guard has not reached the end of the log;
	// reporting complete would silently drop the rest of the history.
	var items []jellyfin.ActivityEntry
	for id := int64(1); id <= 4; id++ {
		items = append(items, entry(id, "playback.start", "user-a", "item-1", at(-time.Duration(id)*time.Hour)))
	}
	store := newFakeStore()
	src := &memSource{entries: items}
	imp := testImporter(store, src, 2)
	imp.MaxPages = 1

	if _, err := imp.Backfill(context.Background()); err == nil {
		t.Fatal("want an error when the page guard is hit")
	}
	if store.state.Status != StatusFailed {
		t.Fatalf("status = %q, want failed", store.state.Status)
	}
	if store.state.LastError == "" {
		t.Fatal("guard failure must be recorded")
	}
	if store.entryCount() != 2 {
		t.Fatalf("stored %d entries, want the first page only", store.entryCount())
	}

	// The checkpoint lets the next run finish the job.
	imp.MaxPages = 0
	res, err := imp.Backfill(context.Background())
	if err != nil {
		t.Fatalf("resume Backfill: %v", err)
	}
	if !res.Complete || store.entryCount() != 4 {
		t.Fatalf("resume = %+v, stored %d", res, store.entryCount())
	}
}

func TestPollPageGuardKeepsWatermark(t *testing.T) {
	lastPoll := baseTime.Add(-5 * time.Minute)
	store := newFakeStore()
	store.setState(t, ports.HistoryImportState{Status: StatusComplete, LastPolledAt: &lastPoll})
	var items []jellyfin.ActivityEntry
	for id := int64(1); id <= 3; id++ {
		items = append(items, entry(id, "playback.start", "user-a", "item-1", baseTime.Add(-time.Duration(id)*time.Minute)))
	}
	src := &memSource{entries: items}
	imp := testImporter(store, src, 2)
	imp.MaxPages = 1

	if _, err := imp.Poll(context.Background()); err == nil {
		t.Fatal("want an error when the poll guard is hit")
	}
	if store.state.LastPolledAt == nil || !store.state.LastPolledAt.Equal(lastPoll) {
		t.Fatal("a truncated poll must not advance the watermark")
	}
	if _, ok := store.settings[ActivityPollWatermarkKey]; ok {
		t.Fatal("a truncated poll must not publish a watermark")
	}
}

func TestOverlappingPollAndBackfillMergeImportState(t *testing.T) {
	// A boot runs the import and the poll at the same time. The poll must be
	// able to write its watermark while the backfill is mid-walk, and the
	// backfill's per-page saves must not wipe it.
	fresh := entry(5, "playback.start", "user-a", "item-1", baseTime.Add(-time.Minute))
	items := []jellyfin.ActivityEntry{
		fresh,
		entry(4, "playback.stop", "user-a", "item-1", at(-time.Hour)),
		entry(3, "playback.start", "user-b", "item-2", at(-2*time.Hour)),
		entry(2, "playback.stop", "user-b", "item-2", at(-3*time.Hour)),
		entry(1, "session.start", "user-b", "", at(-4*time.Hour)),
	}
	store := newFakeStore()
	store.setState(t, ports.HistoryImportState{Status: StatusNotStarted})
	src := &memSource{entries: items}
	imp := testImporter(store, src, 2)

	var pollRes Result
	src.hook = func(q jellyfin.ActivityQuery) {
		if q.Ascending || pollRes.Status != "" {
			return
		}
		// Simulate the poll job running while the backfill is fetching page one.
		pollRes, _ = imp.Poll(context.Background())
	}

	res, err := imp.Backfill(context.Background())
	if err != nil {
		t.Fatalf("Backfill: %v", err)
	}
	if pollRes.Inserted != 1 {
		t.Fatalf("overlapping poll inserted %d, want 1 (the fresh row)", pollRes.Inserted)
	}
	if !res.Complete {
		t.Fatalf("backfill = %+v", res)
	}
	if store.entryCount() != 5 {
		t.Fatalf("stored %d entries, want 5", store.entryCount())
	}
	if got := store.state.ImportedCount; got != 5 {
		t.Fatalf("imported count = %d, want 5 (poll and backfill merged)", got)
	}
	if store.state.LastPolledAt == nil || !store.state.LastPolledAt.Equal(baseTime) {
		t.Fatalf("poll watermark lost by the backfill: %v", store.state.LastPolledAt)
	}
	if store.state.Status != StatusComplete {
		t.Fatalf("status = %q, want complete", store.state.Status)
	}
	if store.state.Cursor == "" {
		t.Fatal("backfill checkpoint missing")
	}
}

func TestBackfillSurfacesInsertFailure(t *testing.T) {
	store := newFakeStore()
	store.failIns = true
	src := &memSource{entries: []jellyfin.ActivityEntry{entry(1, "playback.start", "user-a", "item-1", baseTime)}}
	imp := testImporter(store, src, 200)
	if _, err := imp.Backfill(context.Background()); err == nil {
		t.Fatal("want insert error")
	}
	if store.state.Status != StatusFailed {
		t.Fatalf("status = %q, want failed", store.state.Status)
	}
}

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../jellyfin/testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}
