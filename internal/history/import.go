// Package history imports and continuously polls the Jellyfin activity log.
//
// Two properties drive the design:
//
//   - Imported history is durable and idempotent. Every row gets a stable
//     source key and the store ignores duplicates, so overlapping polls and
//     restarted imports can never double-count a play.
//   - Imported history carries plays, never duration. Jellyfin logs playback
//     start and stop as separate entries and pairing them would invent watch
//     time that was never measured. Nothing in this package computes a
//     duration.
package history

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/ports"
)

const (
	// DefaultPageSize is the activity page size for backfill and polling.
	DefaultPageSize = 200

	// PollInterval is how often the activity log is polled.
	PollInterval = 5 * time.Minute

	// PollOverlap re-reads the last ten minutes on every poll so clock skew and
	// a lost tick cannot leave a hole. Duplicates are dropped by source key.
	PollOverlap = 10 * time.Minute

	// PruneGapThreshold is the smallest unexplained jump in the retained log
	// that is treated as Jellyfin pruning entries we never imported. Anything
	// smaller is normal quiet time.
	PruneGapThreshold = time.Hour

	// DowntimeGapThreshold is how stale the poll watermark must be before a
	// pruning check probe is worth an extra request.
	DowntimeGapThreshold = 24 * time.Hour

	// ActivityPollWatermarkKey mirrors the last successful poll into
	// app_settings, where the data model lists it as a required key.
	ActivityPollWatermarkKey = "activity_poll_watermark"

	// maxPages bounds one walk so a misbehaving server cannot spin a job. At
	// DefaultPageSize this covers two million entries per run.
	maxPages = 10_000
)

// Import status values, matching the HistoryStatus API contract.
const (
	StatusNotStarted = "not_started"
	StatusRunning    = "running"
	StatusComplete   = "complete"
	StatusFailed     = "failed"
)

// Gap reasons written to history_gaps.
const (
	GapPrunedBeforeImport = "activity_log_pruned_before_import"
	GapPrunedBeforePoll   = "activity_log_pruned_before_poll"
)

// ActivitySource is the Jellyfin activity-log endpoint this package needs.
type ActivitySource interface {
	ActivityLogEntries(ctx context.Context, q jellyfin.ActivityQuery) (jellyfin.ActivityPage, error)
}

// Importer walks and polls the Jellyfin activity log into ports.Store.
type Importer struct {
	Store  ports.Store
	Source ActivitySource
	// Now is injectable for tests; time.Now when nil.
	Now func() time.Time
	// PageSize overrides DefaultPageSize when positive.
	PageSize int
	// MaxPages overrides the per-walk page guard when positive. Tests use it to
	// prove that hitting the guard fails the run instead of claiming success.
	MaxPages int
	// Logger is optional; slog.Default() when nil.
	Logger *slog.Logger

	// stateMu serialises import-state read-modify-write cycles.
	stateMu sync.Mutex
}

// Result reports what one import or poll run did.
type Result struct {
	Status   string
	Fetched  int
	Inserted int64
	Complete bool
	Resumed  bool
	Oldest   *time.Time
	Newest   *time.Time
	Gaps     []ports.HistoryGap
}

func (i *Importer) now() time.Time {
	if i.Now != nil {
		return i.Now().UTC()
	}
	return time.Now().UTC()
}

func (i *Importer) maxPages() int {
	if i.MaxPages > 0 {
		return i.MaxPages
	}
	return maxPages
}

func (i *Importer) pageSize() int {
	if i.PageSize > 0 {
		return i.PageSize
	}
	return DefaultPageSize
}

func (i *Importer) logger() *slog.Logger {
	if i.Logger != nil {
		return i.Logger
	}
	return slog.Default()
}

// checkpoint is the persisted backfill cursor: how far back the newest-first
// walk has reached, plus how many entries sharing that instant were already
// read. Offset makes equal timestamps resumable without skipping entries.
type checkpoint struct {
	Date   time.Time `json:"date"`
	Offset int       `json:"offset"`
}

