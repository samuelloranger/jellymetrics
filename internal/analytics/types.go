// Package analytics turns persisted ingestion data into the range-scoped views
// the HTTP API exposes.
//
// It owns the rules from docs/analytics-rules.md that are not plain SQL: range
// parsing and UTC half-open windows, play deduplication, coverage and history
// state, peak-hour bucketing in the configured IANA timezone, and freshness
// timestamps read from persisted state only. Nothing here keeps state in
// process memory, so a restart reports the same coverage the database justifies.
package analytics

import (
	"context"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/quality"
)

// Activity sources and playback event names used on the wire.
const (
	SourceActivityLog = "activity_log"
	SourceLive        = "live"

	EventPlaybackStart = "playback_start"
	EventPlaybackStop  = "playback_stop"
)

// Watch statuses for one activity row. A row is one watch, never a start/stop
// pair: in_progress while the sampler still sees the session, ended once the
// session closed with observed seconds attached, and unknown for a historical
// activity-log play with no observed session (no duration is ever invented).
const (
	WatchInProgress = "in_progress"
	WatchEnded      = "ended"
	WatchUnknown    = "unknown"
)

// Coverage values from docs/api-contract.md.
const (
	HistoryObservedRange  = "observed_range"
	HistoryPartial        = "partial"
	HistoryProspective    = "prospective_only"
	HistoryUnsupported    = "unsupported"
	WatchNotTracked       = "not_tracked"
	WatchPartial          = "partial"
	WatchTracked          = "tracked"
	HistoryNotStarted     = "not_started"
	HistoryStatusRunning  = "running"
	HistoryStatusComplete = "complete"
	HistoryStatusFailed   = "failed"
)

// Settings keys this package reads. They mirror internal/app but live here so
// analytics does not depend on the setup service.
const (
	SettingTimezone          = "timezone"
	SettingTrackingStartedAt = "tracking_started_at"
	SettingCatalogSyncedAt   = "catalog_synced_at"
	SettingPollWatermark     = "activity_poll_watermark"
	SettingSamplerAttempt    = "job.session_sample.last_attempt_at"
)

// Play is one unique playback start after live/activity-log deduplication.
type Play struct {
	ID       string
	UserID   string
	UserName string
	ItemID   string
	ItemName string
	ItemType string
	// SeriesName is the parent show for episodes; empty for movies and for
	// episodes whose series row is not in the catalog yet.
	SeriesName string
	// SeriesID is Jellyfin's parent show id for episodes. It is present even
	// when the series row is missing from the catalog, so the client can fetch
	// the show poster instead of the episode frame.
	SeriesID   string
	StartAt    time.Time
	Source     string
	SessionKey string
	// ObservedSeconds is set only for live plays; historical plays never carry
	// an observed duration.
	ObservedSeconds *int64
	// EndedAt, Active, MaxPositionTicks and RuntimeTicks describe the live
	// session behind a live play. They let an activity row merge the matched
	// session's watch (still playing, finished, how far it got) onto the
	// activity-log start instead of showing start and stop as two rows.
	EndedAt          *time.Time
	Active           bool
	MaxPositionTicks int64
	RuntimeTicks     int64
}

// ActivityRow is one watch in a chronological feed: one row per play, never a
// start/stop pair. OccurredAt is when the watch began. DurationSeconds is the
// sampler's credited seconds for the matched live session, or nil when the
// watch has no observed session (historical activity-log rows). RuntimeSeconds
// and FurthestPositionSeconds come from the catalog runtime and the session's
// furthest sampled position, so the client can tell a finished watch from a
// partial one without inferring anything from start/stop row pairs.
type ActivityRow struct {
	ID                      string
	Type                    string
	UserID                  string
	UserName                string
	ItemID                  string
	ItemName                string
	ItemType                string
	SeriesName              string
	SeriesID                string
	OccurredAt              time.Time
	DurationSeconds         *int64
	Source                  string
	Status                  string
	EndedAt                 *time.Time
	RuntimeSeconds          *int64
	FurthestPositionSeconds *int64
}

// UserPlays is one podium row before watch time is attached.
type UserPlays struct {
	UserID   string
	UserName string
	Plays    int
}

// PeakCell is one weekday/hour bucket. Weekday is 1=Monday through 7=Sunday.
type PeakCell struct {
	Weekday int
	Hour    int
	Count   int
}

// TypeCount and ResolutionCount are catalog breakdowns.
type TypeCount struct {
	Type  string
	Count int
}

type ResolutionCount struct {
	Resolution string
	Count      int
}

// CatalogCounts is the raw catalog aggregate read from media_items.
type CatalogCounts struct {
	Total             int
	ByType            []TypeCount
	ByResolution      []ResolutionCount
	ResolutionKnown   int
	BitrateKnown      int
	LastSyncedAtValue *time.Time
}

// Coverage mirrors the API contract's Coverage object.
type Coverage struct {
	HistoryFrom     *time.Time
	HistoryTo       *time.Time
	HistoryStatus   string
	WatchTimeStatus string
}

// Freshness mirrors the API's freshness block.
type Freshness struct {
	CatalogSyncedAt       *time.Time
	ActivityPolledAt      *time.Time
	HistoryImportStatus   string
	LiveTrackingStartedAt *time.Time
}

// PodiumEntry is one ranked user. ObservedWatchSeconds is nil when watch time
// is not tracked for the range.
type PodiumEntry struct {
	UserID               string
	UserName             string
	Plays                int
	ObservedWatchSeconds *int64
}

