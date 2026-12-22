// Package jobs runs JellyMetrics' scheduled work inside the Go process.
//
// Every run is recorded in job_runs through ports.Store (start, finish, status,
// error) and the last attempt is mirrored into app_settings so a restart can
// tell which jobs are overdue. On boot, overdue jobs run immediately and the
// activity import resumes from its own persisted checkpoint; a missing
// watermark simply means "run now".
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// Job types. These strings land in job_runs.job_type and in the sync status
// API, so they are part of the contract.
const (
	TypeActivityImport = "activity_import"
	TypeActivityPoll   = "activity_poll"
	TypeSessionSample  = "session_sample"
	TypeUserSync       = "user_sync"
	TypeCatalogSync    = "catalog_sync"
)

// Job run status values, matching the JobRun API contract.
const (
	StatusRunning  = "running"
	StatusComplete = "complete"
	StatusFailed   = "failed"
)

// finishTimeout bounds the write that closes a run.
const finishTimeout = 5 * time.Second

// Job is one schedulable unit of work.
type Job struct {
	// Type is the stable job identifier written to job_runs.
	Type string
	// Interval is the period between runs. Overdue jobs run at boot.
	Interval time.Duration
	// Timeout bounds a single run when positive.
	Timeout time.Duration
	// Run performs the work. Returning an error marks the run failed; the
	// interval still governs the next attempt.
	Run func(ctx context.Context) error
	// Overdue, when set, can force the job to run at boot regardless of the
	// persisted attempt time. It exists for work that must resume after an
	// interrupted run (an incomplete history import). A nil answer means "use
	// the attempt watermark"; an error is logged and treated as not overdue.
	Overdue func(ctx context.Context) (bool, error)
}

// Status is the operational view of one registered job.
type Status struct {
	Type     string
	Interval time.Duration
	Running  bool
	Last     *ports.JobRun
	NextDue  time.Time
	Runs     int
}

type jobState struct {
	job Job

	// runMu serialises executions of this job. TryLock makes an overlapping
	// trigger a no-op instead of a queue.
	runMu sync.Mutex

	mu       sync.Mutex
	last     *ports.JobRun
	inflight *ports.JobRun
	runs     int
	nextDue  time.Time
}