func encodeCheckpoint(c checkpoint) string {
	b, err := json.Marshal(c)
	if err != nil {
		// A checkpoint only holds a time and an int; marshalling cannot fail.
		return ""
	}
	return string(b)
}

func decodeCheckpoint(s string) (checkpoint, error) {
	var c checkpoint
	if s == "" {
		return c, nil
	}
	if err := json.Unmarshal([]byte(s), &c); err != nil {
		return checkpoint{}, fmt.Errorf("history: decode checkpoint %q: %w", s, err)
	}
	if c.Offset < 0 {
		return checkpoint{}, fmt.Errorf("history: checkpoint has negative offset %d", c.Offset)
	}
	return c, nil
}

// SourceKey is the stable idempotency key for one activity row.
//
// Jellyfin's numeric entry id is unique and permanent, which makes it the right
// key. When a build omits it, a deterministic hash over the immutable fields
// (type, user, item, instant) stands in: still stable across restarts, still
// collision-free enough for one household's log.
func SourceKey(e jellyfin.ActivityEntry) string {
	if e.ID != 0 {
		return "activity:" + strconv.FormatInt(e.ID, 10)
	}
	sum := sha256.Sum256([]byte(
		e.Type + "|" + e.UserID + "|" + e.ItemID + "|" + e.Date.UTC().Format(time.RFC3339Nano),
	))
	return "activity-h:" + hex.EncodeToString(sum[:])[:32]
}

// entriesToRows converts one page into store rows, dropping duplicates inside
// the page (the same entry can appear twice across an overlap boundary). The
// store stamps imported_at when it persists a row.
func entriesToRows(entries []jellyfin.ActivityEntry) []ports.ActivityEntry {
	rows := make([]ports.ActivityEntry, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		key := SourceKey(e)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		var entryID string
		if e.ID != 0 {
			entryID = strconv.FormatInt(e.ID, 10)
		}
		rows = append(rows, ports.ActivityEntry{
			SourceKey:       key,
			JellyfinEntryID: entryID,
			Type:            canonicalActivityType(e.Type),
			ItemID:          e.ItemID,
			UserID:          e.UserID,
			OccurredAt:      e.Date.UTC(),
		})
	}
	return rows
}

// canonicalActivityType maps the Jellyfin 12.4 activity types to the names the
// store's playback queries and API use. A real 12.4 server logs VideoPlayback
// and VideoPlaybackStopped; playback.start/playback.stop are the canonical
// spellings kept for fixtures, older rows, and the API.
func canonicalActivityType(raw string) string {
	switch strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), "_", ".") {
	case "videoplayback", "playback.start":
		return "playback.start"
	case "videoplaybackstopped", "playback.stop":
		return "playback.stop"
	default:
		return raw
	}
}

func (i *Importer) loadState(ctx context.Context) (ports.HistoryImportState, error) {
	state, err := i.Store.GetHistoryImportState(ctx)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return ports.HistoryImportState{Status: StatusNotStarted}, nil
		}
		return ports.HistoryImportState{}, fmt.Errorf("history: load import state: %w", err)
	}
	if state.Status == "" {
		state.Status = StatusNotStarted
	}
	return state, nil
}

