package ingest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/history"
	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/jobs"
	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/sampler"
)

type fakeStore struct {
	ports.Store

	mu       sync.Mutex
	settings map[string]string
	users    map[string]ports.User
	entries  map[string]ports.ActivityEntry
	state    ports.HistoryImportState
	hasState bool
	gaps     []ports.HistoryGap
	sessions map[string]ports.ObservedSession
	samples  []ports.ObservedSample
	jobs     []ports.JobRun
	failUser error
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		settings: map[string]string{},
		users:    map[string]ports.User{},
		entries:  map[string]ports.ActivityEntry{},
		sessions: map[string]ports.ObservedSession{},
	}
}

func (f *fakeStore) EnsureMediaItem(context.Context, ports.MediaItemStub) error { return nil }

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

func (f *fakeStore) UpsertUser(_ context.Context, user ports.User) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failUser != nil {
		return f.failUser
	}
	f.users[user.ID] = user
	return nil
}

func (f *fakeStore) InsertActivityEntries(_ context.Context, entries []ports.ActivityEntry) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var inserted int64
	for _, e := range entries {
		if _, ok := f.entries[e.SourceKey]; ok {
			continue
		}
		f.entries[e.SourceKey] = e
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

func (f *fakeStore) ListResumableSessions(context.Context, time.Time) ([]ports.ObservedSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ports.ObservedSession, 0, len(f.sessions))
	for _, s := range f.sessions {
		if s.IsActive {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].SessionKey < out[b].SessionKey })
	return out, nil
}

func (f *fakeStore) SaveObservedSample(_ context.Context, sample ports.ObservedSample) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.samples = append(f.samples, sample)
	row := f.sessions[sample.SessionKey]
	row.SessionKey = sample.SessionKey
	row.UserID = sample.UserID
	row.ItemID = sample.ItemID
	row.LastPositionTicks = sample.PositionTicks
	row.LastSampleAt = sample.SampleAt
	row.ObservedSeconds = sample.ObservedSeconds
	row.IsActive = sample.Active
	f.sessions[sample.SessionKey] = row
	return nil
}

func (f *fakeStore) StartJob(_ context.Context, jobType string, startedAt time.Time) (ports.JobRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	run := ports.JobRun{ID: fmt.Sprintf("run-%d", len(f.jobs)+1), JobType: jobType, Status: jobs.StatusRunning, StartedAt: startedAt}
	f.jobs = append(f.jobs, run)
	return run, nil
}

func (f *fakeStore) FinishJob(_ context.Context, id, status string, finishedAt time.Time, jobErr string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.jobs {
		if f.jobs[i].ID == id {
			f.jobs[i].Status = status
			f.jobs[i].FinishedAt = &finishedAt
			f.jobs[i].Error = jobErr
			return nil
		}
	}
	return fmt.Errorf("unknown run %q", id)
}

func (f *fakeStore) FailInterruptedJobs(context.Context, time.Time) error { return nil }

func (f *fakeStore) seedState(state ports.HistoryImportState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = state
	f.hasState = true
}

func (f *fakeStore) totalObserved() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var total int64
	for _, s := range f.sessions {
		total += s.ObservedSeconds
	}
	return total
}

type fakeUsers struct {
	users []jellyfin.User
	err   error
}

func (f *fakeUsers) Users(context.Context) ([]jellyfin.User, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.users, nil
}

// memActivity implements Jellyfin's paging semantics over a fixed log.
type memActivity struct {
	entries []jellyfin.ActivityEntry
	err     error
}

