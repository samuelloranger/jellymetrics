package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), Options{Path: filepath.Join(t.TempDir(), "app.db")})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return s
}

func TestOpenAppliesMigrationsAndPragmas(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	tables := []string{
		"app_settings", "users", "libraries", "media_items", "media_item_genres",
		"activity_log_entries", "observed_sessions", "observed_samples",
		"history_import_state", "history_gaps", "quality_findings", "job_runs",
	}
	for _, table := range tables {
		var name string
		err := s.read.QueryRowContext(ctx,
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name)
		if err != nil {
			t.Fatalf("table %q missing: %v", table, err)
		}
	}

	latest, err := LatestSchemaVersion()
	if err != nil {
		t.Fatalf("LatestSchemaVersion: %v", err)
	}
	version, err := s.SchemaVersion(ctx)
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	if version != latest {
		t.Fatalf("schema version = %d, want %d", version, latest)
	}

	for _, tc := range []struct {
		name string
		db   *sql.DB
		want int
	}{
		{"writer journal_mode", s.write, 0},
		{"reader journal_mode", s.read, 0},
	} {
		var mode string
		if err := tc.db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if mode != "wal" {
			t.Fatalf("%s = %q, want wal", tc.name, mode)
		}
	}

	for _, tc := range []struct {
		name   string
		db     *sql.DB
		pragma string
		want   int
	}{
		{"writer foreign_keys", s.write, `PRAGMA foreign_keys`, 1},
		{"reader foreign_keys", s.read, `PRAGMA foreign_keys`, 1},
		{"writer busy_timeout", s.write, `PRAGMA busy_timeout`, 5000},
		{"reader busy_timeout", s.read, `PRAGMA busy_timeout`, 5000},
		{"reader query_only", s.read, `PRAGMA query_only`, 1},
	} {
		var got int
		if err := tc.db.QueryRowContext(ctx, tc.pragma).Scan(&got); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Fatalf("%s = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "app.db")

	first, err := Open(ctx, Options{Path: path})
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	if err := first.SetSetting(ctx, "timezone", "America/Toronto"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	second, err := Open(ctx, Options{Path: path})
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer func() { _ = second.Close() }()

	value, err := second.GetSetting(ctx, "timezone")
	if err != nil {
		t.Fatalf("GetSetting after reopen: %v", err)
	}
	if value != "America/Toronto" {
		t.Fatalf("timezone = %q, want America/Toronto", value)
	}
}

func TestSettings(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	if _, err := s.GetSetting(ctx, "missing"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("GetSetting(missing) = %v, want ports.ErrNotFound", err)
	}
	if err := s.SetSettings(ctx, map[string]string{"a": "1", "b": "2"}); err != nil {
		t.Fatalf("SetSettings: %v", err)
	}
	if err := s.SetSetting(ctx, "a", "3"); err != nil {
		t.Fatalf("SetSetting overwrite: %v", err)
	}
	values, err := s.GetSettings(ctx, "a", "b", "c")
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if values["a"] != "3" || values["b"] != "2" {
		t.Fatalf("GetSettings = %#v, want a=3 b=2", values)
	}
	if _, ok := values["c"]; ok {
		t.Fatalf("GetSettings returned missing key c: %#v", values)
	}
}

func TestInsertActivityEntriesIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	occurred := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	entries := []ports.ActivityEntry{
		{SourceKey: "a", JellyfinEntryID: "1", Type: "playback_start", UserID: "u1", ItemID: "i1", OccurredAt: occurred},
		{SourceKey: "b", Type: "playback_stop", UserID: "u1", ItemID: "i1", OccurredAt: occurred.Add(time.Minute)},
	}
	inserted, err := s.InsertActivityEntries(ctx, entries)
	if err != nil {
		t.Fatalf("InsertActivityEntries: %v", err)
	}
	if inserted != 2 {
		t.Fatalf("inserted = %d, want 2", inserted)
	}

	inserted, err = s.InsertActivityEntries(ctx, entries)
	if err != nil {
		t.Fatalf("InsertActivityEntries repeat: %v", err)
	}
	if inserted != 0 {
		t.Fatalf("repeat inserted = %d, want 0", inserted)
	}

	inserted, err = s.InsertActivityEntries(ctx, []ports.ActivityEntry{
		entries[0],
		{SourceKey: "c", Type: "playback_start", OccurredAt: occurred.Add(2 * time.Minute)},
	})
	if err != nil {
		t.Fatalf("InsertActivityEntries overlap: %v", err)
	}
	if inserted != 1 {
		t.Fatalf("overlap inserted = %d, want 1", inserted)
	}

	var count int
	if err := s.read.QueryRowContext(ctx, `SELECT count(*) FROM activity_log_entries`).Scan(&count); err != nil {
		t.Fatalf("count entries: %v", err)
	}
	if count != 3 {
		t.Fatalf("row count = %d, want 3", count)
	}

	if _, err := s.InsertActivityEntries(ctx, []ports.ActivityEntry{{SourceKey: ""}}); err == nil {
		t.Fatal("InsertActivityEntries with empty source key succeeded, want error")
	}
}

func TestUpsertUser(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	seen := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	if err := s.UpsertUser(ctx, ports.User{ID: "u1", Name: "Sam", LastSeenAt: seen}); err != nil {
		t.Fatalf("UpsertUser insert: %v", err)
	}
	if err := s.UpsertUser(ctx, ports.User{ID: "u1", Name: "Samuel", IsHidden: true, LastSeenAt: seen.Add(time.Hour)}); err != nil {
		t.Fatalf("UpsertUser update: %v", err)
	}

	var (
		name     string
		isHidden int
		lastSeen string
	)
	err := s.read.QueryRowContext(ctx, `SELECT name, is_hidden, last_seen_at FROM users WHERE id = 'u1'`).
		Scan(&name, &isHidden, &lastSeen)
	if err != nil {
		t.Fatalf("select user: %v", err)
	}
	if name != "Samuel" || isHidden != 1 || lastSeen != formatTime(seen.Add(time.Hour)) {
		t.Fatalf("user = %q hidden=%d last_seen=%q", name, isHidden, lastSeen)
	}
}

func TestObservedSamples(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := time.Date(2026, 3, 1, 20, 0, 0, 0, time.UTC)

	first := ports.ObservedSample{
		SessionKey: "sess-1", UserID: "u1", ItemID: "i1", SampleAt: base,
		PositionTicks: 100, ObservedSeconds: 20, PlayMethod: "DirectPlay",
		DeviceName: "TV", ClientName: "Jellyfin Web", Active: true,
	}
	if err := s.SaveObservedSample(ctx, first); err != nil {
		t.Fatalf("SaveObservedSample first: %v", err)
	}
	second := first
	second.SampleAt = base.Add(40 * time.Second)
	second.PositionTicks = 300
	second.ObservedSeconds = 40
	if err := s.SaveObservedSample(ctx, second); err != nil {
		t.Fatalf("SaveObservedSample second: %v", err)
	}

	sessions, err := s.ListResumableSessions(ctx, base.Add(time.Hour))
	if err != nil {
		t.Fatalf("ListResumableSessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("active sessions = %d, want 1", len(sessions))
	}
	got := sessions[0]
	if got.SessionKey != "sess-1" || got.ObservedSeconds != 40 || got.LastPositionTicks != 300 {
		t.Fatalf("session = %#v", got)
	}
	if !got.LastSampleAt.Equal(second.SampleAt) {
		t.Fatalf("last sample at = %v, want %v", got.LastSampleAt, second.SampleAt)
	}

	var maxPosition int64
	if err := s.read.QueryRowContext(ctx,
		`SELECT max_position_ticks FROM observed_sessions WHERE session_key = 'sess-1'`).
		Scan(&maxPosition); err != nil {
		t.Fatalf("select max position: %v", err)
	}
	if maxPosition != 300 {
		t.Fatalf("max_position_ticks = %d, want 300", maxPosition)
	}

	third := second
	third.SampleAt = base.Add(time.Minute)
	third.PositionTicks = 50 // a seek backwards must not shrink the max
	third.ObservedSeconds = 45
	third.Active = false
	if err := s.SaveObservedSample(ctx, third); err != nil {
		t.Fatalf("SaveObservedSample inactive: %v", err)
	}

	var (
		endedValue string
		isActive   int
	)
	err = s.read.QueryRowContext(ctx,
		`SELECT ended_at, is_active, max_position_ticks FROM observed_sessions WHERE session_key = 'sess-1'`).
		Scan(&endedValue, &isActive, &maxPosition)
	if err != nil {
		t.Fatalf("select inactive session: %v", err)
	}
	if endedValue != formatTime(third.SampleAt) {
		t.Fatalf("ended_at = %q, want %q", endedValue, formatTime(third.SampleAt))
	}
	if isActive != 0 {
		t.Fatalf("is_active = %d, want 0", isActive)
	}
	if maxPosition != 300 {
		t.Fatalf("max_position_ticks after seek = %d, want 300", maxPosition)
	}

	sessions, err = s.ListResumableSessions(ctx, base.Add(time.Hour))
	if err != nil {
		t.Fatalf("ListResumableSessions after close: %v", err)
	}
	if len(sessions) != 0 {
		t.Fatalf("active sessions after close = %d, want 0", len(sessions))
	}

	// A just-closed session is still offered for resuming.
	sessions, err = s.ListResumableSessions(ctx, third.SampleAt)
	if err != nil {
		t.Fatalf("ListResumableSessions just closed: %v", err)
	}
	if len(sessions) != 1 || sessions[0].IsActive {
		t.Fatalf("resumable sessions = %#v, want the closed one", sessions)
	}

	// The sampler closes a vanished session without its player details.
	closing := ports.ObservedSample{
		SessionKey: "sess-1", UserID: "u1", ItemID: "i1",
		SampleAt: third.SampleAt.Add(20 * time.Second), ObservedSeconds: 45,
	}
	if err := s.SaveObservedSample(ctx, closing); err != nil {
		t.Fatalf("SaveObservedSample close: %v", err)
	}
	var method, device, client string
	if err := s.read.QueryRowContext(ctx,
		`SELECT COALESCE(play_method, ''), COALESCE(device_name, ''), COALESCE(client_name, '')
		 FROM observed_sessions WHERE session_key = 'sess-1'`).Scan(&method, &device, &client); err != nil {
		t.Fatalf("select closed session: %v", err)
	}
	if method != "DirectPlay" || device != "TV" || client != "Jellyfin Web" {
		t.Fatalf("closing erased the player: method %q, device %q, client %q", method, device, client)
	}

	if err := s.SaveObservedSample(ctx, ports.ObservedSample{SessionKey: "sess-2"}); err == nil {
		t.Fatal("SaveObservedSample without user/item succeeded, want error")
	}
}

func TestHistoryImportStateAndGaps(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	state, err := s.GetHistoryImportState(ctx)
	if err != nil {
		t.Fatalf("GetHistoryImportState default: %v", err)
	}
	if state.Status != StatusNotStarted || state.ImportedCount != 0 {
		t.Fatalf("default state = %#v", state)
	}

	oldest := time.Date(2025, 7, 10, 0, 0, 0, 0, time.UTC)
	newest := oldest.Add(72 * time.Hour)
	polled := newest.Add(time.Hour)
	saved := ports.HistoryImportState{
		Status:        "running",
		Cursor:        "cursor-1",
		ImportedCount: 42,
		OldestEntryAt: &oldest,
		NewestEntryAt: &newest,
		LastPolledAt:  &polled,
		LastError:     "boom",
		UpdatedAt:     polled,
	}
	if err := s.SaveHistoryImportState(ctx, saved); err != nil {
		t.Fatalf("SaveHistoryImportState: %v", err)
	}
	got, err := s.GetHistoryImportState(ctx)
	if err != nil {
		t.Fatalf("GetHistoryImportState: %v", err)
	}
	if got.Status != "running" || got.Cursor != "cursor-1" || got.ImportedCount != 42 {
		t.Fatalf("state = %#v", got)
	}
	if got.OldestEntryAt == nil || !got.OldestEntryAt.Equal(oldest) {
		t.Fatalf("oldest = %v, want %v", got.OldestEntryAt, oldest)
	}
	if got.NewestEntryAt == nil || !got.NewestEntryAt.Equal(newest) {
		t.Fatalf("newest = %v, want %v", got.NewestEntryAt, newest)
	}
	if got.LastPolledAt == nil || !got.LastPolledAt.Equal(polled) {
		t.Fatalf("last polled = %v, want %v", got.LastPolledAt, polled)
	}
	if got.LastError != "boom" || !got.UpdatedAt.Equal(polled) {
		t.Fatalf("state = %#v", got)
	}

	if err := s.SaveHistoryImportState(ctx, ports.HistoryImportState{Status: "complete"}); err != nil {
		t.Fatalf("SaveHistoryImportState overwrite: %v", err)
	}
	got, err = s.GetHistoryImportState(ctx)
	if err != nil {
		t.Fatalf("GetHistoryImportState after overwrite: %v", err)
	}
	if got.Status != "complete" || got.Cursor != "" || got.OldestEntryAt != nil || got.LastError != "" {
		t.Fatalf("cleared state = %#v", got)
	}

	if err := s.InsertHistoryGap(ctx, ports.HistoryGap{FromAt: oldest, ToAt: newest, Reason: "retention"}); err != nil {
		t.Fatalf("InsertHistoryGap: %v", err)
	}
	var gaps int
	if err := s.read.QueryRowContext(ctx, `SELECT count(*) FROM history_gaps`).Scan(&gaps); err != nil {
		t.Fatalf("count gaps: %v", err)
	}
	if gaps != 1 {
		t.Fatalf("gaps = %d, want 1", gaps)
	}
	if err := s.InsertHistoryGap(ctx, ports.HistoryGap{FromAt: oldest, ToAt: newest}); err == nil {
		t.Fatal("InsertHistoryGap without reason succeeded, want error")
	}
}

func TestJobRuns(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	started := time.Date(2026, 2, 1, 3, 30, 0, 0, time.UTC)

	run, err := s.StartJob(ctx, "catalog_sync", started)
	if err != nil {
		t.Fatalf("StartJob: %v", err)
	}
	if run.ID == "" || run.Status != StatusRunning || !run.StartedAt.Equal(started) {
		t.Fatalf("job = %#v", run)
	}

	finished := started.Add(90 * time.Second)
	if err := s.FinishJob(ctx, run.ID, "failed", finished, "network"); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	if err := s.FinishJob(ctx, "nope", "complete", finished, ""); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("FinishJob unknown = %v, want ports.ErrNotFound", err)
	}

	runs, err := s.ListJobRuns(ctx, "catalog_sync", 10)
	if err != nil {
		t.Fatalf("ListJobRuns: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(runs))
	}
	if runs[0].Status != "failed" || runs[0].Error != "network" || runs[0].FinishedAt == nil {
		t.Fatalf("finished run = %#v", runs[0])
	}
	other, err := s.ListJobRuns(ctx, "other", 10)
	if err != nil {
		t.Fatalf("ListJobRuns other: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("runs for other type = %d, want 0", len(other))
	}
}

func TestForeignKeysAreEnforced(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, err := s.write.ExecContext(ctx,
		`INSERT INTO media_item_genres (item_id, genre) VALUES ('missing', 'Drama')`)
	if err == nil {
		t.Fatal("genre insert for missing item succeeded, want foreign key error")
	}

	if _, err := s.write.ExecContext(ctx, `
		INSERT INTO media_items (id, type, name, first_seen_at, last_seen_at)
		VALUES ('i1', 'Movie', 'Arrival', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert media item: %v", err)
	}
	if _, err := s.write.ExecContext(ctx,
		`INSERT INTO media_item_genres (item_id, genre) VALUES ('i1', 'Drama')`); err != nil {
		t.Fatalf("genre insert for existing item: %v", err)
	}
}

func TestConcurrentReadsWhileWriting(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if err := s.SetSetting(ctx, "seed", "1"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		for i := 0; i < 50; i++ {
			if err := s.SetSetting(ctx, "counter", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()

	for i := 0; i < 50; i++ {
		if _, err := s.GetSetting(ctx, "seed"); err != nil {
			t.Fatalf("GetSetting during write: %v", err)
		}
	}
	if err := <-done; err != nil {
		t.Fatalf("concurrent writer: %v", err)
	}
}

func TestJobRunsArePrunedAndRecovered(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 2, 20, 3, 30, 0, 0, time.UTC)
	start := func(jobType string, at time.Time) ports.JobRun {
		t.Helper()
		run, err := s.StartJob(ctx, jobType, at)
		if err != nil {
			t.Fatalf("StartJob: %v", err)
		}
		return run
	}

	start("session_sample", now.Add(-JobRunRetention-time.Hour))
	start("session_sample", now.Add(-time.Hour))
	start("db.backup", now.Add(-JobRunRetention-time.Hour))
	current := start("session_sample", now)
	if err := s.FinishJob(ctx, current.ID, "complete", now, ""); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	for jobType, want := range map[string]int{"session_sample": 2, "db.backup": 1} {
		runs, err := s.ListJobRuns(ctx, jobType, 10)
		if err != nil {
			t.Fatalf("ListJobRuns: %v", err)
		}
		if len(runs) != want {
			t.Fatalf("%s runs = %d, want %d", jobType, len(runs), want)
		}
	}

	if err := s.FailInterruptedJobs(ctx, now); err != nil {
		t.Fatalf("FailInterruptedJobs: %v", err)
	}
	runs, err := s.ListJobRuns(ctx, "", 10)
	if err != nil {
		t.Fatalf("ListJobRuns: %v", err)
	}
	for _, run := range runs {
		want := "failed"
		if run.ID == current.ID {
			want = "complete"
		}
		if run.Status != want || run.FinishedAt == nil {
			t.Fatalf("run after recovery = %#v, want %s", run, want)
		}
	}
}
