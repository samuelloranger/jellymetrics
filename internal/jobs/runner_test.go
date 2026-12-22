package jobs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

type finish struct {
	id     string
	status string
	at     time.Time
	err    string
}

// fakeStore records job bookkeeping in memory. Methods outside the job surface
// panic through the nil embedded interface.
type fakeStore struct {
	ports.Store

	mu        sync.Mutex
	settings  map[string]string
	runs      map[string]ports.JobRun
	starts    []ports.JobRun
	finishes  []finish
	nextID    int
	failStart bool
}

func newFakeStore() *fakeStore {
	return &fakeStore{settings: map[string]string{}, runs: map[string]ports.JobRun{}}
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

func (f *fakeStore) StartJob(_ context.Context, jobType string, startedAt time.Time) (ports.JobRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failStart {
		return ports.JobRun{}, errors.New("start exploded")
	}
	f.nextID++
	run := ports.JobRun{
		ID:        fmt.Sprintf("run-%d", f.nextID),
		JobType:   jobType,
		Status:    StatusRunning,
		StartedAt: startedAt,
	}
	f.runs[run.ID] = run
	f.starts = append(f.starts, run)
	return run, nil
}

func (f *fakeStore) FinishJob(_ context.Context, id, status string, finishedAt time.Time, jobErr string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	run, ok := f.runs[id]
	if !ok {
		return fmt.Errorf("unknown run %q", id)
	}
	run.Status = status
	run.FinishedAt = &finishedAt
	run.Error = jobErr
	f.runs[id] = run
	f.finishes = append(f.finishes, finish{id: id, status: status, at: finishedAt, err: jobErr})
	return nil
}

func (f *fakeStore) FailInterruptedJobs(_ context.Context, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, run := range f.runs {
		if run.Status == StatusRunning {
			run.Status, run.FinishedAt = StatusFailed, &at
			f.runs[id] = run
		}
	}
	return nil
}

func (f *fakeStore) startCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.starts)
}

func (f *fakeStore) lastFinish(t *testing.T) finish {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.finishes) == 0 {
		t.Fatal("no finish recorded")
	}
	return f.finishes[len(f.finishes)-1]
}

func waitSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func noSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
		t.Fatalf("%s ran unexpectedly", what)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestRegisterValidation(t *testing.T) {
	r := NewRunner(newFakeStore())
	ok := func(context.Context) error { return nil }
	tests := []struct {
		name string
		job  Job
	}{
		{"empty type", Job{Interval: time.Minute, Run: func(context.Context) error { return nil }}},
		{"zero interval", Job{Type: "x", Run: func(context.Context) error { return nil }}},
		{"nil run", Job{Type: "x", Interval: time.Minute}},
	}
	for _, tc := range tests {
		if err := r.Register(tc.job); err == nil {
			t.Fatalf("%s: Register succeeded", tc.name)
		}
	}
	if err := r.Register(Job{Type: "x", Interval: time.Minute, Run: ok}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Register(Job{Type: "x", Interval: time.Minute, Run: ok}); err == nil {
		t.Fatal("duplicate registration succeeded")
	}
	if err := NewRunner(newFakeStore()).Start(context.Background()); err == nil {
		t.Fatal("Start with no jobs succeeded")
	}
}

func TestRunNowRecordsCompleteRun(t *testing.T) {
	store := newFakeStore()
	now := time.Date(2025, 7, 12, 20, 0, 0, 0, time.UTC)
	r := NewRunner(store)
	r.Now = func() time.Time { return now }

	var calls int
	if err := r.Register(Job{Type: TypeActivityPoll, Interval: 5 * time.Minute, Run: func(context.Context) error { calls++; return nil }}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	run, err := r.RunNow(context.Background(), TypeActivityPoll)
	if err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
	if run.Status != StatusComplete || run.JobType != TypeActivityPoll || run.ID != "run-1" {
		t.Fatalf("run = %+v", run)
	}
	if run.FinishedAt == nil || !run.FinishedAt.Equal(now) {
		t.Fatalf("finished at = %v, want %s", run.FinishedAt, now)
	}
	if got := store.lastFinish(t); got.status != StatusComplete || got.err != "" {
		t.Fatalf("finish = %+v", got)
	}
	if got := store.settings[attemptKey(TypeActivityPoll)]; got != "2025-07-12T20:00:00Z" {
		t.Fatalf("attempt watermark = %q", got)
	}
	stored := store.runs["run-1"]
	if stored.Status != StatusComplete || stored.FinishedAt == nil {
		t.Fatalf("job_runs row = %+v", stored)
	}

	status := r.Status()
	if len(status) != 1 || status[0].Type != TypeActivityPoll || status[0].Last == nil || status[0].Runs != 1 {
		t.Fatalf("status = %+v", status)
	}
	if status[0].Last.Status != StatusComplete {
		t.Fatalf("last status = %q", status[0].Last.Status)
	}
}

func TestRunNowRecordsFailure(t *testing.T) {
	store := newFakeStore()
	now := time.Date(2025, 7, 12, 20, 0, 0, 0, time.UTC)
	r := NewRunner(store)
	r.Now = func() time.Time { return now }
	boom := errors.New("jellyfin unreachable")
	if err := r.Register(Job{Type: TypeActivityImport, Interval: time.Hour, Run: func(context.Context) error { return boom }}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	run, err := r.RunNow(context.Background(), TypeActivityImport)
	if err != nil {
		t.Fatalf("RunNow returned error instead of a failed run: %v", err)
	}
	if run.Status != StatusFailed || run.Error != boom.Error() {
		t.Fatalf("run = %+v", run)
	}
	if got := store.lastFinish(t); got.status != StatusFailed || got.err != boom.Error() {
		t.Fatalf("finish = %+v", got)
	}
	if got := store.runs["run-1"]; got.Status != StatusFailed || got.Error != boom.Error() {
		t.Fatalf("job_runs row = %+v", got)
	}
}

func TestRunNowUnknownJob(t *testing.T) {
	r := NewRunner(newFakeStore())
	if _, err := r.RunNow(context.Background(), "nope"); err == nil {
		t.Fatal("want error for unknown job")
	}
}

func TestRunNowSkipsOverlappingRun(t *testing.T) {
	store := newFakeStore()
	r := NewRunner(store)
	started := make(chan struct{})
	release := make(chan struct{})
	if err := r.Register(Job{Type: TypeSessionSample, Interval: 20 * time.Second, Run: func(context.Context) error {
		close(started)
		<-release
		return nil
	}}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	done := make(chan ports.JobRun, 1)
	go func() {
		run, _ := r.RunNow(context.Background(), TypeSessionSample)
		done <- run
	}()
	waitSignal(t, started, "first run")

	mid, err := r.RunNow(context.Background(), TypeSessionSample)
	if err != nil {
		t.Fatalf("second RunNow: %v", err)
	}
	if mid.Status != StatusRunning {
		t.Fatalf("second RunNow status = %q, want running", mid.Status)
	}
	if store.startCount() != 1 {
		t.Fatalf("started %d runs, want 1", store.startCount())
	}

	close(release)
	first := <-done
	if first.Status != StatusComplete {
		t.Fatalf("first run status = %q", first.Status)
	}
	if store.startCount() != 1 {
		t.Fatalf("started %d runs after release, want 1", store.startCount())
	}
}

// TestTriggerReturnsRunningWithoutWaiting proves the manual sync route does not
// hold the HTTP response open for the whole job: Start hands back the run row
// while the work continues, and a second Start joins that run.
func TestTriggerReturnsRunningWithoutWaiting(t *testing.T) {
	store := newFakeStore()
	r := NewRunner(store)
	started := make(chan struct{})
	finished := make(chan struct{})
	release := make(chan struct{})
	if err := r.Register(Job{Type: TypeSessionSample, Interval: time.Minute, Run: func(context.Context) error {
		close(started)
		<-release
		close(finished)
		return nil
	}}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	run, err := r.Trigger(context.Background(), TypeSessionSample)
	if err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	if run.Status != StatusRunning || run.ID == "" {
		t.Fatalf("Trigger returned %+v, want a running run", run)
	}
	waitSignal(t, started, "run start")

	// The job is still blocked, yet Trigger answers again with the same run.
	again, err := r.Trigger(context.Background(), TypeSessionSample)
	if err != nil {
		t.Fatalf("second Trigger: %v", err)
	}
	if again.ID != run.ID || again.Status != StatusRunning {
		t.Fatalf("second Trigger = %+v, want run %s still running", again, run.ID)
	}
	if store.startCount() != 1 {
		t.Fatalf("started %d runs, want 1", store.startCount())
	}

	close(release)
	waitSignal(t, finished, "run finish")
	deadline := time.Now().Add(3 * time.Second)
	for {
		store.mu.Lock()
		recorded := len(store.finishes) > 0
		store.mu.Unlock()
		if recorded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("run was never recorded as finished")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := store.lastFinish(t); got.status != StatusComplete {
		t.Fatalf("finish status = %q, want %q", got.status, StatusComplete)
	}
}

func TestOverdueDelay(t *testing.T) {
	now := time.Date(2025, 7, 12, 20, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		watermark *string
		want      time.Duration
	}{
		{"no watermark runs now", nil, 0},
		{"fresh watermark waits", ptr(now.Add(-10 * time.Second).Format(time.RFC3339)), 50 * time.Second},
		{"stale watermark runs now", ptr(now.Add(-2 * time.Hour).Format(time.RFC3339)), 0},
		{"exactly due runs now", ptr(now.Add(-time.Minute).Format(time.RFC3339)), 0},
		{"corrupt watermark runs now", ptr("not-a-time"), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			if tc.watermark != nil {
				store.settings[attemptKey("x")] = *tc.watermark
			}
			r := NewRunner(store)
			r.Now = func() time.Time { return now }
			st := &jobState{job: Job{Type: "x", Interval: time.Minute}}
			if got := r.overdueDelay(context.Background(), st); got != tc.want {
				t.Fatalf("overdueDelay = %s, want %s", got, tc.want)
			}
		})
	}
}

func ptr(s string) *string { return &s }

func TestBootRunsOverdueJobsOnly(t *testing.T) {
	store := newFakeStore()
	now := time.Date(2025, 7, 12, 20, 0, 0, 0, time.UTC)
	// The poll ran ten seconds ago and is not due for another 59 minutes.
	store.settings[attemptKey("fresh")] = now.Add(-10 * time.Second).Format(time.RFC3339)

	r := NewRunner(store)
	// A fixed clock keeps the test free of shared mutable state; job run ids make
	// the two runs distinguishable.
	r.Now = func() time.Time { return now }
	overdueRan := make(chan struct{}, 1)
	freshRan := make(chan struct{}, 1)
	if err := r.Register(Job{Type: "overdue", Interval: time.Hour, Run: func(context.Context) error {
		overdueRan <- struct{}{}
		return nil
	}}); err != nil {
		t.Fatalf("Register overdue: %v", err)
	}
	if err := r.Register(Job{Type: "fresh", Interval: time.Hour, Run: func(context.Context) error {
		freshRan <- struct{}{}
		return nil
	}}); err != nil {
		t.Fatalf("Register fresh: %v", err)
	}

	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	waitSignal(t, overdueRan, "overdue job at boot")
	noSignal(t, freshRan, "not-yet-due job")
	r.Stop()

	status := r.Status()
	if len(status) != 2 {
		t.Fatalf("status length = %d", len(status))
	}
	if status[0].Last == nil || status[0].Last.Status != StatusComplete {
		t.Fatalf("overdue status = %+v", status[0])
	}
	if status[1].Last != nil {
		t.Fatalf("fresh job ran at boot: %+v", status[1])
	}
	if status[1].NextDue.IsZero() {
		t.Fatal("fresh job must report its next due time")
	}
}

func TestSchedulerRepeatsAndStops(t *testing.T) {
	store := newFakeStore()
	r := NewRunner(store)
	var mu sync.Mutex
	var runs int
	ran := make(chan struct{}, 10)
	if err := r.Register(Job{Type: "tick", Interval: 20 * time.Millisecond, Run: func(context.Context) error {
		mu.Lock()
		runs++
		mu.Unlock()
		ran <- struct{}{}
		return nil
	}}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	waitSignal(t, ran, "first scheduled run")
	waitSignal(t, ran, "second scheduled run")
	r.Stop()

	mu.Lock()
	after := runs
	mu.Unlock()
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	later := runs
	mu.Unlock()
	if later != after {
		t.Fatalf("runs kept going after Stop: %d -> %d", after, later)
	}
	if later < 2 {
		t.Fatalf("runs = %d, want at least 2", later)
	}
}

func TestStopCancelsInFlightRun(t *testing.T) {
	store := newFakeStore()
	r := NewRunner(store)
	started := make(chan struct{})
	if err := r.Register(Job{Type: "slow", Interval: time.Hour, Run: func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	waitSignal(t, started, "in-flight run")

	stopped := make(chan struct{})
	go func() {
		r.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop did not return after cancelling")
	}
	if got := store.lastFinish(t); got.status != StatusFailed {
		t.Fatalf("cancelled run recorded as %q, want failed", got.status)
	}
}

func TestOverduePredicateForcesBootRun(t *testing.T) {
	now := time.Date(2025, 7, 12, 20, 0, 0, 0, time.UTC)
	store := newFakeStore()
	// Both jobs ran a minute ago, so the interval alone would not run them.
	store.settings[attemptKey("resume")] = now.Add(-time.Minute).Format(time.RFC3339)
	store.settings[attemptKey("complete")] = now.Add(-time.Minute).Format(time.RFC3339)

	r := NewRunner(store)
	r.Now = func() time.Time { return now }
	resumed := make(chan struct{}, 1)
	completeRan := make(chan struct{}, 1)
	if err := r.Register(Job{
		Type: "resume", Interval: time.Hour,
		Overdue: func(context.Context) (bool, error) { return true, nil },
		Run:     func(context.Context) error { resumed <- struct{}{}; return nil },
	}); err != nil {
		t.Fatalf("Register resume: %v", err)
	}
	if err := r.Register(Job{
		Type: "complete", Interval: time.Hour,
		Overdue: func(context.Context) (bool, error) { return false, nil },
		Run:     func(context.Context) error { completeRan <- struct{}{}; return nil },
	}); err != nil {
		t.Fatalf("Register complete: %v", err)
	}

	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	waitSignal(t, resumed, "job whose Overdue predicate is true")
	noSignal(t, completeRan, "job whose Overdue predicate is false")
	r.Stop()
}

func TestOverduePredicateErrorFallsBackToWatermark(t *testing.T) {
	now := time.Date(2025, 7, 12, 20, 0, 0, 0, time.UTC)
	store := newFakeStore()
	store.settings[attemptKey("x")] = now.Add(-time.Minute).Format(time.RFC3339)

	r := NewRunner(store)
	r.Now = func() time.Time { return now }
	ran := make(chan struct{}, 1)
	if err := r.Register(Job{
		Type: "x", Interval: time.Hour,
		Overdue: func(context.Context) (bool, error) { return true, errors.New("probe failed") },
		Run:     func(context.Context) error { ran <- struct{}{}; return nil },
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	noSignal(t, ran, "job with a failing overdue check")
	r.Stop()
}

func TestStartIsSingleShot(t *testing.T) {
	store := newFakeStore()
	r := NewRunner(store)
	if err := r.Register(Job{Type: "x", Interval: time.Hour, Run: func(context.Context) error { return nil }}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	if err := r.Start(context.Background()); err == nil {
		t.Fatal("second Start succeeded")
	}
	r.Stop()
	r.Stop() // idempotent
}

func TestRunNowWithStartFailure(t *testing.T) {
	store := newFakeStore()
	store.failStart = true
	r := NewRunner(store)
	if err := r.Register(Job{Type: "x", Interval: time.Minute, Run: func(context.Context) error { return nil }}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, err := r.RunNow(context.Background(), "x"); err == nil {
		t.Fatal("want StartJob error")
	}
}

func TestRunNowAppliesTimeout(t *testing.T) {
	store := newFakeStore()
	r := NewRunner(store)
	if err := r.Register(Job{Type: "timeout", Interval: time.Minute, Timeout: 20 * time.Millisecond, Run: func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
			return nil
		}
	}}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	run, err := r.RunNow(context.Background(), "timeout")
	if err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	if run.Status != StatusFailed || run.Error == "" {
		t.Fatalf("run = %+v, want a timed-out failure", run)
	}
}
