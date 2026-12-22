package analytics

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/quality"
)

// ErrInvalidExclusionKind is returned for an exclusion kind the contract does
// not define.
var ErrInvalidExclusionKind = errors.New("invalid quality exclusion kind")

// Service composes the persistent reads into the API's range-scoped views.
type Service struct {
	store Store
	// Now is injectable for tests; time.Now when nil.
	Now func() time.Time
}

// New builds a Service over store.
func New(store Store) *Service { return &Service{store: store} }

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// resolveWindow loads the persisted context once and evaluates the request
// against it.
func (s *Service) resolveWindow(ctx context.Context, req RangeRequest) (Window, string, contextInfo, time.Time, error) {
	now := s.now()
	if err := ValidateRangeRequest(req); err != nil {
		return Window{}, "", contextInfo{}, now, err
	}
	info, err := s.loadContext(ctx)
	if err != nil {
		return Window{}, "", contextInfo{}, now, err
	}
	window, label, err := ResolveRangeWindow(req, now, info.historyFloor())
	if err != nil {
		return Window{}, "", info, now, err
	}
	return window, label, info, now, nil
}

// Overview answers "how much watching happened, and who is driving it?".
func (s *Service) Overview(ctx context.Context, req RangeRequest) (Overview, error) {
	window, label, info, now, err := s.resolveWindow(ctx, req)
	if err != nil {
		return Overview{}, err
	}
	coverage := info.coverageAt(window, now)

	plays, err := s.store.PlaysInRange(ctx, window.From, window.To)
	if err != nil {
		return Overview{}, fmt.Errorf("analytics: overview plays: %w", err)
	}
	watched, err := s.store.WatchedSecondsInRange(ctx, window.From, window.To)
	if err != nil {
		return Overview{}, fmt.Errorf("analytics: overview watch time: %w", err)
	}
	viewers, err := s.store.CountActiveViewers(ctx, window.From, window.To)
	if err != nil {
		return Overview{}, fmt.Errorf("analytics: overview viewers: %w", err)
	}
	counts, err := s.store.PlayCountsByUser(ctx, window.From, window.To)
	if err != nil {
		return Overview{}, fmt.Errorf("analytics: overview podium: %w", err)
	}
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		return Overview{}, fmt.Errorf("analytics: overview users: %w", err)
	}
	watchedByUser, err := s.store.WatchedSecondsByUserInRange(ctx, window.From, window.To)
	if err != nil {
		return Overview{}, fmt.Errorf("analytics: overview per-user time: %w", err)
	}
	recent, err := s.store.RecentActivity(ctx, recentActivityLimit)
	if err != nil {
		return Overview{}, fmt.Errorf("analytics: overview recent activity: %w", err)
	}
	openQuality, err := s.store.CountQualityFindings(ctx)
	if err != nil {
		return Overview{}, fmt.Errorf("analytics: overview quality count: %w", err)
	}

	// Previous-period comparison: the equal-length window immediately before
	// this one, over the same three headline numbers. All-time has none, and
	// neither does a window whose predecessor starts before the known history:
	// comparing against a half-empty period would invent growth.
	var previous *PeriodMetrics
	if label != string(RangeAll) {
		if prevWindow, ok := window.Previous(); ok && !prevWindow.From.Before(info.historyFloor()) {
			previous, err = s.periodMetrics(ctx, prevWindow, info.trackingStarted)
			if err != nil {
				return Overview{}, err
			}
		}
	}

	return Overview{
		Range:                label,
		GeneratedAt:          now,
		Freshness:            info.freshness(),
		Coverage:             coverage,
		Plays:                len(plays),
		ObservedWatchSeconds: watched,
		ActiveViewers:        viewers,
		Previous:             previous,
		Podium:               podiumEntries(withZeroPlayUsers(counts, users), watchedByUser, coverage.WatchTimeStatus, overviewPodiumLimit),
		RecentActivity:       recent,
		QualityOpenCount:     openQuality,
	}, nil
}

// periodMetrics reads the three headline numbers for one window. Watch time is
// nil unless tracking covered the whole window.
func (s *Service) periodMetrics(ctx context.Context, window Window, tracking *time.Time) (*PeriodMetrics, error) {
	plays, err := s.store.PlaysInRange(ctx, window.From, window.To)
	if err != nil {
		return nil, fmt.Errorf("analytics: previous period plays: %w", err)
	}
	var watched *int64
	if tracking != nil && !window.From.Before(*tracking) {
		seconds, err := s.store.WatchedSecondsInRange(ctx, window.From, window.To)
		if err != nil {
			return nil, fmt.Errorf("analytics: previous period watch time: %w", err)
		}
		watched = &seconds
	}
	viewers, err := s.store.CountActiveViewers(ctx, window.From, window.To)
	if err != nil {
		return nil, fmt.Errorf("analytics: previous period viewers: %w", err)
	}
	return &PeriodMetrics{
		Plays:                len(plays),
		ObservedWatchSeconds: watched,
		ActiveViewers:        viewers,
		From:                 window.From,
		To:                   window.To,
	}, nil
}