// Backfill walks the whole activity log, newest entry first, resuming from the
// persisted checkpoint. It is safe to call on every boot: a completed import
// costs one empty page, and every insert is idempotent.
func (i *Importer) Backfill(ctx context.Context) (Result, error) {
	state, err := i.loadState(ctx)
	if err != nil {
		return Result{}, err
	}

	start, err := decodeCheckpoint(state.Cursor)
	if err != nil {
		// A corrupt checkpoint must not wedge the import. Restarting from the
		// newest entry re-reads the log; dedupe makes that harmless.
		i.logger().Warn("history: discarding unreadable checkpoint", "error", err)
		start = checkpoint{}
	}
	res := Result{
		Status:  StatusRunning,
		Resumed: !start.Date.IsZero() || start.Offset > 0,
		Oldest:  cloneTime(state.OldestEntryAt),
		Newest:  cloneTime(state.NewestEntryAt),
	}

	if err := i.updateState(ctx, func(st *ports.HistoryImportState) {
		st.Status = StatusRunning
		st.LastError = ""
	}); err != nil {
		return res, err
	}

	cur := start
	limit := i.pageSize()
	exhausted := false
	pageLimit := i.maxPages()
	for page := 0; page < pageLimit; page++ {
		pg, err := i.Source.ActivityLogEntries(ctx, jellyfin.ActivityQuery{
			StartIndex: cur.Offset,
			Limit:      limit,
			MaxDate:    cur.Date,
			Ascending:  false,
		})
		if err != nil {
			i.failImport(ctx, err)
			res.Status = StatusFailed
			return res, fmt.Errorf("history: backfill page %d: %w", page, err)
		}
		res.Fetched += len(pg.Items)

		rows := entriesToRows(pg.Items)
		inserted, err := i.Store.InsertActivityEntries(ctx, rows)
		if err != nil {
			i.failImport(ctx, err)
			res.Status = StatusFailed
			return res, fmt.Errorf("history: insert %d activity entries: %w", len(rows), err)
		}
		res.Inserted += inserted
		res.Oldest, res.Newest = extendRange(res.Oldest, res.Newest, pg.Items)

		// Persist progress after every page: a crash resumes from here, and a
		// concurrent poll's fields are merged rather than overwritten.
		cur = nextCheckpoint(cur, pg.Items)
		pageInserted := inserted
		pageOldest, pageNewest := res.Oldest, res.Newest
		if err := i.updateState(ctx, func(st *ports.HistoryImportState) {
			st.Cursor = encodeCheckpoint(cur)
			st.ImportedCount += pageInserted
			st.OldestEntryAt = earliest(st.OldestEntryAt, pageOldest)
			st.NewestEntryAt = latest(st.NewestEntryAt, pageNewest)
		}); err != nil {
			return res, fmt.Errorf("history: save import progress: %w", err)
		}

		if len(pg.Items) < limit {
			exhausted = true
			break
		}
	}
	if !exhausted {
		// The walk stopped on the page guard, not on the end of the log. Claiming
		// complete here would silently drop the rest of the history.
		err := fmt.Errorf("history: backfill did not reach the end of the log within %d pages", pageLimit)
		i.failImport(ctx, err)
		res.Status = StatusFailed
		return res, err
	}

	if err := i.updateState(ctx, func(st *ports.HistoryImportState) {
		st.Status = StatusComplete
		st.LastError = ""
		st.Cursor = encodeCheckpoint(cur)
	}); err != nil {
		return res, err
	}
	final, err := i.loadState(ctx)
	if err != nil {
		return res, err
	}
	res.Status = StatusComplete
	res.Complete = true
	res.Oldest = final.OldestEntryAt
	res.Newest = final.NewestEntryAt

	// A resumed walk that imported nothing can mean Jellyfin already pruned the
	// tail we were about to read. Probe once and record the hole honestly.
	if res.Resumed && res.Inserted == 0 {
		if gap, ok := i.prunedGap(ctx, start, GapPrunedBeforeImport); ok {
			if err := i.Store.InsertHistoryGap(ctx, gap); err != nil {
				return res, fmt.Errorf("history: record pruned-import gap: %w", err)
			}
			res.Gaps = append(res.Gaps, gap)
		}
	}
	return res, nil
}

