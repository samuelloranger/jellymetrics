package sampler

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// fakeStore keeps observed sessions in memory and merges samples the way the
// real store does: a sample replaces the session row and carries the running
// observed total.
type fakeStore struct {
	ports.Store

	mu       sync.Mutex
	sessions map[string]ports.ObservedSession
	saved    []ports.ObservedSample
	items    []ports.MediaItemStub
	failSave bool
}

func newFakeStore() *fakeStore {
	return &fakeStore{sessions: map[string]ports.ObservedSession{}}
}

func (f *fakeStore) ListResumableSessions(_ context.Context, closedSince time.Time) ([]ports.ObservedSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ports.ObservedSession, 0, len(f.sessions))
	for _, s := range f.sessions {
		if s.IsActive || !s.LastSampleAt.Before(closedSince) {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].SessionKey < out[b].SessionKey })
	return out, nil
}

func (f *fakeStore) SaveObservedSample(_ context.Context, sample ports.ObservedSample) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSave {
		return errors.New("save exploded")
	}
	f.saved = append(f.saved, sample)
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

func (f *fakeStore) EnsureMediaItem(_ context.Context, item ports.MediaItemStub) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = append(f.items, item)
	return nil
}

func (f *fakeStore) seed(t *testing.T, key string, row ports.ObservedSession) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	row.SessionKey = key
	f.sessions[key] = row
}

func (f *fakeStore) totalSeconds() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var total int64
	for _, s := range f.sessions {
		total += s.ObservedSeconds
	}
	return total
}

func (f *fakeStore) row(key string) ports.ObservedSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sessions[key]
}

func (f *fakeStore) lastSample(t *testing.T) ports.ObservedSample {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.saved) == 0 {
		t.Fatal("no sample saved")
	}
	return f.saved[len(f.saved)-1]
}

type scriptSource struct {
	mu    sync.Mutex
	ticks [][]jellyfin.Session
	calls int
	err   error
}

func (s *scriptSource) Sessions(context.Context) ([]jellyfin.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	if len(s.ticks) == 0 {
		return nil, nil
	}
	idx := s.calls
	if idx >= len(s.ticks) {
		idx = len(s.ticks) - 1
	}
	s.calls++
	return s.ticks[idx], nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newSampler(store ports.Store, src SessionSource, now func() time.Time) *Sampler {
	return &Sampler{Store: store, Source: src, Now: now}
}

var t0 = time.Date(2025, 7, 12, 20, 0, 0, 0, time.UTC)

const (
	userAda    = "user-ada"
	userHidden = "user-bo"
	itemMovie  = "item-movie"
	itemOther  = "item-other"
)

func playing(id, user, item string, positionSeconds int64) jellyfin.Session {
	ticks := positionSeconds * jellyfin.TicksPerSecond
	return jellyfin.Session{
		ID:         id,
		UserID:     user,
		UserName:   user,
		Client:     "Jellyfin Web",
		DeviceName: "Living Room",
		IsActive:   true,
		PlayState: jellyfin.PlayerState{
			PositionTicks: &ticks,
			PlayMethod:    "DirectPlay",
		},
		NowPlayingItem: &jellyfin.Item{ID: item, Name: "Test Movie", Type: "Movie"},
	}
}

func TestConsecutiveAdvanceCreditsPlayback(t *testing.T) {
	store := newFakeStore()
	clk := &clock{t0}
	src := &scriptSource{ticks: [][]jellyfin.Session{
		{playing("session-1", userAda, itemMovie, 0)},
		{playing("session-1", userAda, itemMovie, 20)},
		{playing("session-1", userAda, itemMovie, 40)},
	}}
	s := newSampler(store, src, clk.now)

	first, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 1: %v", err)
	}
	if first.Considered != 1 || first.Credited != 0 || first.CreditSeconds != 0 {
		t.Fatalf("first tick = %+v, want one considered and no credit", first)
	}
	key := first.Samples[0].SessionKey
	if got := first.Samples[0]; got.UserID != userAda || got.ItemID != itemMovie || !got.Active || got.PlayMethod != "DirectPlay" || got.DeviceName != "Living Room" || got.ClientName != "Jellyfin Web" {
		t.Fatalf("first sample = %+v", got)
	}

	clk.advance(20 * time.Second)
	second, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 2: %v", err)
	}
	if second.Credited != 1 || second.CreditSeconds != 20 {
		t.Fatalf("second tick = %+v, want 20s credit", second)
	}

	clk.advance(20 * time.Second)
	third, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 3: %v", err)
	}
	if third.CreditSeconds != 20 {
		t.Fatalf("third credit = %d, want 20", third.CreditSeconds)
	}

	if got := store.totalSeconds(); got != 40 {
		t.Fatalf("observed seconds = %d, want 40", got)
	}
	// The item is recorded on the first sighting only: three ticks, one stub.
	store.mu.Lock()
	stubs := append([]ports.MediaItemStub(nil), store.items...)
	store.mu.Unlock()
	if len(stubs) != 1 || stubs[0].ID != itemMovie || stubs[0].Name != "Test Movie" || stubs[0].Type != "Movie" {
		t.Fatalf("media stubs = %#v, want one movie stub", stubs)
	}
	row := store.row(key)
	if row.ObservedSeconds != 40 || row.LastPositionTicks != 40*jellyfin.TicksPerSecond || !row.IsActive {
		t.Fatalf("row = %+v", row)
	}
}

