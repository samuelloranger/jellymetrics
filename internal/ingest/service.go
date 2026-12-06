// Package ingest wires the Jellyfin client into the history importer, the live
// session sampler and the job schedule.
//
// It is the single entry point the app needs: one Service exposes the three
// pieces of ingestion work, a user sync that never filters hidden users, and
// the jobs to register with internal/jobs.
package ingest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/history"
	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/jobs"
	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/sampler"
)

const (
	// ActivityImportInterval re-walks the activity log daily as a safety net in
	// case a poll was lost. A completed walk costs two requests.
	ActivityImportInterval = 24 * time.Hour

	// UserSyncInterval refreshes the user list. Users change rarely and the call
	// is one request.
	UserSyncInterval = 6 * time.Hour

	// pollTimeout bounds one poll so a stalled server cannot hold the slot.
	pollTimeout = 2 * time.Minute

	// importTimeout bounds one backfill walk. Two million entries at 200 per
	// request will not finish in this window, but a wedged connection will stop
	// holding the job.
	importTimeout = 10 * time.Minute

	// sampleTimeout bounds one session sample; the client timeout is far lower.
	sampleTimeout = 30 * time.Second

	// userSyncTimeout bounds one user list fetch.
	userSyncTimeout = time.Minute
)

// UserSource is the Jellyfin users endpoint.
type UserSource interface {
	Users(ctx context.Context) ([]jellyfin.User, error)
}

// Service owns the ingestion side of the app.
type Service struct {
	Store    ports.Store
	Users    UserSource
	Importer *history.Importer
	Sampler  *sampler.Sampler
	// Now is injectable for tests; time.Now when nil.
	Now func() time.Time
	// Logger is optional; slog.Default() when nil.
	Logger *slog.Logger
}

// New builds a Service around a concrete Jellyfin client.
func New(store ports.Store, client *jellyfin.Client) *Service {
	return &Service{
		Store:    store,
		Users:    client,
		Importer: &history.Importer{Store: store, Source: client},
		Sampler:  &sampler.Sampler{Store: store, Source: client},
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

// RunActivityImport walks the whole activity log, resuming any unfinished walk
// from its persisted checkpoint. Setup calls it immediately; the daily job calls
// it again as a safety net.
func (s *Service) RunActivityImport(ctx context.Context) (history.Result, error) {
	if s.Importer == nil {
		return history.Result{}, fmt.Errorf("ingest: history importer is not configured")
	}
	return s.Importer.Backfill(ctx)
}

// RunActivityPoll imports new activity-log rows since the last poll, re-reading
// the ten-minute overlap. Duplicate rows are ignored by source key.
func (s *Service) RunActivityPoll(ctx context.Context) (history.Result, error) {
	if s.Importer == nil {
		return history.Result{}, fmt.Errorf("ingest: history importer is not configured")
	}
	return s.Importer.Poll(ctx)
}

// RunSessionSample samples live sessions once.
func (s *Service) RunSessionSample(ctx context.Context) (sampler.Result, error) {
	if s.Sampler == nil {
		return sampler.Result{}, fmt.Errorf("ingest: session sampler is not configured")
	}
	return s.Sampler.Sample(ctx)
}

// SyncUsers upserts every Jellyfin user, including hidden and disabled ones.
// Jellyfin's own last-activity date is kept as last_seen_at when present,
// because "when did this user last do something" is more useful downstream than
// "when did we last list users"; users with no activity date get the current
// time.
func (s *Service) SyncUsers(ctx context.Context) (int, error) {
	if s.Users == nil {
		return 0, fmt.Errorf("ingest: user source is not configured")
	}
	users, err := s.Users.Users(ctx)
	if err != nil {
		return 0, fmt.Errorf("ingest: list jellyfin users: %w", err)
	}
	now := s.now()
	synced := 0
	for _, u := range users {
		if u.ID == "" {
			continue
		}
		lastSeen := now
		if u.LastActivityDate != nil {
			lastSeen = u.LastActivityDate.UTC()
		}
		if err := s.Store.UpsertUser(ctx, ports.User{
			ID:         u.ID,
			Name:       u.Name,
			IsHidden:   u.IsHidden,
			LastSeenAt: lastSeen,
		}); err != nil {
			return synced, fmt.Errorf("ingest: upsert user %s: %w", u.ID, err)
		}
		synced++
	}
	s.logger().Debug("ingest: synced users", "count", synced)
	return synced, nil
}

// importIncomplete reports whether the history import has not finished yet, so
// a boot resumes it immediately even when the last attempt was recorded minutes
// ago (for example after a graceful shutdown mid-walk).
func (s *Service) importIncomplete(ctx context.Context) (bool, error) {
	state, err := s.Store.GetHistoryImportState(ctx)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return true, nil
		}
		return false, fmt.Errorf("ingest: read import state: %w", err)
	}
	return state.Status != history.StatusComplete, nil
}

// Jobs returns the ingestion schedule. Registering them gives the app the
// immediate-backfill-on-boot behaviour: the import job has no watermark on a
// fresh install, so the runner treats it as overdue and runs it.
func (s *Service) Jobs() []jobs.Job {
	return []jobs.Job{
		{
			Type:     jobs.TypeActivityImport,
			Interval: ActivityImportInterval,
			Timeout:  importTimeout,
			// Resume an interrupted or failed import on the next boot instead of
			// waiting for the daily interval.
			Overdue: s.importIncomplete,
			Run: func(ctx context.Context) error {
				_, err := s.RunActivityImport(ctx)
				return err
			},
		},
		{
			Type:     jobs.TypeActivityPoll,
			Interval: history.PollInterval,
			Timeout:  pollTimeout,
			Run: func(ctx context.Context) error {
				_, err := s.RunActivityPoll(ctx)
				return err
			},
		},
		{
			Type:     jobs.TypeSessionSample,
			Interval: sampler.SampleInterval,
			Timeout:  sampleTimeout,
			Run: func(ctx context.Context) error {
				_, err := s.RunSessionSample(ctx)
				return err
			},
		},
		{
			Type:     jobs.TypeUserSync,
			Interval: UserSyncInterval,
			Timeout:  userSyncTimeout,
			Run: func(ctx context.Context) error {
				_, err := s.SyncUsers(ctx)
				return err
			},
		},
	}
}

// RegisterJobs registers every ingestion job on runner.
func (s *Service) RegisterJobs(runner *jobs.Runner) error {
	for _, job := range s.Jobs() {
		if err := runner.Register(job); err != nil {
			return err
		}
	}
	return nil
}