const (
	recentActivityLimit  = 12
	overviewPodiumLimit  = 10
	fullPodiumLimit      = 50
	activityDefaultLimit = 50
)

// Podium ranks users by play count. Observed watch time is secondary context
// and stays nil when watch time is not tracked for the range.
func (s *Service) Podium(ctx context.Context, req RangeRequest) (Podium, error) {
	window, label, info, now, err := s.resolveWindow(ctx, req)
	if err != nil {
		return Podium{}, err
	}
	coverage := info.coverageAt(window, now)
	counts, err := s.store.PlayCountsByUser(ctx, window.From, window.To)
	if err != nil {
		return Podium{}, fmt.Errorf("analytics: podium plays: %w", err)
	}
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		return Podium{}, fmt.Errorf("analytics: podium users: %w", err)
	}
	watchedByUser, err := s.store.WatchedSecondsByUserInRange(ctx, window.From, window.To)
	if err != nil {
		return Podium{}, fmt.Errorf("analytics: podium watch time: %w", err)
	}
	return Podium{
		Range:    label,
		Entries:  podiumEntries(withZeroPlayUsers(counts, users), watchedByUser, coverage.WatchTimeStatus, fullPodiumLimit),
		Coverage: coverage,
	}, nil
}

// withZeroPlayUsers adds every known user missing from counts, so the podium
// lists people with no plays in the range at 0. Ordering matches
// PlayCountsByUser: plays descending, then name ascending.
func withZeroPlayUsers(counts, users []UserPlays) []UserPlays {
	out := make([]UserPlays, 0, len(counts)+len(users))
	out = append(out, counts...)
	seen := make(map[string]struct{}, len(counts))
	for _, row := range counts {
		seen[row.UserID] = struct{}{}
	}
	for _, user := range users {
		if user.UserID == "" {
			continue
		}
		if _, ok := seen[user.UserID]; ok {
			continue
		}
		out = append(out, user)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Plays != out[j].Plays {
			return out[i].Plays > out[j].Plays
		}
		if out[i].UserName != out[j].UserName {
			return out[i].UserName < out[j].UserName
		}
		return out[i].UserID < out[j].UserID
	})
	return out
}

func podiumEntries(counts []UserPlays, watchedByUser map[string]int64, watchStatus string, limit int) []PodiumEntry {
	entries := make([]PodiumEntry, 0, len(counts))
	for _, row := range counts {
		if row.UserID == "" {
			continue
		}
		entry := PodiumEntry{UserID: row.UserID, UserName: row.UserName, Plays: row.Plays}
		if watchStatus != WatchNotTracked {
			seconds := watchedByUser[row.UserID]
			entry.ObservedWatchSeconds = &seconds
		}
		entries = append(entries, entry)
	}
	// Observed watch time decides the ladder. Plays break ties so a user with
	// real observation outranks one with none, and the name keeps it stable.
	// When watch time is not tracked at all, plays are the only honest rank.
	sort.SliceStable(entries, func(i, j int) bool {
		if watchStatus != WatchNotTracked {
			left, right := *entries[i].ObservedWatchSeconds, *entries[j].ObservedWatchSeconds
			if left != right {
				return left > right
			}
		}
		if entries[i].Plays != entries[j].Plays {
			return entries[i].Plays > entries[j].Plays
		}
		return entries[i].UserName < entries[j].UserName
	})
	if limit > 0 && len(entries) > limit {
		entries = entries[:limit]
	}
	return entries
}

// PeakHours buckets deduplicated play starts by local weekday and hour.
func (s *Service) PeakHours(ctx context.Context, req RangeRequest) (PeakHoursReport, error) {
	window, label, info, now, err := s.resolveWindow(ctx, req)
	if err != nil {
		return PeakHoursReport{}, err
	}
	cells, err := s.store.PeakHoursInRange(ctx, window.From, window.To, info.location)
	if err != nil {
		return PeakHoursReport{}, fmt.Errorf("analytics: peak hours: %w", err)
	}
	if len(cells) == 0 {
		cells = PeakCells(nil, info.location)
	}
	return PeakHoursReport{
		Range:    label,
		Timezone: info.timezoneName,
		Cells:    cells,
		Peak:     PeakOf(cells),
		Coverage: info.coverageAt(window, now),
	}, nil
}

// Activity returns one cursor page of merged, deduplicated playback rows.
func (s *Service) Activity(ctx context.Context, query ActivityQuery) (ActivityPage, error) {
	window, err := ResolveActivityWindow(query.From, query.To, s.now())
	if err != nil {
		return ActivityPage{}, err
	}
	cursor, err := DecodeActivityCursor(query.Cursor)
	if err != nil {
		return ActivityPage{}, err
	}
	rows, err := s.store.ActivityRowsInRange(ctx, window.From, window.To)
	if err != nil {
		return ActivityPage{}, fmt.Errorf("analytics: activity rows: %w", err)
	}
	info, err := s.loadContext(ctx)
	if err != nil {
		return ActivityPage{}, err
	}
	page := paginateActivity(rows, cursor, PageSizeOrDefault(query.Limit))
	page.Coverage = info.coverageAt(window, s.now())
	return page, nil
}