func TestSeekEarnsNoCreditAndKeepsBaseline(t *testing.T) {
	store := newFakeStore()
	clk := &clock{t0}
	src := &scriptSource{ticks: [][]jellyfin.Session{
		{playing("session-1", userAda, itemMovie, 0)},
		// Jump 5 minutes forward in a 20-second gap: a scrub, not playback.
		{playing("session-1", userAda, itemMovie, 300)},
		// Normal playback afterwards counts from the new position.
		{playing("session-1", userAda, itemMovie, 320)},
	}}
	s := newSampler(store, src, clk.now)

	if _, err := s.Sample(context.Background()); err != nil {
		t.Fatalf("Sample 1: %v", err)
	}
	clk.advance(20 * time.Second)
	seek, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 2: %v", err)
	}
	if seek.CreditSeconds != 0 || seek.Credited != 0 {
		t.Fatalf("seek credited %d seconds", seek.CreditSeconds)
	}
	if got := store.row(seek.Samples[0].SessionKey).LastPositionTicks; got != 300*jellyfin.TicksPerSecond {
		t.Fatalf("baseline after seek = %d", got)
	}

	clk.advance(20 * time.Second)
	after, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 3: %v", err)
	}
	if after.CreditSeconds != 20 {
		t.Fatalf("credit after seek = %d, want 20", after.CreditSeconds)
	}
	if got := store.totalSeconds(); got != 20 {
		t.Fatalf("total observed = %d, want 20 (the seek must not count)", got)
	}
}

func TestBackwardsPositionEarnsNoCredit(t *testing.T) {
	store := newFakeStore()
	clk := &clock{t0}
	src := &scriptSource{ticks: [][]jellyfin.Session{
		{playing("session-1", userAda, itemMovie, 600)},
		{playing("session-1", userAda, itemMovie, 120)},
	}}
	s := newSampler(store, src, clk.now)

	if _, err := s.Sample(context.Background()); err != nil {
		t.Fatalf("Sample 1: %v", err)
	}
	clk.advance(20 * time.Second)
	back, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 2: %v", err)
	}
	if back.CreditSeconds != 0 {
		t.Fatalf("rewind credited %d seconds", back.CreditSeconds)
	}
	if got := store.totalSeconds(); got != 0 {
		t.Fatalf("total observed = %d, want 0", got)
	}
}

func TestPausedAndInactiveEarnNoCredit(t *testing.T) {
	store := newFakeStore()
	clk := &clock{t0}
	paused := playing("session-1", userAda, itemMovie, 20)
	paused.PlayState.IsPaused = true
	inactive := playing("session-2", userHidden, itemOther, 20)
	inactive.IsActive = false
	src := &scriptSource{ticks: [][]jellyfin.Session{
		{playing("session-1", userAda, itemMovie, 0), playing("session-2", userHidden, itemOther, 0)},
		{paused, inactive},
	}}
	s := newSampler(store, src, clk.now)

	if _, err := s.Sample(context.Background()); err != nil {
		t.Fatalf("Sample 1: %v", err)
	}
	clk.advance(20 * time.Second)
	res, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 2: %v", err)
	}
	if res.CreditSeconds != 0 || res.Credited != 0 {
		t.Fatalf("paused/inactive credited %d seconds", res.CreditSeconds)
	}
	if res.Considered != 2 {
		t.Fatalf("considered = %d, want 2", res.Considered)
	}
	if got := store.totalSeconds(); got != 0 {
		t.Fatalf("total observed = %d, want 0", got)
	}
}

