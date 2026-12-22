package analytics

import (
	"context"
	"fmt"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/sampler"
)

// samplerStaleAfter is how old the last persisted sampling attempt may be
// before watch-time coverage degrades to partial. Three sample intervals mean a
// live schedule keeps coverage current while a stopped process does not.
const samplerStaleAfter = 3 * sampler.SampleInterval

// contextInfo is the persisted state one request needs, loaded once.
type contextInfo struct {
	timezoneName    string
	location        *time.Location
	trackingStarted *time.Time
	catalogSynced   *time.Time
	polledAt        *time.Time
	samplerLast     *time.Time
	state           ports.HistoryImportState
	gaps            []ports.HistoryGap
}

func (s *Service) loadContext(ctx context.Context) (contextInfo, error) {
	values, err := s.store.GetSettings(ctx,
		SettingTimezone,
		SettingTrackingStartedAt,
		SettingCatalogSyncedAt,
		SettingPollWatermark,
		SettingSamplerAttempt,
	)
	if err != nil {
		return contextInfo{}, fmt.Errorf("analytics: read settings: %w", err)
	}
	state, err := s.store.GetHistoryImportState(ctx)
	if err != nil {
		return contextInfo{}, fmt.Errorf("analytics: read history state: %w", err)
	}
	gaps, err := s.store.ListHistoryGaps(ctx)
	if err != nil {
		return contextInfo{}, fmt.Errorf("analytics: read history gaps: %w", err)
	}
	info := contextInfo{state: state, gaps: gaps}
	if info.state.Status == "" {
		info.state.Status = HistoryNotStarted
	}
	info.location, info.timezoneName = loadLocation(values[SettingTimezone])
	info.trackingStarted = parseSettingTime(values, SettingTrackingStartedAt)
	info.catalogSynced = parseSettingTime(values, SettingCatalogSyncedAt)
	info.samplerLast = parseSettingTime(values, SettingSamplerAttempt)
	info.polledAt = state.LastPolledAt
	if info.polledAt == nil {
		info.polledAt = parseSettingTime(values, SettingPollWatermark)
	}
	return info, nil
}

// historyFloor is the oldest instant the app knows anything about: the oldest
// imported entry, else the tracking start, else Epoch.
func (info contextInfo) historyFloor() time.Time {
	switch {
	case info.state.OldestEntryAt != nil:
		return *info.state.OldestEntryAt
	case info.trackingStarted != nil:
		return *info.trackingStarted
	default:
		return Epoch
	}
}

// loadLocation resolves the configured IANA zone, falling back to UTC.
func loadLocation(name string) (*time.Location, string) {
	loc, err := time.LoadLocation(name)
	if err != nil || loc == nil {
		return time.UTC, "UTC"
	}
	return loc, loc.String()
}

func parseSettingTime(values map[string]string, key string) *time.Time {
	raw := values[key]
	if raw == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil
	}
	parsed = parsed.UTC()
	return &parsed
}

// coverageAt evaluates both coverage axes for one window. Coverage is computed
// from persisted import/sampling state, never from process memory.
func (info contextInfo) coverageAt(window Window, now time.Time) Coverage {
	return Coverage{
		HistoryFrom:     cloneTime(info.state.OldestEntryAt),
		HistoryTo:       cloneTime(info.state.NewestEntryAt),
		HistoryStatus:   historyStatus(window, info.state, info.gaps, info.trackingStarted),
		WatchTimeStatus: watchTimeStatus(window, info.trackingStarted, info.samplerLast, now),
	}
}

func (info contextInfo) freshness() Freshness {
	return Freshness{
		CatalogSyncedAt:       cloneTime(info.catalogSynced),
		ActivityPolledAt:      cloneTime(info.polledAt),
		HistoryImportStatus:   info.state.Status,
		LiveTrackingStartedAt: cloneTime(info.trackingStarted),
	}
}

// historyStatus applies docs/analytics-rules.md:
//   - observed_range only when a completed import covers the range's start and
//     no known gap overlaps it;
//   - partial for incomplete imports, known gaps, or ranges older than the
//     imported history;
//   - prospective_only when tracking exists but no import bounds do;
//   - unsupported when there is neither.
func historyStatus(window Window, state ports.HistoryImportState, gaps []ports.HistoryGap, tracking *time.Time) string {
	if state.OldestEntryAt == nil || state.NewestEntryAt == nil {
		if tracking != nil {
			return HistoryProspective
		}
		return HistoryUnsupported
	}
	if state.Status != HistoryStatusComplete {
		return HistoryPartial
	}
	if window.From.Before(*state.OldestEntryAt) {
		return HistoryPartial
	}
	for _, gap := range gaps {
		if gapOverlaps(gap, window) {
			return HistoryPartial
		}
	}
	return HistoryObservedRange
}

func gapOverlaps(gap ports.HistoryGap, window Window) bool {
	return gap.FromAt.Before(window.To) && gap.ToAt.After(window.From)
}

// watchTimeStatus degrades honestly: not_tracked before setup, partial when the
// window reaches before tracking began or persisted sampling is stale, tracked
// only when observation covers the whole window and is current.
func watchTimeStatus(window Window, tracking, samplerLast *time.Time, now time.Time) string {
	if tracking == nil {
		return WatchNotTracked
	}
	if window.From.Before(*tracking) {
		return WatchPartial
	}
	if samplerLast == nil || now.Sub(*samplerLast) > samplerStaleAfter {
		return WatchPartial
	}
	return WatchTracked
}

func cloneTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}