// Runner owns the in-process schedule.
type Runner struct {
	Store  ports.Store
	Logger *slog.Logger
	// Now is injectable for tests; time.Now when nil.
	Now func() time.Time

	mu      sync.Mutex
	jobs    map[string]*jobState
	order   []string
	started bool
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// NewRunner returns an empty runner bound to store.
func NewRunner(store ports.Store) *Runner {
	return &Runner{Store: store, jobs: map[string]*jobState{}}
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

func (r *Runner) logger() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.Default()
}

// Register adds a job. Types are unique and intervals must be positive.
func (r *Runner) Register(j Job) error {
	if strings.TrimSpace(j.Type) == "" {
		return errors.New("jobs: job type is required")
	}
	if j.Interval <= 0 {
		return fmt.Errorf("jobs: job %q needs a positive interval", j.Type)
	}
	if j.Run == nil {
		return fmt.Errorf("jobs: job %q needs a Run function", j.Type)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.jobs[j.Type]; exists {
		return fmt.Errorf("jobs: job %q is already registered", j.Type)
	}
	r.jobs[j.Type] = &jobState{job: j}
	r.order = append(r.order, j.Type)
	return nil
}

// Start resumes overdue jobs and begins the schedule. It returns immediately.
func (r *Runner) Start(ctx context.Context) error {
	r.mu.Lock()
	if r.started {
		r.mu.Unlock()
		return errors.New("jobs: runner already started")
	}
	if len(r.jobs) == 0 {
		r.mu.Unlock()
		return errors.New("jobs: no jobs registered")
	}
	r.started = true
	runCtx, cancel := context.WithCancel(ctx)
	r.cancel = cancel
	order := append([]string(nil), r.order...)
	r.mu.Unlock()

	if err := r.Store.FailInterruptedJobs(runCtx, r.now()); err != nil {
		r.logger().Warn("jobs: could not close interrupted runs", "error", err)
	}

	for _, name := range order {
		r.mu.Lock()
		st := r.jobs[name]
		r.mu.Unlock()

		delay := r.overdueDelay(runCtx, st)
		if st.job.Overdue != nil {
			due, err := st.job.Overdue(runCtx)
			if err != nil {
				r.logger().Warn("jobs: overdue check failed", "job", st.job.Type, "error", err)
			} else if due {
				delay = 0
			}
		}
		st.mu.Lock()
		st.nextDue = r.now().Add(delay)
		st.mu.Unlock()

		r.wg.Add(1)
		go r.loop(runCtx, st, delay)
	}
	return nil
}

// Stop cancels the schedule and waits for in-flight runs to return.
func (r *Runner) Stop() {
	r.mu.Lock()
	cancel := r.cancel
	started := r.started
	r.started = false
	r.cancel = nil
	r.mu.Unlock()
	if !started {
		return
	}
	if cancel != nil {
		cancel()
	}
	r.wg.Wait()
}

func (r *Runner) loop(ctx context.Context, st *jobState, delay time.Duration) {
	defer r.wg.Done()

	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		r.runOnce(ctx, st)

		// The interval is measured from the end of the run, so a slow job does
		// not stack up a backlog of immediate catch-up runs.
		next := r.now().Add(st.job.Interval)
		st.mu.Lock()
		st.nextDue = next
		st.mu.Unlock()
		timer.Reset(st.job.Interval)
	}
}

// overdueDelay returns how long until this job is due. Zero means run now.
func (r *Runner) overdueDelay(ctx context.Context, st *jobState) time.Duration {
	key := attemptKey(st.job.Type)
	raw, err := r.Store.GetSetting(ctx, key)
	if err != nil {
		if !errors.Is(err, ports.ErrNotFound) {
			r.logger().Warn("jobs: could not read last attempt", "job", st.job.Type, "error", err)
		}
		return 0
	}
	last, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		r.logger().Warn("jobs: unreadable last attempt", "job", st.job.Type, "value", raw)
		return 0
	}
	due := last.Add(st.job.Interval)
	if !due.After(r.now()) {
		return 0
	}
	return due.Sub(r.now())
}

// runOnce executes one scheduled run, skipping it when the previous run of the
// same job is still in progress.
func (r *Runner) runOnce(ctx context.Context, st *jobState) {
	if !st.runMu.TryLock() {
		r.logger().Debug("jobs: previous run still in progress, skipping", "job", st.job.Type)
		return
	}
	defer st.runMu.Unlock()

	run, err := r.Store.StartJob(ctx, st.job.Type, r.now())
	if err != nil {
		r.logger().Error("jobs: could not record job start", "job", st.job.Type, "error", err)
		return
	}
	r.execute(ctx, st, run)
}

// RunNow triggers a job immediately and waits for it to finish. When the job is
// already running it returns that in-flight run instead of starting a second
// one, so a user-triggered sync can never double-run.
func (r *Runner) RunNow(ctx context.Context, jobType string) (ports.JobRun, error) {
	st, err := r.state(jobType)
	if err != nil {
		return ports.JobRun{}, err
	}
	if run, ok := r.inflight(st); ok {
		return run, nil
	}
	if !st.runMu.TryLock() {
		if run, ok := r.inflight(st); ok {
			return run, nil
		}
		return ports.JobRun{}, fmt.Errorf("jobs: %q is already running", jobType)
	}
	defer st.runMu.Unlock()

	run, err := r.Store.StartJob(ctx, jobType, r.now())
	if err != nil {
		return ports.JobRun{}, fmt.Errorf("jobs: start %q: %w", jobType, err)
	}
	return r.execute(ctx, st, run), nil
}