func TestCreditTable(t *testing.T) {
	tests := []struct {
		name    string
		elapsed time.Duration
		advance time.Duration
		want    int64
	}{
		{"normal 20s", 20 * time.Second, 20 * time.Second, 20},
		{"cap at wall time", 20 * time.Second, 24 * time.Second, 20},
		{"tolerance boundary", 20 * time.Second, 25 * time.Second, 20},
		{"beyond tolerance is a seek", 20 * time.Second, 26 * time.Second, 0},
		{"full max gap", MaxSampleGap, MaxSampleGap, 60},
		{"longer than max gap", MaxSampleGap + time.Second, MaxSampleGap + time.Second, 0},
		{"zero elapsed", 0, 20 * time.Second, 0},
		{"no advance", 20 * time.Second, 0, 0},
		{"backwards", 20 * time.Second, -10 * time.Second, 0},
		{"sub-second advance floors to zero", 20 * time.Second, 500 * time.Millisecond, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prev := ports.ObservedSession{
				SessionKey:        "key",
				UserID:            userAda,
				ItemID:            itemMovie,
				LastPositionTicks: 100 * jellyfin.TicksPerSecond,
				LastSampleAt:      t0,
				IsActive:          true,
			}
			// Ticks are 100ns, so an advance of d nanoseconds is d/100 ticks.
			pos := prev.LastPositionTicks + int64(tc.advance)/100
			sess := playing("session-1", userAda, itemMovie, 0)
			got := creditFor(prev, t0.Add(tc.elapsed), pos, sess, MaxSampleGap, SeekTolerance)
			if got != tc.want {
				t.Fatalf("creditFor(elapsed=%s, advance=%s) = %d, want %d", tc.elapsed, tc.advance, got, tc.want)
			}
		})
	}
}

func TestVanishedSessionIsClosed(t *testing.T) {
	store := newFakeStore()
	clk := &clock{t0}
	src := &scriptSource{ticks: [][]jellyfin.Session{
		{playing("session-1", userAda, itemMovie, 10)},
		{},
	}}
	s := newSampler(store, src, clk.now)

	first, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 1: %v", err)
	}
	key := first.Samples[0].SessionKey

	clk.advance(20 * time.Second)
	second, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 2: %v", err)
	}
	if second.Closed != 1 || second.Considered != 0 {
		t.Fatalf("second tick = %+v, want one closed", second)
	}
	closeSample := store.lastSample(t)
	if closeSample.SessionKey != key || closeSample.Active || closeSample.ObservedSeconds != 0 {
		t.Fatalf("close sample = %+v", closeSample)
	}
	if closeSample.PositionTicks != 10*jellyfin.TicksPerSecond {
		t.Fatalf("close sample position = %d", closeSample.PositionTicks)
	}
	if row := store.row(key); row.IsActive {
		t.Fatalf("row still active after close: %+v", row)
	}
}

func TestItemSwitchStartsFreshPlay(t *testing.T) {
	store := newFakeStore()
	clk := &clock{t0}
	src := &scriptSource{ticks: [][]jellyfin.Session{
		{playing("session-1", userAda, itemMovie, 100)},
		{playing("session-1", userAda, itemOther, 1)},
	}}
	s := newSampler(store, src, clk.now)

	first, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 1: %v", err)
	}
	oldKey := first.Samples[0].SessionKey

	clk.advance(20 * time.Second)
	second, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 2: %v", err)
	}
	if second.CreditSeconds != 0 {
		t.Fatalf("item switch credited %d seconds", second.CreditSeconds)
	}
	if second.Closed != 1 {
		t.Fatalf("closed = %d, want the old item's row closed", second.Closed)
	}
	newKey := second.Samples[0].SessionKey
	if newKey == oldKey {
		t.Fatal("item switch must change the session key")
	}
	if row := store.row(oldKey); row.IsActive {
		t.Fatal("old item row must be closed")
	}
	if row := store.row(newKey); !row.IsActive {
		t.Fatal("new item row must be active")
	}
}

func TestMissingPositionOrItemIsSkipped(t *testing.T) {
	store := newFakeStore()
	clk := &clock{t0}
	noPosition := playing("session-1", userAda, itemMovie, 0)
	noPosition.PlayState.PositionTicks = nil
	browsing := jellyfin.Session{ID: "session-2", UserID: userAda, IsActive: true}
	userless := playing("session-3", "", itemMovie, 10)
	src := &scriptSource{ticks: [][]jellyfin.Session{{noPosition, browsing, userless}}}
	s := newSampler(store, src, clk.now)

	res, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if res.Considered != 0 || len(res.Samples) != 0 {
		t.Fatalf("res = %+v, want nothing sampled", res)
	}
}

