package jellyglance

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// fakeStore records samples and serves one prepared activity-log anchor.
type fakeStore struct {
	anchor  time.Time
	has     bool
	users   map[string]bool
	itemIDs []string
	samples []ports.ObservedSample
	// totals mirrors observed_sessions.observed_seconds so the test can assert
	// a re-run credits nothing.
	totals map[string]int64
}

func (f *fakeStore) HasUser(_ context.Context, userID string) (bool, error) {
	if f.users == nil {
		return true, nil
	}
	return f.users[userID], nil
}

func (f *fakeStore) PlaybackItemIDs(_ context.Context, itemID, _ string) ([]string, error) {
	if len(f.itemIDs) > 0 {
		return f.itemIDs, nil
	}
	return []string{itemID}, nil
}

func (f *fakeStore) LatestActivityStartBefore(context.Context, string, []string, time.Time, time.Time) (time.Time, bool, error) {
	return f.anchor, f.has, nil
}

func (f *fakeStore) SaveObservedSample(_ context.Context, sample ports.ObservedSample) error {
	if f.totals == nil {
		f.totals = map[string]int64{}
	}
	previous := f.totals[sample.SessionKey]
	credited := sample.ObservedSeconds - previous
	if credited > 0 {
		f.samples = append(f.samples, ports.ObservedSample{
			SessionKey:      sample.SessionKey,
			SampleAt:        sample.SampleAt,
			ObservedSeconds: credited,
		})
		f.totals[sample.SessionKey] = sample.ObservedSeconds
	}
	return nil
}

func TestImportAnchorsSessionAndCreditsMeasuredDuration(t *testing.T) {
	ended := time.Date(2026, 12, 6, 17, 54, 44, 0, time.UTC)
	anchor := ended.Add(-14 * time.Minute)
	store := &fakeStore{anchor: anchor, has: true}
	entries := []Entry{{
		ID: "abc", UserID: "u1", ItemID: "i1", DurationSeconds: 150, EndedAt: ended,
	}}

	result, err := Import(context.Background(), store, entries, false)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if result.Imported != 1 || result.Matched != 1 || result.Unmatched != 0 || result.TotalSeconds != 150 {
		t.Fatalf("result = %#v", result)
	}
	if len(store.samples) != 3 {
		t.Fatalf("samples = %#v, want 60+60+30", store.samples)
	}
	wantOffsets := []time.Duration{60 * time.Second, 120 * time.Second, 150 * time.Second}
	wantSeconds := []int64{60, 60, 30}
	for i, sample := range store.samples {
		if sample.SampleAt.Sub(anchor) != wantOffsets[i] || sample.ObservedSeconds != wantSeconds[i] {
			t.Fatalf("sample %d = %+v (offset %v), want offset %v seconds %d",
				i, sample, sample.SampleAt.Sub(anchor), wantOffsets[i], wantSeconds[i])
		}
	}
	if store.samples[0].SessionKey != "jellyglance:abc" {
		t.Fatalf("session key = %q", store.samples[0].SessionKey)
	}

	// A re-run credits nothing because the session already carries the total.
	if _, err := Import(context.Background(), store, entries, false); err != nil {
		t.Fatalf("second Import: %v", err)
	}
	if len(store.samples) != 3 {
		t.Fatalf("re-run added samples: %#v", store.samples)
	}
}

func TestImportUsesEndMinusDurationWhenNoActivityStartMatches(t *testing.T) {
	ended := time.Date(2026, 12, 6, 17, 54, 44, 0, time.UTC)
	store := &fakeStore{}
	entries := []Entry{{ID: "solo", UserID: "u1", ItemID: "i1", DurationSeconds: 90, EndedAt: ended}}

	result, err := Import(context.Background(), store, entries, false)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if result.Matched != 0 || result.Unmatched != 1 {
		t.Fatalf("result = %#v", result)
	}
	if got := store.samples[0].SampleAt; !got.Equal(ended.Add(-30 * time.Second)) {
		t.Fatalf("first sample at %v, want 90-60 seconds before the end", got)
	}
}

func TestImportSkipsInvalidRowsWithoutWriting(t *testing.T) {
	store := &fakeStore{}
	entries := []Entry{
		{ID: "", UserID: "u1", ItemID: "i1", DurationSeconds: 60, EndedAt: time.Now()},
		{ID: "b", UserID: "", ItemID: "i1", DurationSeconds: 60, EndedAt: time.Now()},
		{ID: "c", UserID: "u1", ItemID: "i1", DurationSeconds: 0, EndedAt: time.Now()},
		{ID: "d", UserID: "u1", ItemID: "i1", DurationSeconds: maxSessionSeconds + 1, EndedAt: time.Now()},
		{ID: "e", UserID: "u1", ItemID: "i1", DurationSeconds: 60},
	}
	result, err := Import(context.Background(), store, entries, false)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if result.Skipped != len(entries) || result.Imported != 0 || len(store.samples) != 0 {
		t.Fatalf("result = %#v samples = %#v", result, store.samples)
	}
}

func TestImportSkipsUnknownUsers(t *testing.T) {
	store := &fakeStore{users: map[string]bool{"u1": true}}
	entries := []Entry{
		{ID: "ghost", UserID: "0", ItemID: "i1", DurationSeconds: 60, EndedAt: time.Now().UTC()},
	}
	result, err := Import(context.Background(), store, entries, false)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if result.Skipped != 1 || result.Imported != 0 || len(store.samples) != 0 {
		t.Fatalf("result = %#v samples = %#v", result, store.samples)
	}
}

func TestImportDryRunReadsWithoutWriting(t *testing.T) {
	store := &fakeStore{}
	entries := []Entry{{
		ID: "abc", UserID: "u1", ItemID: "i1", DurationSeconds: 600, EndedAt: time.Now().UTC(),
	}}
	result, err := Import(context.Background(), store, entries, true)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if result.Imported != 1 || result.TotalSeconds != 600 || len(store.samples) != 0 {
		t.Fatalf("result = %#v samples = %#v", result, store.samples)
	}
}

func TestReadEntriesDecodesExport(t *testing.T) {
	entries, err := ReadEntries(strings.NewReader(`[
		{"id":"a","user_id":"u1","item_id":"i1","duration_seconds":907,"ended_at":"2026-12-06T17:54:44.601+00:00"}
	]`))
	if err != nil {
		t.Fatalf("ReadEntries: %v", err)
	}
	if len(entries) != 1 || entries[0].ID != "a" || entries[0].DurationSeconds != 907 {
		t.Fatalf("entries = %#v", entries)
	}
	if entries[0].EndedAt.Location() != time.UTC && entries[0].EndedAt.UTC().IsZero() {
		t.Fatalf("ended at = %v", entries[0].EndedAt)
	}
}