// Poll imports everything new in [lastPolledAt-overlap, now]. The overlap is
// re-read every time; stable source keys make the re-read free of double
// counting, and ascending startIndex paging is stable because new entries only
// ever append past the page window.
func (i *Importer) Poll(ctx context.Context) (Result, error) {
	now := i.now()
	state, err := i.loadState(ctx)
	if err != nil {
		return Result{}, err
	}

	res := Result{
		Status: state.Status,
		Oldest: cloneTime(state.OldestEntryAt),
		Newest: cloneTime(state.NewestEntryAt),
	}
	since := now.Add(-PollOverlap)
	if state.LastPolledAt != nil {
		since = state.LastPolledAt.UTC()
	}
	from := since.Add(-PollOverlap)

	var oldestSeen, newestSeen *time.Time
	limit := i.pageSize()
	startIndex := 0
	exhausted := false
	pageLimit := i.maxPages()
	for page := 0; page < pageLimit; page++ {
		pg, err := i.Source.ActivityLogEntries(ctx, jellyfin.ActivityQuery{
			StartIndex: startIndex,
			Limit:      limit,
			MinDate:    from,
			MaxDate:    now,
			Ascending:  true,
		})
		if err != nil {
			i.recordPollFailure(ctx, err)
			return res, fmt.Errorf("history: poll page %d: %w", page, err)
		}
		res.Fetched += len(pg.Items)

		rows := entriesToRows(pg.Items)
		inserted, err := i.Store.InsertActivityEntries(ctx, rows)
		if err != nil {
			i.recordPollFailure(ctx, err)
			return res, fmt.Errorf("history: insert %d polled entries: %w", len(rows), err)
		}
		res.Inserted += inserted

		oldestSeen, newestSeen = extendRange(oldestSeen, newestSeen, pg.Items)

		if len(pg.Items) < limit {
			exhausted = true
			break
		}
		startIndex += len(pg.Items)
	}
	if !exhausted {
		// Do not advance the watermark: the next poll retries the same window.
		err := fmt.Errorf("history: poll did not read the whole window within %d pages", pageLimit)
		i.recordPollFailure(ctx, err)
		return res, err
	}

	// Coverage honesty: if the app was off for a long time, verify that entries
	// from the old watermark still exist on the server before claiming
	// continuous history across the outage.
	if state.LastPolledAt != nil && now.Sub(*state.LastPolledAt) > DowntimeGapThreshold {
		if gap, ok := i.prunedGap(ctx, checkpoint{Date: *state.LastPolledAt}, GapPrunedBeforePoll); ok {
			if err := i.Store.InsertHistoryGap(ctx, gap); err != nil {
				return res, fmt.Errorf("history: record pruned-poll gap: %w", err)
			}
			res.Gaps = append(res.Gaps, gap)
		}
	}

	polledAt := now
	polledInserted := res.Inserted
	seenOldest, seenNewest := oldestSeen, newestSeen
	if err := i.updateState(ctx, func(st *ports.HistoryImportState) {
		st.LastPolledAt = &polledAt
		st.ImportedCount += polledInserted
		st.OldestEntryAt = earliest(st.OldestEntryAt, seenOldest)
		st.NewestEntryAt = latest(st.NewestEntryAt, seenNewest)
		// A poll clears the error only once the import itself is complete;
		// otherwise the failure that stopped the import stays visible.
		if st.Status == StatusComplete {
			st.LastError = ""
		}
	}); err != nil {
		return res, err
	}
	if err := i.Store.SetSetting(ctx, ActivityPollWatermarkKey, jellyfin.FormatTime(now)); err != nil {
		return res, fmt.Errorf("history: save %s: %w", ActivityPollWatermarkKey, err)
	}

	final, err := i.loadState(ctx)
	if err != nil {
		return res, err
	}
	res.Status = final.Status
	res.Complete = final.Status == StatusComplete
	res.Oldest = final.OldestEntryAt
	res.Newest = final.NewestEntryAt
	return res, nil
}