// Trigger launches a job immediately and returns as soon as its run row exists,
// without waiting for the work to finish. The returned run is the caller's
// handle: its status is "running" while a detached goroutine performs the job,
// and /sync/status reports the final outcome. An in-flight run of the same job
// is returned instead of starting a second one.
func (r *Runner) Trigger(ctx context.Context, jobType string) (ports.JobRun, error) {
	st, err := r.state(jobType)
	if err != nil {
		return ports.JobRun{}, err
	}
	if run, ok := r.inflight(st); ok {
		return run, nil
	}
	if !st.runMu.TryLock() {
		if run, ok := r.inflight(st); ok {
			return run, nil
		}
		return ports.JobRun{}, fmt.Errorf("jobs: %q is already running", jobType)
	}

	run, err := r.Store.StartJob(ctx, jobType, r.now())
	if err != nil {
		st.runMu.Unlock()
		return ports.JobRun{}, fmt.Errorf("jobs: start %q: %w", jobType, err)
	}
	st.mu.Lock()
	st.inflight = &run
	st.mu.Unlock()

	go func() {
		// The goroutine owns the run lock until execute finishes; a second
		// Trigger during this window returns the in-flight run above.
		defer st.runMu.Unlock()
		r.execute(ctx, st, run)
	}()
	return run, nil
}

// execute performs the run, records the outcome and mirrors the attempt time.
func (r *Runner) execute(ctx context.Context, st *jobState, run ports.JobRun) ports.JobRun {
	st.mu.Lock()
	st.inflight = &run
	st.mu.Unlock()

	runCtx := ctx
	var cancel context.CancelFunc
	if st.job.Timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, st.job.Timeout)
	}

	runErr := st.job.Run(runCtx)
	if cancel != nil {
		cancel()
	}

	status := StatusComplete
	errText := ""
	if runErr != nil {
		status = StatusFailed
		errText = runErr.Error()
	}
	finishedAt := r.now()
	run.Status = status
	run.FinishedAt = &finishedAt
	run.Error = errText

	// A timed-out run, or one cut short by shutdown, must still be closed in
	// job_runs, so this write outlives both contexts.
	finishCtx, cancelFinish := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancelFinish()
	if err := r.Store.FinishJob(finishCtx, run.ID, status, finishedAt, errText); err != nil {
		r.logger().Error("jobs: could not record job finish", "job", st.job.Type, "error", err)
	}

	st.mu.Lock()
	st.inflight = nil
	st.last = &run
	st.runs++
	st.mu.Unlock()

	if err := r.Store.SetSetting(ctx, attemptKey(st.job.Type), finishedAt.UTC().Format(time.RFC3339)); err != nil {
		r.logger().Warn("jobs: could not save last attempt", "job", st.job.Type, "error", err)
	}

	if runErr != nil {
		r.logger().Warn("jobs: run failed", "job", st.job.Type, "error", runErr)
	}
	return run
}

func (r *Runner) state(jobType string) (*jobState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.jobs[jobType]
	if !ok {
		return nil, fmt.Errorf("jobs: unknown job %q", jobType)
	}
	return st, nil
}

func (r *Runner) inflight(st *jobState) (ports.JobRun, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.inflight == nil {
		return ports.JobRun{}, false
	}
	return *st.inflight, true
}

// Status returns one snapshot per registered job, in registration order.
func (r *Runner) Status() []Status {
	r.mu.Lock()
	order := append([]string(nil), r.order...)
	jobs := make(map[string]*jobState, len(r.jobs))
	for k, v := range r.jobs {
		jobs[k] = v
	}
	r.mu.Unlock()

	out := make([]Status, 0, len(order))
	for _, name := range order {
		st := jobs[name]
		st.mu.Lock()
		s := Status{
			Type:     st.job.Type,
			Interval: st.job.Interval,
			Running:  st.inflight != nil,
			NextDue:  st.nextDue,
			Runs:     st.runs,
		}
		if st.last != nil {
			last := *st.last
			s.Last = &last
		}
		st.mu.Unlock()
		out = append(out, s)
	}
	return out
}

// attemptKey is the app_settings key holding the last attempt of a job.
func attemptKey(jobType string) string { return "job." + jobType + ".last_attempt_at" }