// paginateActivity slices rows already sorted newest-first. The cursor is
// keyset, so rows inserted above the cursor between page loads are simply not
// revisited.
func paginateActivity(rows []ActivityRow, cursor *ActivityCursor, limit int) ActivityPage {
	page := ActivityPage{Items: []ActivityRow{}}
	start := 0
	if cursor != nil {
		for start < len(rows) && !activityRowAfterCursor(rows[start], cursor) {
			start++
		}
	}
	if start >= len(rows) {
		return page
	}
	end := start + limit
	if end > len(rows) {
		end = len(rows)
	}
	page.Items = append(page.Items, rows[start:end]...)
	if end < len(rows) {
		last := rows[end-1]
		page.NextCursor = EncodeActivityCursor(last.OccurredAt, last.ID)
	}
	return page
}

// activityRowAfterCursor reports whether row sorts strictly after the cursor in
// the store's (occurred_at DESC, source_entry_key DESC) order.
func activityRowAfterCursor(row ActivityRow, cursor *ActivityCursor) bool {
	if row.OccurredAt.Equal(cursor.OccurredAt) {
		return row.ID < cursor.ID
	}
	return row.OccurredAt.Before(cursor.OccurredAt)
}

// PageSizeOrDefault is the activity page size helper.
func PageSizeOrDefault(limit int) int {
	if limit <= 0 {
		return activityDefaultLimit
	}
	return PageSize(limit)
}

// Catalog reports library counts and metadata coverage.
func (s *Service) Catalog(ctx context.Context) (CatalogView, error) {
	counts, err := s.store.CatalogCounts(ctx)
	if err != nil {
		return CatalogView{}, fmt.Errorf("analytics: catalog counts: %w", err)
	}
	return CatalogView{
		TotalItems:         counts.Total,
		ByType:             counts.ByType,
		ByResolution:       counts.ByResolution,
		ResolutionKnownPct: knownPercent(counts.ResolutionKnown, counts.Total),
		BitrateKnownPct:    knownPercent(counts.BitrateKnown, counts.Total),
		LastSyncedAt:       cloneTime(counts.LastSyncedAtValue),
	}, nil
}

func knownPercent(known, total int) float64 {
	if total <= 0 {
		return 0
	}
	return float64(known) * 100 / float64(total)
}

// Quality returns one cursor page of the sorted, read-only findings.
func (s *Service) Quality(ctx context.Context, cursor string) (QualityPage, error) {
	offset, err := DecodeCursor(cursor)
	if err != nil {
		return QualityPage{}, err
	}
	findings, err := s.store.QualityFindings(ctx)
	if err != nil {
		return QualityPage{}, fmt.Errorf("analytics: quality findings: %w", err)
	}
	exclusions, err := s.store.QualityExclusions(ctx)
	if err != nil {
		return QualityPage{}, fmt.Errorf("analytics: quality exclusions: %w", err)
	}
	page := QualityPage{Items: []quality.Finding{}, Exclusions: exclusions}
	if offset >= len(findings) {
		return page, nil
	}
	end := offset + PageSize(0)
	if end > len(findings) {
		end = len(findings)
	}
	page.Items = append(page.Items, findings[offset:end]...)
	if end < len(findings) {
		page.NextCursor = EncodeCursor(end)
	}
	return page, nil
}

// HistoryStatus reports the durable activity-log import state and its gaps.
func (s *Service) HistoryStatus(ctx context.Context) (HistoryStatus, error) {
	info, err := s.loadContext(ctx)
	if err != nil {
		return HistoryStatus{}, err
	}
	gaps := info.gaps
	if gaps == nil {
		gaps = []ports.HistoryGap{}
	}
	return HistoryStatus{
		Source:            "jellyfin_activity_log",
		Status:            info.state.Status,
		ImportedCount:     info.state.ImportedCount,
		OldestEntryAt:     cloneTime(info.state.OldestEntryAt),
		NewestEntryAt:     cloneTime(info.state.NewestEntryAt),
		LastPolledAt:      cloneTime(info.polledAt),
		TrackingStartedAt: cloneTime(info.trackingStarted),
		LastError:         info.state.LastError,
		Gaps:              gaps,
	}, nil
}

// ExcludeQualityItem hides a title from the review shortlist. An episode is
// ignored with its whole show; a movie ignores itself.
func (s *Service) ExcludeQualityItem(ctx context.Context, itemID string) (QualityExclusion, error) {
	exclusion, err := s.store.ExcludeQualityItem(ctx, itemID)
	if err != nil {
		return QualityExclusion{}, fmt.Errorf("analytics: exclude quality item: %w", err)
	}
	return exclusion, nil
}

// RemoveQualityExclusion puts an ignored title back on the shortlist.
func (s *Service) RemoveQualityExclusion(ctx context.Context, kind, targetID string) error {
	if !IsQualityExclusionKind(kind) {
		return ErrInvalidExclusionKind
	}
	if err := s.store.RemoveQualityExclusion(ctx, kind, targetID); err != nil {
		return fmt.Errorf("analytics: remove quality exclusion: %w", err)
	}
	return nil
}