func (m *memActivity) ActivityLogEntries(_ context.Context, q jellyfin.ActivityQuery) (jellyfin.ActivityPage, error) {
	if m.err != nil {
		return jellyfin.ActivityPage{}, m.err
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
	start := min(q.StartIndex, total)
	end := min(start+q.Limit, total)
	return jellyfin.ActivityPage{Items: window[start:end], TotalRecordCount: total, StartIndex: q.StartIndex}, nil
}

// fakeSessions returns scripted session snapshots in order, repeating the last.
type fakeSessions struct {
	ticks [][]jellyfin.Session
	err   error
	calls int
}

func (f *fakeSessions) Sessions(context.Context) ([]jellyfin.Session, error) {
	if f.err != nil {
		return nil, f.err
	}
	if len(f.ticks) == 0 {
		return nil, nil
	}
	idx := f.calls
	if idx >= len(f.ticks) {
		idx = len(f.ticks) - 1
	}
	f.calls++
	return f.ticks[idx], nil
}

var baseTime = time.Date(2025, 7, 12, 20, 0, 0, 0, time.UTC)

func newService(store *fakeStore) *Service {
	return &Service{
		Store:    store,
		Users:    &fakeUsers{},
		Importer: &history.Importer{Store: store, Source: &memActivity{}, Now: func() time.Time { return baseTime }},
		Sampler:  &sampler.Sampler{Store: store, Source: &fakeSessions{}, Now: func() time.Time { return baseTime }},
		Now:      func() time.Time { return baseTime },
	}
}

func TestSyncUsersIncludesHiddenUsers(t *testing.T) {
	store := newFakeStore()
	activity := baseTime.Add(-2 * time.Hour)
	svc := newService(store)
	svc.Users = &fakeUsers{users: []jellyfin.User{
		{ID: "u-ada", Name: "ada", LastActivityDate: &activity},
		{ID: "u-bo", Name: "bo", IsHidden: true},
		{ID: "u-cleo", Name: "cleo", IsDisabled: true, IsHidden: true, LastActivityDate: &activity},
		{ID: "", Name: "broken"},
	}}

	n, err := svc.SyncUsers(context.Background())
	if err != nil {
		t.Fatalf("SyncUsers: %v", err)
	}
	if n != 3 {
		t.Fatalf("synced %d users, want 3", n)
	}
	if len(store.users) != 3 {
		t.Fatalf("stored %d users, want 3", len(store.users))
	}
	if got := store.users["u-bo"]; !got.IsHidden || got.Name != "bo" {
		t.Fatalf("hidden user = %+v", got)
	}
	if got := store.users["u-cleo"]; !got.IsHidden {
		t.Fatalf("hidden+disabled user = %+v", got)
	}
	if got := store.users["u-ada"]; !got.LastSeenAt.Equal(activity) {
		t.Fatalf("ada last seen = %s, want the Jellyfin activity date %s", got.LastSeenAt, activity)
	}
	if got := store.users["u-bo"]; !got.LastSeenAt.Equal(baseTime) {
		t.Fatalf("bo last seen = %s, want the sync time %s", got.LastSeenAt, baseTime)
	}
	if _, ok := store.users[""]; ok {
		t.Fatal("user without an id must be skipped")
	}
}

func TestSyncUsersErrors(t *testing.T) {
	store := newFakeStore()
	svc := newService(store)
	svc.Users = &fakeUsers{err: errors.New("jellyfin down")}
	if _, err := svc.SyncUsers(context.Background()); err == nil {
		t.Fatal("want source error")
	}

	store.failUser = errors.New("upsert exploded")
	svc.Users = &fakeUsers{users: []jellyfin.User{{ID: "u-ada", Name: "ada"}}}
	if _, err := svc.SyncUsers(context.Background()); err == nil {
		t.Fatal("want upsert error")
	}

	svc.Users = nil
	if _, err := svc.SyncUsers(context.Background()); err == nil {
		t.Fatal("want configuration error")
	}
}

func TestRunActivityImportResumesPartialImport(t *testing.T) {
	store := newFakeStore()
	// A previous run imported the newest entries and stopped mid-walk.
	cursor := fmt.Sprintf(`{"date":%q,"offset":0}`, baseTime.Add(-2*time.Hour).Format(time.RFC3339))
	store.state = ports.HistoryImportState{
		Status:        history.StatusRunning,
		Cursor:        cursor,
		ImportedCount: 2,
		OldestEntryAt: ptrTime(baseTime),
		NewestEntryAt: ptrTime(baseTime),
	}
	store.hasState = true
	store.entries["activity:3"] = ports.ActivityEntry{SourceKey: "activity:3", Type: "playback.start", OccurredAt: baseTime}
	store.entries["activity:2"] = ports.ActivityEntry{SourceKey: "activity:2", Type: "playback.start", OccurredAt: baseTime.Add(-time.Hour)}

	src := &memActivity{entries: []jellyfin.ActivityEntry{
		{ID: 3, Type: "playback.start", Date: baseTime},
		{ID: 2, Type: "playback.start", Date: baseTime.Add(-time.Hour)},
		{ID: 1, Type: "playback.stop", Date: baseTime.Add(-2 * time.Hour)},
	}}
	svc := newService(store)
	svc.Importer.Source = src

	res, err := svc.RunActivityImport(context.Background())
	if err != nil {
		t.Fatalf("RunActivityImport: %v", err)
	}
	if !res.Resumed {
		t.Fatal("import must resume from the persisted checkpoint")
	}
	if !res.Complete {
		t.Fatalf("result = %+v, want complete", res)
	}
	if res.Inserted != 1 {
		t.Fatalf("inserted %d, want the 1 remaining entry", res.Inserted)
	}
	if len(store.entries) != 3 {
		t.Fatalf("stored %d entries, want 3", len(store.entries))
	}
	if store.state.Status != history.StatusComplete {
		t.Fatalf("state status = %q", store.state.Status)
	}
}

func TestRunActivityImportRequiresImporter(t *testing.T) {
	svc := &Service{Store: newFakeStore()}
	if _, err := svc.RunActivityImport(context.Background()); err == nil {
		t.Fatal("want configuration error")
	}
	if _, err := svc.RunActivityPoll(context.Background()); err == nil {
		t.Fatal("want configuration error")
	}
	if _, err := svc.RunSessionSample(context.Background()); err == nil {
		t.Fatal("want configuration error")
	}
}

func TestRunSessionSampleCreditsConsecutiveSamples(t *testing.T) {
	store := newFakeStore()
	now := baseTime
	// Fixture positions are Jellyfin ticks: seconds * 10,000,000.
	position := func(seconds int64) *int64 {
		ticks := seconds * jellyfin.TicksPerSecond
		return &ticks
	}
	src := &fakeSessions{ticks: [][]jellyfin.Session{
		{{ID: "session-1", UserID: "u-ada", IsActive: true, NowPlayingItem: &jellyfin.Item{ID: "item-1"},
			PlayState: jellyfin.PlayerState{PositionTicks: position(0)}}},
		{{ID: "session-1", UserID: "u-ada", IsActive: true, NowPlayingItem: &jellyfin.Item{ID: "item-1"},
			PlayState: jellyfin.PlayerState{PositionTicks: position(20)}}},
	}}
	svc := newService(store)
	svc.Sampler.Source = src
	svc.Sampler.Now = func() time.Time { return now }

	if _, err := svc.RunSessionSample(context.Background()); err != nil {
		t.Fatalf("first sample: %v", err)
	}
	now = now.Add(20 * time.Second)
	res, err := svc.RunSessionSample(context.Background())
	if err != nil {
		t.Fatalf("second sample: %v", err)
	}
	if res.CreditSeconds != 20 {
		t.Fatalf("credit = %d, want 20", res.CreditSeconds)
	}
	if got := store.totalObserved(); got != 20 {
		t.Fatalf("observed seconds = %d, want 20", got)
	}
}

func TestJobsWiring(t *testing.T) {
	svc := newService(newFakeStore())
	jobsList := svc.Jobs()
	want := []struct {
		typ      string
		interval time.Duration
	}{
		{jobs.TypeActivityImport, ActivityImportInterval},
		{jobs.TypeActivityPoll, history.PollInterval},
		{jobs.TypeSessionSample, sampler.SampleInterval},
		{jobs.TypeUserSync, UserSyncInterval},
	}
	if len(jobsList) != len(want) {
		t.Fatalf("jobs = %d, want %d", len(jobsList), len(want))
	}
	for i, w := range want {
		got := jobsList[i]
		if got.Type != w.typ || got.Interval != w.interval {
			t.Fatalf("job %d = %s/%s, want %s/%s", i, got.Type, got.Interval, w.typ, w.interval)
		}
		if got.Timeout <= 0 {
			t.Fatalf("job %s has no timeout", got.Type)
		}
		if got.Run == nil {
			t.Fatalf("job %s has no Run", got.Type)
		}
	}
	// Intervals must match the architecture contract.
	if history.PollInterval != 5*time.Minute {
		t.Fatalf("poll interval = %s, want 5m", history.PollInterval)
	}
	if sampler.SampleInterval != 20*time.Second {
		t.Fatalf("sample interval = %s, want 20s", sampler.SampleInterval)
	}

	runner := jobs.NewRunner(newFakeStore())
	if err := svc.RegisterJobs(runner); err != nil {
		t.Fatalf("RegisterJobs: %v", err)
	}
	if err := runner.Register(jobsList[0]); err == nil {
		t.Fatal("duplicate registration must fail")
	}
	if status := runner.Status(); len(status) != len(want) {
		t.Fatalf("runner status = %d jobs, want %d", len(status), len(want))
	}
}

func TestImportJobOverduePredicateResumesIncompleteImport(t *testing.T) {
	store := newFakeStore()
	svc := newService(store)
	importJob := svc.Jobs()[0]
	if importJob.Type != jobs.TypeActivityImport {
		t.Fatalf("first job = %q", importJob.Type)
	}
	if importJob.Overdue == nil {
		t.Fatal("import job must declare an overdue check")
	}

	// No state at all: treat as unfinished so the first boot imports.
	due, err := importJob.Overdue(context.Background())
	if err != nil || !due {
		t.Fatalf("fresh install overdue = %v, %v; want true", due, err)
	}

	// A failed or interrupted walk must resume on boot even though the attempt
	// watermark is recent, otherwise it would wait a whole day.
	store.seedState(ports.HistoryImportState{Status: history.StatusFailed, Cursor: `{"date":"2025-07-01T00:00:00Z","offset":0}`})
	due, err = importJob.Overdue(context.Background())
	if err != nil || !due {
		t.Fatalf("failed import overdue = %v, %v; want true", due, err)
	}

	store.seedState(ports.HistoryImportState{Status: history.StatusRunning})
	due, err = importJob.Overdue(context.Background())
	if err != nil || !due {
		t.Fatalf("running import overdue = %v, %v; want true", due, err)
	}

	store.seedState(ports.HistoryImportState{Status: history.StatusComplete})
	due, err = importJob.Overdue(context.Background())
	if err != nil || due {
		t.Fatalf("complete import overdue = %v, %v; want false", due, err)
	}
}

func TestImportJobOverduePredicateSurvivesStoreErrors(t *testing.T) {
	store := newFakeStore()
	svc := newService(store)
	// A store that cannot answer must not leave the scheduler blind; the runner
	// logs and falls back to the watermark.
	svc.Store = &errorStore{fakeStore: store}
	if due, err := svc.Jobs()[0].Overdue(context.Background()); err == nil || due {
		t.Fatalf("overdue = %v, %v; want false with an error", due, err)
	}
}

type errorStore struct {
	*fakeStore
}

func (e *errorStore) GetHistoryImportState(context.Context) (ports.HistoryImportState, error) {
	return ports.HistoryImportState{}, errors.New("db unavailable")
}

func TestJobsExecuteIngestionEndToEnd(t *testing.T) {
	store := newFakeStore()
	activity := []jellyfin.ActivityEntry{{ID: 1, Type: "playback.start", UserID: "u-ada", ItemID: "item-1", Date: baseTime.Add(-time.Minute)}}
	position := int64(0)
	svc := newService(store)
	svc.Importer.Source = &memActivity{entries: activity}
	svc.Sampler.Source = &fakeSessions{ticks: [][]jellyfin.Session{{
		{ID: "session-1", UserID: "u-ada", IsActive: true, NowPlayingItem: &jellyfin.Item{ID: "item-1"},
			PlayState: jellyfin.PlayerState{PositionTicks: &position}},
	}}}
	svc.Users = &fakeUsers{users: []jellyfin.User{{ID: "u-ada", Name: "ada"}}}

	runner := jobs.NewRunner(store)
	if err := svc.RegisterJobs(runner); err != nil {
		t.Fatalf("RegisterJobs: %v", err)
	}

	if run, err := runner.RunNow(context.Background(), jobs.TypeActivityImport); err != nil || run.Status != jobs.StatusComplete {
		t.Fatalf("import run = %+v, %v", run, err)
	}
	if len(store.entries) != 1 {
		t.Fatalf("import stored %d entries", len(store.entries))
	}
	if run, err := runner.RunNow(context.Background(), jobs.TypeActivityPoll); err != nil || run.Status != jobs.StatusComplete {
		t.Fatalf("poll run = %+v, %v", run, err)
	}
	if len(store.entries) != 1 {
		t.Fatalf("poll double-counted: %d entries", len(store.entries))
	}
	if run, err := runner.RunNow(context.Background(), jobs.TypeSessionSample); err != nil || run.Status != jobs.StatusComplete {
		t.Fatalf("sample run = %+v, %v", run, err)
	}
	if len(store.samples) != 1 {
		t.Fatalf("samples = %d, want 1", len(store.samples))
	}
	if run, err := runner.RunNow(context.Background(), jobs.TypeUserSync); err != nil || run.Status != jobs.StatusComplete {
		t.Fatalf("user sync run = %+v, %v", run, err)
	}
	if len(store.users) != 1 {
		t.Fatalf("users = %d, want 1", len(store.users))
	}
	if len(store.jobs) != 4 {
		t.Fatalf("job_runs = %d, want 4", len(store.jobs))
	}
	for _, run := range store.jobs {
		if run.Status != jobs.StatusComplete {
			t.Fatalf("job_runs row = %+v", run)
		}
	}
}

func TestNewBuildsServiceFromClient(t *testing.T) {
	client, err := jellyfin.NewClient(jellyfin.Config{BaseURL: "http://jellyfin.test:8096", APIKey: "k"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	svc := New(newFakeStore(), client)
	if svc.Users == nil || svc.Importer == nil || svc.Sampler == nil {
		t.Fatalf("service = %+v", svc)
	}
	if svc.Importer.PageSize != 0 {
		t.Fatalf("importer page size = %d, want the package default", svc.Importer.PageSize)
	}
	// The concrete client must satisfy both source interfaces.
	var _ history.ActivitySource = client
	var _ sampler.SessionSource = client
	var _ UserSource = client
}

func ptrTime(t time.Time) *time.Time { return &t }