// prunedGap probes the oldest retained entry and returns a gap when the tail of
// the windows we promised to cover no longer exists on the server.
func (i *Importer) prunedGap(ctx context.Context, from checkpoint, reason string) (ports.HistoryGap, bool) {
	if from.Date.IsZero() {
		return ports.HistoryGap{}, false
	}
	pg, err := i.Source.ActivityLogEntries(ctx, jellyfin.ActivityQuery{
		Limit:     1,
		Ascending: true,
	})
	if err != nil {
		i.logger().Warn("history: prune probe failed", "error", err)
		return ports.HistoryGap{}, false
	}
	if len(pg.Items) == 0 {
		return ports.HistoryGap{}, false
	}
	oldestRetained := pg.Items[0].Date.UTC()
	if !oldestRetained.After(from.Date.Add(PruneGapThreshold)) {
		return ports.HistoryGap{}, false
	}
	return ports.HistoryGap{
		FromAt: from.Date.UTC(),
		ToAt:   oldestRetained,
		Reason: reason,
	}, true
}

// updateState applies mutate to the freshest persisted import state and saves
// it. The poll and the backfill both own parts of the singleton row and can
// overlap at boot, so every write is a read-modify-write instead of a blind
// overwrite of a snapshot taken before a long network walk.
func (i *Importer) updateState(ctx context.Context, mutate func(*ports.HistoryImportState)) error {
	i.stateMu.Lock()
	defer i.stateMu.Unlock()

	state, err := i.loadState(ctx)
	if err != nil {
		return err
	}
	mutate(&state)
	state.UpdatedAt = i.now()
	if err := i.Store.SaveHistoryImportState(ctx, state); err != nil {
		return fmt.Errorf("history: save import state: %w", err)
	}
	return nil
}

// failImport marks the import failed. The error is already returned to the
// caller; a bookkeeping failure is only logged.
func (i *Importer) failImport(ctx context.Context, cause error) {
	if err := i.updateState(ctx, func(st *ports.HistoryImportState) {
		st.Status = StatusFailed
		st.LastError = cause.Error()
	}); err != nil {
		i.logger().Warn("history: could not record import failure", "error", err)
	}
}

// recordPollFailure stores the error without touching the import status, so a
// transient network error cannot un-complete a finished import.
func (i *Importer) recordPollFailure(ctx context.Context, cause error) {
	if err := i.updateState(ctx, func(st *ports.HistoryImportState) {
		st.LastError = cause.Error()
	}); err != nil {
		i.logger().Warn("history: could not record poll failure", "error", err)
	}
}

// nextCheckpoint advances a newest-first walk past the page just read.
func nextCheckpoint(cur checkpoint, items []jellyfin.ActivityEntry) checkpoint {
	if len(items) == 0 {
		return cur
	}
	oldest := items[0].Date
	for _, e := range items[1:] {
		if e.Date.Before(oldest) {
			oldest = e.Date
		}
	}
	// Entries at the page's oldest instant may continue past the page. The next
	// request re-reads that instant from the start and must skip exactly the
	// entries already read.
	trailing := 0
	for k := len(items) - 1; k >= 0 && items[k].Date.Equal(oldest); k-- {
		trailing++
	}
	if cur.Date.IsZero() || oldest.Before(cur.Date) {
		return checkpoint{Date: oldest.UTC(), Offset: trailing}
	}
	// The whole page sits on the current boundary instant, so walk deeper into
	// it rather than re-reading the same rows forever.
	return checkpoint{Date: cur.Date, Offset: cur.Offset + len(items)}
}

func extendRange(oldest, newest *time.Time, items []jellyfin.ActivityEntry) (*time.Time, *time.Time) {
	for _, e := range items {
		t := e.Date.UTC()
		oldest = earliest(oldest, &t)
		newest = latest(newest, &t)
	}
	return oldest, newest
}

func earliest(a, b *time.Time) *time.Time {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	case b.Before(*a):
		return b
	default:
		return a
	}
}

func latest(a, b *time.Time) *time.Time {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	case b.After(*a):
		return b
	default:
		return a
	}
}

func cloneTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}
