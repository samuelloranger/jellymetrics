package analytics

import (
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

var (
	coverageNow    = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	coverageStart  = coverageNow.AddDate(0, 0, -7)
	coverageWindow = Window{From: coverageStart, To: coverageNow}
)

func TestHistoryStatus(t *testing.T) {
	oldest := coverageStart.AddDate(0, 0, -30)
	newest := coverageNow
	tracking := coverageStart

	tests := []struct {
		name   string
		state  ports.HistoryImportState
		gaps   []ports.HistoryGap
		track  *time.Time
		window Window
		want   string
	}{
		{
			name:   "no bounds and no tracking is unsupported",
			state:  ports.HistoryImportState{Status: HistoryNotStarted},
			window: coverageWindow,
			want:   HistoryUnsupported,
		},
		{
			name:   "no bounds with tracking is prospective",
			state:  ports.HistoryImportState{Status: HistoryNotStarted},
			track:  &tracking,
			window: coverageWindow,
			want:   HistoryProspective,
		},
		{
			name: "incomplete import is partial",
			state: ports.HistoryImportState{
				Status: HistoryStatusRunning, OldestEntryAt: &oldest, NewestEntryAt: &newest,
			},
			track:  &tracking,
			window: coverageWindow,
			want:   HistoryPartial,
		},
		{
			name: "window older than imported history is partial",
			state: ports.HistoryImportState{
				Status: HistoryStatusComplete, OldestEntryAt: &oldest, NewestEntryAt: &newest,
			},
			track:  &tracking,
			window: Window{From: oldest.AddDate(0, 0, -1), To: coverageNow},
			want:   HistoryPartial,
		},
		{
			name: "overlapping gap is partial",
			state: ports.HistoryImportState{
				Status: HistoryStatusComplete, OldestEntryAt: &oldest, NewestEntryAt: &newest,
			},
			gaps: []ports.HistoryGap{{
				FromAt: coverageStart.Add(time.Hour), ToAt: coverageStart.Add(2 * time.Hour),
			}},
			track:  &tracking,
			window: coverageWindow,
			want:   HistoryPartial,
		},
		{
			name: "covered range is observed_range",
			state: ports.HistoryImportState{
				Status: HistoryStatusComplete, OldestEntryAt: &oldest, NewestEntryAt: &newest,
			},
			gaps: []ports.HistoryGap{{
				// Ends exactly at the window start: adjacent, not overlapping.
				FromAt: coverageStart.Add(-2 * time.Hour), ToAt: coverageStart,
			}},
			track:  &tracking,
			window: coverageWindow,
			want:   HistoryObservedRange,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := historyStatus(tc.window, tc.state, tc.gaps, tc.track); got != tc.want {
				t.Fatalf("historyStatus = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWatchTimeStatus(t *testing.T) {
	tracked := coverageStart
	fresh := coverageNow.Add(-20 * time.Second)
	stale := coverageNow.Add(-10 * time.Minute)

	tests := []struct {
		name     string
		tracking *time.Time
		sampler  *time.Time
		window   Window
		want     string
	}{
		{"never tracked", nil, &fresh, coverageWindow, WatchNotTracked},
		{"window predates tracking", &tracked, &fresh, Window{From: tracked.Add(-time.Hour), To: coverageNow}, WatchPartial},
		{"no sampler attempt", &tracked, nil, coverageWindow, WatchPartial},
		{"stale sampler attempt", &tracked, &stale, coverageWindow, WatchPartial},
		{"fresh observation", &tracked, &fresh, coverageWindow, WatchTracked},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := watchTimeStatus(tc.window, tc.tracking, tc.sampler, coverageNow); got != tc.want {
				t.Fatalf("watchTimeStatus = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLoadLocationFallsBackToUTC(t *testing.T) {
	loc, name := loadLocation("Not/AZone")
	if loc != time.UTC || name != "UTC" {
		t.Fatalf("fallback = (%v, %q)", loc, name)
	}
	loc, name = loadLocation("America/Toronto")
	if name != "America/Toronto" || loc == nil {
		t.Fatalf("Toronto = (%v, %q)", loc, name)
	}
}

func TestParseSettingTime(t *testing.T) {
	values := map[string]string{
		"good":  "2026-12-06T12:00:00Z",
		"bad":   "yesterday",
		"other": "",
	}
	if got := parseSettingTime(values, "good"); got == nil || !got.Equal(coverageNow) {
		t.Fatalf("good = %v", got)
	}
	if got := parseSettingTime(values, "bad"); got != nil {
		t.Fatalf("bad = %v, want nil", got)
	}
	if got := parseSettingTime(values, "other"); got != nil {
		t.Fatalf("other = %v, want nil", got)
	}
}

func TestCloneTimeCopiesInUTC(t *testing.T) {
	local := coverageNow.In(time.FixedZone("EST", -5*3600))
	copied := cloneTime(&local)
	if copied == nil || copied.Location() != time.UTC || !copied.Equal(local) {
		t.Fatalf("cloneTime = %v", copied)
	}
	if cloneTime(nil) != nil {
		t.Fatal("cloneTime(nil) != nil")
	}
}
