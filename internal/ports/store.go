package ports

import (
	"context"
	"errors"
	"time"
)

var ErrNotFound = errors.New("not found")

type User struct {
	ID         string
	Name       string
	IsHidden   bool
	LastSeenAt time.Time
}

type ActivityEntry struct {
	SourceKey       string
	JellyfinEntryID string
	Type            string
	ItemID          string
	UserID          string
	OccurredAt      time.Time
}

type ObservedSession struct {
	SessionKey        string
	UserID            string
	ItemID            string
	LastPositionTicks int64
	LastSampleAt      time.Time
	ObservedSeconds   int64
	IsActive          bool
}

type ObservedSample struct {
	SessionKey      string
	UserID          string
	ItemID          string
	SampleAt        time.Time
	PositionTicks   int64
	ObservedSeconds int64
	PlayMethod      string
	DeviceName      string
	ClientName      string
	Active          bool
	// Paused is the player's own pause state. A paused session is still open
	// and keeps being sampled; only the live panel reads this flag.
	Paused bool
}

// MediaItemStub is the little a live session knows about the item it plays.
// The sampler records it so a play of an item the daily catalog sync has not
// seen yet still has a name, a type and a parent show.
type MediaItemStub struct {
	ID         string
	Name       string
	Type       string
	SeriesID   string
	SeriesName string
	SeenAt     time.Time
}

type HistoryImportState struct {
	Status        string
	Cursor        string
	ImportedCount int64
	OldestEntryAt *time.Time
	NewestEntryAt *time.Time
	LastPolledAt  *time.Time
	LastError     string
	UpdatedAt     time.Time
}

type HistoryGap struct {
	FromAt time.Time
	ToAt   time.Time
	Reason string
}

type JobRun struct {
	ID         string
	JobType    string
	Status     string
	StartedAt  time.Time
	FinishedAt *time.Time
	Error      string
}

// Store is the Wave 1 persistence boundary shared by the backend foundation
// and ingestion lanes. Implementations live in internal/store.
type Store interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error

	UpsertUser(ctx context.Context, user User) error
	InsertActivityEntries(ctx context.Context, entries []ActivityEntry) (inserted int64, err error)

	// ListResumableSessions returns every open session, plus the ones closed at
	// or after closedSince that a reappearing player may still continue.
	ListResumableSessions(ctx context.Context, closedSince time.Time) ([]ObservedSession, error)
	SaveObservedSample(ctx context.Context, sample ObservedSample) error
	// EnsureMediaItem records what a live session is playing without touching a
	// row the catalog already synced.
	EnsureMediaItem(ctx context.Context, item MediaItemStub) error

	GetHistoryImportState(ctx context.Context) (HistoryImportState, error)
	SaveHistoryImportState(ctx context.Context, state HistoryImportState) error
	InsertHistoryGap(ctx context.Context, gap HistoryGap) error

	StartJob(ctx context.Context, jobType string, startedAt time.Time) (JobRun, error)
	FinishJob(ctx context.Context, id, status string, finishedAt time.Time, jobErr string) error
	// FailInterruptedJobs closes runs a previous process left marked running.
	FailInterruptedJobs(ctx context.Context, at time.Time) error
}