// PeriodMetrics is one window's headline numbers, used for the
// previous-period comparison on /overview. From/To bound that window.
type PeriodMetrics struct {
	Plays                int
	ObservedWatchSeconds *int64
	ActiveViewers        int
	From                 time.Time
	To                   time.Time
}

// Overview is the /overview payload before JSON encoding. Previous is nil
// for an all-time window, which has no equal-length period before it.
type Overview struct {
	Range                string
	GeneratedAt          time.Time
	Freshness            Freshness
	Coverage             Coverage
	Plays                int
	ObservedWatchSeconds int64
	ActiveViewers        int
	Previous             *PeriodMetrics
	Podium               []PodiumEntry
	RecentActivity       []ActivityRow
	QualityOpenCount     int
}

// TitlePlays is one row of the most-watched leaderboard: episodes grouped by
// their series (ID is the series id, which is also the poster target) and
// everything else by the item itself. ObservedWatchSeconds is nil when watch
// time is not tracked for the range; plays still cover imported history.
type TitlePlays struct {
	ID                   string
	Name                 string
	SeriesID             string
	ItemType             string
	Plays                int
	UniqueViewers        int
	ObservedWatchSeconds *int64
}

// TopTitlesReport is the /top-titles payload.
type TopTitlesReport struct {
	Range      string
	Titles     []TitlePlays
	TotalPlays int
	Coverage   Coverage
}

// Podium is the /podium payload.
type Podium struct {
	Range    string
	Entries  []PodiumEntry
	Coverage Coverage
}

// PeakHoursReport is the /peak-hours payload.
type PeakHoursReport struct {
	Range    string
	Timezone string
	Cells    []PeakCell
	Peak     *PeakCell
	Coverage Coverage
}

// ActivityQuery selects one page of /activity.
type ActivityQuery struct {
	From   time.Time
	To     time.Time
	Cursor string
	Limit  int
}

// ActivityPage is one page of /activity.
type ActivityPage struct {
	Items      []ActivityRow
	NextCursor string
	Coverage   Coverage
}

// CatalogView is the /catalog payload.
type CatalogView struct {
	TotalItems         int
	ByType             []TypeCount
	ByResolution       []ResolutionCount
	ResolutionKnownPct float64
	BitrateKnownPct    float64
	LastSyncedAt       *time.Time
}

// Quality exclusion kinds: one title, or a whole show.
const (
	QualityExclusionItem   = "item"
	QualityExclusionSeries = "series"
)

// IsQualityExclusionKind reports whether kind is one the store accepts.
func IsQualityExclusionKind(kind string) bool {
	return kind == QualityExclusionItem || kind == QualityExclusionSeries
}

// QualityExclusion is one title the household decided never to review.
type QualityExclusion struct {
	Kind     string
	TargetID string
	Label    string
}

// QualityPage is the /quality payload.
type QualityPage struct {
	Items      []quality.Finding
	Exclusions []QualityExclusion
	NextCursor string
}

// HistoryStatus is the /history/status payload.
type HistoryStatus struct {
	Source            string
	Status            string
	ImportedCount     int64
	OldestEntryAt     *time.Time
	NewestEntryAt     *time.Time
	LastPolledAt      *time.Time
	TrackingStartedAt *time.Time
	LastError         string
	Gaps              []ports.HistoryGap
}

// Store is the persistence surface analytics needs. It is satisfied by
// internal/store; tests use a fake.
type Store interface {
	GetSettings(ctx context.Context, keys ...string) (map[string]string, error)
	GetHistoryImportState(ctx context.Context) (ports.HistoryImportState, error)
	ListHistoryGaps(ctx context.Context) ([]ports.HistoryGap, error)

	PlaysInRange(ctx context.Context, from, to time.Time) ([]Play, error)
	ActivityRowsInRange(ctx context.Context, from, to time.Time) ([]ActivityRow, error)
	RecentActivity(ctx context.Context, limit int) ([]ActivityRow, error)
	CountActiveViewers(ctx context.Context, from, to time.Time) (int, error)
	WatchedSecondsInRange(ctx context.Context, from, to time.Time) (int64, error)
	WatchedSecondsByUserInRange(ctx context.Context, from, to time.Time) (map[string]int64, error)
	PlayCountsByUser(ctx context.Context, from, to time.Time) ([]UserPlays, error)
	ListUsers(ctx context.Context) ([]UserPlays, error)
	PeakHoursInRange(ctx context.Context, from, to time.Time, loc *time.Location) ([]PeakCell, error)
	GenrePlaysInRange(ctx context.Context, from, to time.Time, userID string) (GenrePlayCounts, error)
	SessionStatsInRange(ctx context.Context, from, to time.Time, userID string) ([]SessionStat, error)
	// TitleWatchSecondsInRange sums credited sample seconds per leaderboard
	// group (series id for episodes, else item id), clipped to samples whose
	// sample_at falls in the window.
	TitleWatchSecondsInRange(ctx context.Context, from, to time.Time) (map[string]int64, error)
	SeriesPlaysInRange(ctx context.Context, from, to time.Time, userID string) ([]SeriesPlays, error)
	RecentActivityForUser(ctx context.Context, userID string, limit int) ([]ActivityRow, error)
	LiveSessions(ctx context.Context, staleBefore time.Time) ([]LiveSession, error)
	CatalogCounts(ctx context.Context) (CatalogCounts, error)
	CountQualityFindings(ctx context.Context) (int, error)
	QualityFindings(ctx context.Context) ([]quality.Finding, error)
	QualityExclusions(ctx context.Context) ([]QualityExclusion, error)
	ExcludeQualityItem(ctx context.Context, itemID string) (QualityExclusion, error)
	RemoveQualityExclusion(ctx context.Context, kind, targetID string) error
}