func TestAllUsersSampledIncludingHidden(t *testing.T) {
	store := newFakeStore()
	clk := &clock{t0}
	src := &scriptSource{ticks: [][]jellyfin.Session{{
		playing("session-ada", userAda, itemMovie, 10),
		playing("session-bo", userHidden, itemMovie, 10),
	}}}
	s := newSampler(store, src, clk.now)

	res, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if res.Considered != 2 || len(res.Samples) != 2 {
		t.Fatalf("res = %+v, want both users sampled", res)
	}
	seen := map[string]bool{}
	for _, sample := range res.Samples {
		seen[sample.UserID] = true
	}
	if !seen[userAda] || !seen[userHidden] {
		t.Fatalf("users sampled = %v", seen)
	}
	if len(store.sessions) != 2 {
		t.Fatalf("stored %d sessions, want 2", len(store.sessions))
	}
}

func TestClockGoingBackwardsEarnsNoCredit(t *testing.T) {
	store := newFakeStore()
	clk := &clock{t0}
	src := &scriptSource{ticks: [][]jellyfin.Session{
		{playing("session-1", userAda, itemMovie, 0)},
		{playing("session-1", userAda, itemMovie, 20)},
	}}
	s := newSampler(store, src, clk.now)

	if _, err := s.Sample(context.Background()); err != nil {
		t.Fatalf("Sample 1: %v", err)
	}
	clk.advance(-20 * time.Second)
	res, err := s.Sample(context.Background())
	if err != nil {
		t.Fatalf("Sample 2: %v", err)
	}
	if res.CreditSeconds != 0 {
		t.Fatalf("backwards clock credited %d seconds", res.CreditSeconds)
	}
}

func TestErrorsPropagate(t *testing.T) {
	store := newFakeStore()
	src := &scriptSource{err: errors.New("jellyfin down")}
	s := newSampler(store, src, func() time.Time { return t0 })
	if _, err := s.Sample(context.Background()); err == nil {
		t.Fatal("want source error")
	}

	store.failSave = true
	src = &scriptSource{ticks: [][]jellyfin.Session{{playing("session-1", userAda, itemMovie, 0)}}}
	s = newSampler(store, src, func() time.Time { return t0 })
	if _, err := s.Sample(context.Background()); err == nil {
		t.Fatal("want save error")
	}
}

func TestSessionKeyFallbacks(t *testing.T) {
	full := playing("session-1", userAda, itemMovie, 0)
	if got, want := SessionKey(full, itemMovie), userAda+"|session-1|"+itemMovie; got != want {
		t.Fatalf("SessionKey = %q, want %q", got, want)
	}

	noSessionID := full
	noSessionID.ID = ""
	noSessionID.DeviceID = "device-9"
	if got := SessionKey(noSessionID, itemMovie); got != userAda+"|device-9|"+itemMovie {
		t.Fatalf("device fallback = %q", got)
	}

	onlyDeviceName := noSessionID
	onlyDeviceName.DeviceID = ""
	if got := SessionKey(onlyDeviceName, itemMovie); got != userAda+"|Living Room|"+itemMovie {
		t.Fatalf("device-name fallback = %q", got)
	}

	anonymous := onlyDeviceName
	anonymous.DeviceName = ""
	if got := SessionKey(anonymous, itemMovie); got != userAda+"|unknown-session|"+itemMovie {
		t.Fatalf("unknown fallback = %q", got)
	}

	// A switching item must never share a key with the previous item.
	if SessionKey(full, itemMovie) == SessionKey(full, itemOther) {
		t.Fatal("item is not part of the key")
	}
	if SessionKey(full, itemMovie) == SessionKey(playing("session-2", userAda, itemMovie, 0), itemMovie) {
		t.Fatal("session id is not part of the key")
	}
	if SessionKey(full, itemMovie) == SessionKey(playing("session-1", userHidden, itemMovie, 0), itemMovie) {
		t.Fatal("user is not part of the key")
	}
}

func TestConstantsAreConservative(t *testing.T) {
	if SampleInterval != 20*time.Second {
		t.Fatalf("SampleInterval = %s, want 20s (verified contract)", SampleInterval)
	}
	if MaxSampleGap <= SampleInterval {
		t.Fatalf("MaxSampleGap %s must exceed one interval %s", MaxSampleGap, SampleInterval)
	}
	if MaxSampleGap > time.Minute {
		t.Fatalf("MaxSampleGap %s loses too many samples to be useful", MaxSampleGap)
	}
	if SeekTolerance <= 0 || SeekTolerance > 10*time.Second {
		t.Fatalf("SeekTolerance = %s, want a small positive tolerance", SeekTolerance)
	}
}

// sampleEach runs one tick per session list, advancing the clock between them.
func sampleEach(t *testing.T, store ports.Store, gaps []time.Duration, ticks ...[]jellyfin.Session) []Result {
	t.Helper()
	clk := &clock{t0}
	s := newSampler(store, &scriptSource{ticks: ticks}, clk.now)
	results := make([]Result, 0, len(ticks))
	for i := range ticks {
		if i > 0 {
			clk.advance(gaps[i-1])
		}
		res, err := s.Sample(context.Background())
		if err != nil {
			t.Fatalf("Sample %d: %v", i+1, err)
		}
		results = append(results, res)
	}
	return results
}

func TestReplayOnTheSameDeviceIsANewSitting(t *testing.T) {
	store := newFakeStore()
	tick := 20 * time.Second
	res := sampleEach(t, store, []time.Duration{tick, tick, 24 * time.Hour, tick},
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 0)},
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 20)},
		nil,
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 20)},
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 40)},
	)
	first, second := res[0].Samples[0].SessionKey, res[3].Samples[0].SessionKey
	if first == second {
		t.Fatalf("a replay a day later reused sitting %q", first)
	}
	if a, b := store.row(first).ObservedSeconds, store.row(second).ObservedSeconds; a != 20 || b != 20 {
		t.Fatalf("sittings credited %d and %d seconds, want 20 each", a, b)
	}
}

func TestShortDropoutContinuesTheSitting(t *testing.T) {
	store := newFakeStore()
	tick := 20 * time.Second
	sampleEach(t, store, []time.Duration{tick, tick, tick, tick},
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 0)},
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 20)},
		nil,
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 60)},
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 80)},
	)
	if len(store.sessions) != 1 {
		t.Fatalf("sittings = %d, want the dropout folded into one", len(store.sessions))
	}
	// The dropout itself was not observed, so it earns nothing.
	if got := store.totalSeconds(); got != 40 {
		t.Fatalf("observed = %d, want 40", got)
	}
}

func TestMissingPositionKeepsTheSessionOpen(t *testing.T) {
	store := newFakeStore()
	noPosition := playing("session-1", userAda, itemMovie, 0)
	noPosition.PlayState.PositionTicks = nil
	res := sampleEach(t, store, []time.Duration{20 * time.Second},
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 10)},
		[]jellyfin.Session{noPosition},
	)
	if res[1].Closed != 0 || !store.row(res[0].Samples[0].SessionKey).IsActive {
		t.Fatalf("a missing position closed the session: %+v", res[1])
	}
}

func TestSessionRowsFromBeforeSittingKeysResume(t *testing.T) {
	store := newFakeStore()
	legacy := SessionKey(playing("session-1", userAda, itemMovie, 0), itemMovie)
	store.seed(t, legacy, ports.ObservedSession{
		UserID: userAda, ItemID: itemMovie, IsActive: true,
		LastSampleAt: t0.Add(-20 * time.Second), ObservedSeconds: 100,
	})
	sampleEach(t, store, nil, []jellyfin.Session{playing("session-1", userAda, itemMovie, 20)})
	if got := store.row(legacy).ObservedSeconds; got != 120 {
		t.Fatalf("legacy row observed = %d, want 120", got)
	}
}

func TestSamplingOutageEndsTheOpenSitting(t *testing.T) {
	store := newFakeStore()
	tick := 20 * time.Second
	res := sampleEach(t, store, []time.Duration{tick, 24 * time.Hour, tick},
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 0)},
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 20)},
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 20)},
		[]jellyfin.Session{playing("session-1", userAda, itemMovie, 40)},
	)
	if len(store.sessions) != 2 || store.totalSeconds() != 40 {
		t.Fatalf("sittings = %+v, want two of 20 seconds", store.sessions)
	}
	old := store.row(res[0].Samples[0].SessionKey)
	if old.IsActive || old.ObservedSeconds != 20 || !old.LastSampleAt.Equal(t0.Add(tick)) {
		t.Fatalf("old sitting = %+v, want it closed where it was last seen", old)
	}
}
