package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/jobs"
	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/quality"
)

type fakeReports struct {
	overview    analytics.Overview
	overviewErr error

	activity    analytics.ActivityPage
	activityErr error

	podium    analytics.Podium
	podiumErr error

	peak    analytics.PeakHoursReport
	peakErr error

	genres    analytics.GenresReport
	genresErr error

	playback    analytics.PlaybackReport
	playbackErr error

	topTitles    analytics.TopTitlesReport
	topTitlesErr error

	userDetail    analytics.UserDetail
	userDetailErr error

	live    analytics.LiveReport
	liveErr error

	catalog    analytics.CatalogView
	catalogErr error

	quality    analytics.QualityPage
	qualityErr error

	exclusion    analytics.QualityExclusion
	excludeErr   error
	restoreErr   error
	excludedItem string
	restoredKind string
	restoredID   string

	history    analytics.HistoryStatus
	historyErr error

	lastRange    string
	lastRangeReq analytics.RangeRequest
	lastActivity analytics.ActivityQuery
	lastUserID   string
}

func (f *fakeReports) Overview(_ context.Context, req analytics.RangeRequest) (analytics.Overview, error) {
	f.lastRange = req.Range
	f.lastRangeReq = req
	return f.overview, f.overviewErr
}

func (f *fakeReports) Activity(_ context.Context, query analytics.ActivityQuery) (analytics.ActivityPage, error) {
	f.lastActivity = query
	return f.activity, f.activityErr
}

func (f *fakeReports) Podium(_ context.Context, req analytics.RangeRequest) (analytics.Podium, error) {
	f.lastRange = req.Range
	f.lastRangeReq = req
	return f.podium, f.podiumErr
}

func (f *fakeReports) PeakHours(_ context.Context, req analytics.RangeRequest) (analytics.PeakHoursReport, error) {
	f.lastRange = req.Range
	f.lastRangeReq = req
	return f.peak, f.peakErr
}

func (f *fakeReports) Genres(_ context.Context, req analytics.RangeRequest) (analytics.GenresReport, error) {
	f.lastRange = req.Range
	f.lastRangeReq = req
	return f.genres, f.genresErr
}

func (f *fakeReports) Playback(_ context.Context, req analytics.RangeRequest) (analytics.PlaybackReport, error) {
	f.lastRange = req.Range
	f.lastRangeReq = req
	return f.playback, f.playbackErr
}

func (f *fakeReports) TopTitles(_ context.Context, req analytics.RangeRequest) (analytics.TopTitlesReport, error) {
	f.lastRange = req.Range
	f.lastRangeReq = req
	return f.topTitles, f.topTitlesErr
}

func (f *fakeReports) UserDetail(_ context.Context, userID string, req analytics.RangeRequest) (analytics.UserDetail, error) {
	f.lastUserID = userID
	f.lastRange = req.Range
	f.lastRangeReq = req
	return f.userDetail, f.userDetailErr
}

func (f *fakeReports) Live(context.Context) (analytics.LiveReport, error) {
	return f.live, f.liveErr
}

func (f *fakeReports) HistoryStatus(context.Context) (analytics.HistoryStatus, error) {
	return f.history, f.historyErr
}

func (f *fakeReports) Catalog(context.Context) (analytics.CatalogView, error) {
	return f.catalog, f.catalogErr
}

func (f *fakeReports) Quality(_ context.Context, cursor string) (analytics.QualityPage, error) {
	f.lastActivity.Cursor = cursor
	return f.quality, f.qualityErr
}

func (f *fakeReports) ExcludeQualityItem(_ context.Context, itemID string) (analytics.QualityExclusion, error) {
	f.excludedItem = itemID
	return f.exclusion, f.excludeErr
}

func (f *fakeReports) RemoveQualityExclusion(_ context.Context, kind, targetID string) error {
	f.restoredKind, f.restoredID = kind, targetID
	return f.restoreErr
}

type fakeSync struct {
	run     ports.JobRun
	runErr  error
	runs    []ports.JobRun
	listErr error
	calls   int
}

func (f *fakeSync) Trigger(context.Context, string) (ports.JobRun, error) {
	f.calls++
	return f.run, f.runErr
}

func (f *fakeSync) ListJobRuns(context.Context, string, int) ([]ports.JobRun, error) {
	return f.runs, f.listErr
}

type fakeImages struct {
	item      jellyfin.Image
	itemErr   error
	user      jellyfin.Image
	userErr   error
	itemCalls int
	userCalls int
	lastID    string
	lastWidth int
}

func (f *fakeImages) ItemImage(_ context.Context, itemID string, maxWidth int) (jellyfin.Image, error) {
	f.itemCalls++
	f.lastID = itemID
	f.lastWidth = maxWidth
	return f.item, f.itemErr
}

func (f *fakeImages) UserImage(_ context.Context, userID string) (jellyfin.Image, error) {
	f.userCalls++
	f.lastID = userID
	return f.user, f.userErr
}

func testOverview() analytics.Overview {
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	seconds := int64(3600)
	return analytics.Overview{
		Range:       "7d",
		GeneratedAt: at,
		Freshness: analytics.Freshness{
			CatalogSyncedAt:       &at,
			ActivityPolledAt:      &at,
			HistoryImportStatus:   "complete",
			LiveTrackingStartedAt: &at,
		},
		Coverage: analytics.Coverage{
			HistoryFrom:     &at,
			HistoryTo:       &at,
			HistoryStatus:   "observed_range",
			WatchTimeStatus: "tracked",
		},
		Plays:                3,
		ObservedWatchSeconds: 7200,
		ActiveViewers:        2,
		Podium: []analytics.PodiumEntry{
			{UserID: "u1", UserName: "Alice", Plays: 3, ObservedWatchSeconds: &seconds},
		},
		RecentActivity: []analytics.ActivityRow{{
			ID: "entry-1", Type: "playback_start", UserID: "u1", UserName: "Alice",
			ItemID: "item-1", ItemName: "Movie", ItemType: "Episode",
			SeriesName: "Show A", SeriesID: "series-1",
			OccurredAt: at, Source: analytics.SourceActivityLog,
		}},
		QualityOpenCount: 1,
	}
}

func TestOverviewRoute(t *testing.T) {
	reports := &fakeReports{overview: testOverview()}
	ts := newTestServer(t, func(deps *Deps) { deps.Reports = reports })

	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/overview?range=7d", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if reports.lastRange != "7d" {
		t.Fatalf("range passed = %q", reports.lastRange)
	}

	var body overviewResponse
	decodeBody(t, recorder, &body)
	if body.Range != "7d" || body.GeneratedAt != "2026-12-06T12:00:00Z" {
		t.Fatalf("body = %#v", body)
	}
	if body.Metrics.Plays != 3 || body.Metrics.ObservedWatchSeconds != 7200 || body.Metrics.ActiveViewers != 2 {
		t.Fatalf("metrics = %#v", body.Metrics)
	}
	if body.Coverage.HistoryStatus != "observed_range" || body.Coverage.WatchTimeStatus != "tracked" {
		t.Fatalf("coverage = %#v", body.Coverage)
	}
	if body.Freshness.HistoryImportStatus != "complete" || body.Freshness.CatalogSyncedAt == nil {
		t.Fatalf("freshness = %#v", body.Freshness)
	}
	if len(body.Podium) != 1 || body.Podium[0].UserName != "Alice" ||
		body.Podium[0].ObservedWatchSeconds == nil || *body.Podium[0].ObservedWatchSeconds != 3600 {
		t.Fatalf("podium = %#v", body.Podium)
	}
	if len(body.RecentActivity) != 1 || body.RecentActivity[0].OccurredAt != "2026-12-06T12:00:00Z" ||
		body.RecentActivity[0].DurationSeconds != nil || body.RecentActivity[0].SeriesID != "series-1" {
		t.Fatalf("recent activity = %#v", body.RecentActivity)
	}
	if body.Quality.OpenCount != 1 {
		t.Fatalf("quality = %#v", body.Quality)
	}

	var raw map[string]any
	decodeBody(t, recorder, &raw)
	for _, key := range []string{"generated_at", "freshness", "coverage", "metrics", "podium", "recent_activity"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("missing key %q in %#v", key, raw)
		}
	}
	for _, key := range []string{"api_key", "jellyfin_api_key", "token"} {
		if _, ok := raw[key]; ok {
			t.Fatalf("overview leaked %q", key)
		}
	}
}

func TestReportRoutes(t *testing.T) {
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	seconds := int64(60)
	hour := 21
	season, episode := 3, 2
	reports := &fakeReports{
		podium: analytics.Podium{
			Range: "30d",
			Entries: []analytics.PodiumEntry{
				{UserID: "u1", UserName: "Alice", Plays: 2, ObservedWatchSeconds: &seconds},
			},
			Coverage: analytics.Coverage{HistoryStatus: "observed_range", WatchTimeStatus: "tracked"},
		},
		peak: analytics.PeakHoursReport{
			Range:    "30d",
			Timezone: "America/Toronto",
			Cells: []analytics.PeakCell{
				{Weekday: 1, Hour: 21, Count: 2},
				{Weekday: 2, Hour: 0, Count: 0},
			},
			Peak:     &analytics.PeakCell{Weekday: 1, Hour: 21, Count: 2},
			Coverage: analytics.Coverage{HistoryStatus: "partial"},
		},
		genres: analytics.GenresReport{
			Range:      "30d",
			Genres:     []analytics.GenrePlays{{Genre: "Drama", Plays: 4}, {Genre: "Comedy", Plays: 2}},
			TotalPlays: 3,
			Coverage:   analytics.Coverage{HistoryStatus: "observed_range", WatchTimeStatus: "tracked"},
		},
		playback: analytics.PlaybackReport{
			Range: "30d",
			Methods: []analytics.PlaybackMethod{
				{Method: "DirectPlay", Sessions: 2, ObservedWatchSeconds: 120, SharePercent: 50},
			},
			Devices: []analytics.PlaybackDevice{
				{DeviceName: "TV", ClientName: "Jellyfin", Sessions: 2, ObservedWatchSeconds: 120},
			},
			Users: []analytics.PlaybackUser{
				{UserID: "u1", UserName: "Alice", TranscodedSeconds: 60, ObservedWatchSeconds: 120},
			},
			Coverage: analytics.Coverage{HistoryStatus: "observed_range", WatchTimeStatus: "tracked"},
		},
		userDetail: analytics.UserDetail{
			Range:                "30d",
			UserID:               "u1",
			UserName:             "Alice",
			Plays:                3,
			ObservedWatchSeconds: 180,
			ActiveDays:           2,
			LastWatchedAt:        &at,
			Series:               []analytics.SeriesPlays{{Name: "Show", Plays: 2}},
			Genres:               []analytics.GenrePlays{{Genre: "Drama", Plays: 2}},
			Devices: []analytics.PlaybackDevice{
				{DeviceName: "TV", ClientName: "Jellyfin", Sessions: 1, ObservedWatchSeconds: 180},
			},
			PlayMethods: []analytics.PlaybackMethod{
				{Method: "Transcode", Sessions: 1, ObservedWatchSeconds: 180, SharePercent: 100},
			},
			PeakHour: &hour,
			RecentActivity: []analytics.ActivityRow{{
				ID: "entry-2", Type: "playback_start", UserID: "u1", UserName: "Alice",
				ItemID: "item-1", ItemName: "Movie", ItemType: "Movie",
				OccurredAt: at, Source: analytics.SourceActivityLog,
			}},
			Coverage: analytics.Coverage{HistoryStatus: "observed_range", WatchTimeStatus: "tracked"},
		},
		live: analytics.LiveReport{
			GeneratedAt: at,
			Sessions: []analytics.LiveSession{{
				SessionKey: "session-1", UserID: "u1", UserName: "Alice",
				ItemID: "ep-1", ItemName: "Episode 1", ItemType: "Episode",
				SeriesID: "series-1", SeriesName: "Show A", SeasonNumber: &season, EpisodeNumber: &episode,
				PositionTicks: 600 * jellyfin.TicksPerSecond, RuntimeTicks: 1500 * jellyfin.TicksPerSecond,
				PlayMethod: "Transcode", DeviceName: "TV", ClientName: "Jellyfin",
				Paused: true, StartedAt: at, LastSampleAt: at.Add(time.Minute), ObservedSeconds: 600,
			}},
		},
		catalog: analytics.CatalogView{
			TotalItems:         4,
			ByType:             []analytics.TypeCount{{Type: "Movie", Count: 3}},
			ByResolution:       []analytics.ResolutionCount{{Resolution: "1080p", Count: 2}},
			ResolutionKnownPct: 75,
			BitrateKnownPct:    25,
			LastSyncedAt:       &at,
		},
		quality: analytics.QualityPage{
			Exclusions: []analytics.QualityExclusion{
				{Kind: analytics.QualityExclusionSeries, TargetID: "series-1", Label: "Show A"},
			},
			Items: []quality.Finding{{
				ID: "item-1:sd-width:v1", ItemID: "item-1", ItemName: "DVD", ItemType: "Movie",
				RuleID: "sd-width", RuleVersion: "v1", Confidence: "high", Score: 90,
				Reason: "Video width is 720px or lower.",
			}},
		},
		history: analytics.HistoryStatus{
			Source:        "jellyfin_activity_log",
			Status:        "complete",
			ImportedCount: 120,
			Gaps: []ports.HistoryGap{{
				FromAt: at.Add(-20 * 24 * time.Hour), ToAt: at.Add(-19 * 24 * time.Hour), Reason: "hole",
			}},
		},
	}

	tests := []struct {
		name     string
		path     string
		wantKeys []string
		check    func(t *testing.T, raw map[string]any)
	}{
		{
			name:     "podium",
			path:     "/api/v1/podium?range=30d",
			wantKeys: []string{"range", "ranking_metric", "entries", "coverage"},
			check: func(t *testing.T, raw map[string]any) {
				entries := raw["entries"].([]any)
				entry := entries[0].(map[string]any)
				if entry["user_name"] != "Alice" || entry["observed_watch_seconds"] != float64(60) {
					t.Fatalf("entry = %#v", entry)
				}
			},
		},
		{
			name:     "peak hours",
			path:     "/api/v1/peak-hours?range=30d",
			wantKeys: []string{"range", "timezone", "cells", "peak", "coverage"},
			check: func(t *testing.T, raw map[string]any) {
				if raw["timezone"] != "America/Toronto" {
					t.Fatalf("timezone = %#v", raw["timezone"])
				}
				peak := raw["peak"].(map[string]any)
				if peak["weekday"] != float64(1) || peak["hour"] != float64(21) {
					t.Fatalf("peak = %#v", peak)
				}
			},
		},
		{
			name:     "genres",
			path:     "/api/v1/genres?range=30d",
			wantKeys: []string{"range", "genres", "total_plays", "coverage"},
			check: func(t *testing.T, raw map[string]any) {
				genres := raw["genres"].([]any)
				first := genres[0].(map[string]any)
				if first["genre"] != "Drama" || first["plays"] != float64(4) {
					t.Fatalf("genre = %#v", first)
				}
				if raw["total_plays"] != float64(3) {
					t.Fatalf("total plays = %#v", raw["total_plays"])
				}
			},
		},
		{
			name:     "playback",
			path:     "/api/v1/playback?range=30d",
			wantKeys: []string{"range", "methods", "devices", "users", "coverage"},
			check: func(t *testing.T, raw map[string]any) {
				method := raw["methods"].([]any)[0].(map[string]any)
				if method["method"] != "DirectPlay" || method["share_percent"] != float64(50) {
					t.Fatalf("method = %#v", method)
				}
				device := raw["devices"].([]any)[0].(map[string]any)
				if device["device_name"] != "TV" || device["client_name"] != "Jellyfin" {
					t.Fatalf("device = %#v", device)
				}
				user := raw["users"].([]any)[0].(map[string]any)
				if user["user_id"] != "u1" || user["transcoded_seconds"] != float64(60) {
					t.Fatalf("user = %#v", user)
				}
			},
		},
		{
			name: "user detail",
			path: "/api/v1/users/u1?range=30d",
			wantKeys: []string{
				"range", "user", "metrics", "series", "genres", "devices",
				"play_methods", "peak_hour", "recent_activity", "coverage",
			},
			check: func(t *testing.T, raw map[string]any) {
				user := raw["user"].(map[string]any)
				if user["user_id"] != "u1" || user["user_name"] != "Alice" {
					t.Fatalf("user = %#v", user)
				}
				metrics := raw["metrics"].(map[string]any)
				if metrics["plays"] != float64(3) || metrics["active_days"] != float64(2) ||
					metrics["last_watched_at"] != "2026-12-06T12:00:00Z" {
					t.Fatalf("metrics = %#v", metrics)
				}
				if raw["peak_hour"] != float64(21) {
					t.Fatalf("peak hour = %#v", raw["peak_hour"])
				}
				method := raw["play_methods"].([]any)[0].(map[string]any)
				if _, hasShare := method["share_percent"]; hasShare {
					t.Fatalf("play_methods must not carry share_percent: %#v", method)
				}
			},
		},
		{
			name:     "live",
			path:     "/api/v1/live",
			wantKeys: []string{"sessions", "generated_at"},
			check: func(t *testing.T, raw map[string]any) {
				sessions := raw["sessions"].([]any)
				session := sessions[0].(map[string]any)
				if session["item_name"] != "Episode 1" || session["paused"] != true ||
					session["position_seconds"] != float64(600) || session["runtime_seconds"] != float64(1500) {
					t.Fatalf("session = %#v", session)
				}
				if session["play_method"] != "Transcode" || session["series_id"] != "series-1" {
					t.Fatalf("session = %#v", session)
				}
			},
		},
		{
			name:     "catalog",
			path:     "/api/v1/catalog",
			wantKeys: []string{"total_items", "by_type", "by_resolution", "metadata_coverage", "last_synced_at"},
			check: func(t *testing.T, raw map[string]any) {
				coverage := raw["metadata_coverage"].(map[string]any)
				if coverage["resolution_known_percent"] != float64(75) || coverage["bitrate_known_percent"] != float64(25) {
					t.Fatalf("coverage = %#v", coverage)
				}
			},
		},
		{
			name:     "quality",
			path:     "/api/v1/quality",
			wantKeys: []string{"items", "exclusions", "next_cursor"},
			check: func(t *testing.T, raw map[string]any) {
				exclusion := raw["exclusions"].([]any)[0].(map[string]any)
				if exclusion["kind"] != "series" || exclusion["target_id"] != "series-1" ||
					exclusion["label"] != "Show A" {
					t.Fatalf("exclusion = %#v", exclusion)
				}
				item := raw["items"].([]any)[0].(map[string]any)
				if item["item_id"] != "item-1" || item["poster_url"] == nil {
					t.Fatalf("item = %#v", item)
				}
				if !strings.HasPrefix(item["poster_url"].(string), "/api/v1/images/item/item-1/primary") {
					t.Fatalf("poster url = %v", item["poster_url"])
				}
			},
		},
		{
			name:     "history status",
			path:     "/api/v1/history/status",
			wantKeys: []string{"source", "status", "imported_count", "gaps"},
			check: func(t *testing.T, raw map[string]any) {
				gaps := raw["gaps"].([]any)
				if len(gaps) != 1 || gaps[0].(map[string]any)["reason"] != "hole" {
					t.Fatalf("gaps = %#v", gaps)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestServer(t, func(deps *Deps) { deps.Reports = reports })
			recorder := ts.do(t, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body)
			}
			if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q", got)
			}
			var raw map[string]any
			decodeBody(t, recorder, &raw)
			for _, key := range tc.wantKeys {
				if _, ok := raw[key]; !ok {
					t.Fatalf("missing key %q in %#v", key, raw)
				}
			}
			tc.check(t, raw)
		})
	}
}

func TestReportErrors(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		configure  func(*fakeReports)
		wantStatus int
		wantCode   string
	}{
		{
			name:       "invalid range",
			path:       "/api/v1/overview?range=1y",
			configure:  func(f *fakeReports) { f.overviewErr = analytics.ErrInvalidRange },
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_range",
		},
		{
			name:       "invalid cursor",
			path:       "/api/v1/quality?cursor=bad",
			configure:  func(f *fakeReports) { f.qualityErr = analytics.ErrInvalidCursor },
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_cursor",
		},
		{
			name:       "invalid window",
			path:       "/api/v1/podium",
			configure:  func(f *fakeReports) { f.podiumErr = analytics.ErrInvalidWindow },
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_window",
		},
		{
			name:       "unknown user",
			path:       "/api/v1/users/ghost",
			configure:  func(f *fakeReports) { f.userDetailErr = analytics.ErrUserNotFound },
			wantStatus: http.StatusNotFound,
			wantCode:   "user_not_found",
		},
		{
			name:       "internal error",
			path:       "/api/v1/catalog",
			configure:  func(f *fakeReports) { f.catalogErr = errors.New("database broke") },
			wantStatus: http.StatusInternalServerError,
			wantCode:   "internal_error",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reports := &fakeReports{}
			reports.history = analytics.HistoryStatus{}
			tc.configure(reports)
			ts := newTestServer(t, func(deps *Deps) { deps.Reports = reports })
			recorder := ts.do(t, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", recorder.Code, tc.wantStatus, recorder.Body)
			}
			var apiErr apiError
			decodeBody(t, recorder, &apiErr)
			if apiErr.Error.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", apiErr.Error.Code, tc.wantCode)
			}
			if strings.Contains(recorder.Body.String(), "database broke") {
				t.Fatal("internal error detail appeared in the response")
			}
		})
	}
}

// TestExcludeQualityItem posts a title the household no longer wants reviewed:
// an episode resolves to its show server-side, so the response states what was
// actually stored rather than echoing the request.
func TestExcludeQualityItem(t *testing.T) {
	reports := &fakeReports{exclusion: analytics.QualityExclusion{
		Kind: analytics.QualityExclusionSeries, TargetID: "series-1", Label: "Show A",
	}}
	ts := newTestServer(t, func(deps *Deps) { deps.Reports = reports })

	body := strings.NewReader(`{"item_id":"ep-1"}`)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/quality/exclusions", body)
	request.Header.Set("Content-Type", "application/json")
	recorder := ts.do(t, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body)
	}
	if reports.excludedItem != "ep-1" {
		t.Fatalf("excluded item = %q", reports.excludedItem)
	}
	var exclusion qualityExclusionDTO
	decodeBody(t, recorder, &exclusion)
	if exclusion.Kind != analytics.QualityExclusionSeries || exclusion.TargetID != "series-1" ||
		exclusion.Label != "Show A" {
		t.Fatalf("exclusion = %#v", exclusion)
	}
}

func TestExcludeQualityItemRejectsBadRequests(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		configure  func(*fakeReports)
		wantStatus int
		wantCode   string
	}{
		{
			name:       "missing item id",
			body:       `{"item_id":"   "}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_item_id",
		},
		{
			name:       "item not in catalog",
			body:       `{"item_id":"gone"}`,
			configure:  func(f *fakeReports) { f.excludeErr = ports.ErrNotFound },
			wantStatus: http.StatusNotFound,
			wantCode:   "item_not_found",
		},
		{
			name:       "store failure stays internal",
			body:       `{"item_id":"item-1"}`,
			configure:  func(f *fakeReports) { f.excludeErr = errors.New("database broke") },
			wantStatus: http.StatusInternalServerError,
			wantCode:   "internal_error",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reports := &fakeReports{excludeErr: nil}
			if tc.configure != nil {
				tc.configure(reports)
			}
			ts := newTestServer(t, func(deps *Deps) { deps.Reports = reports })
			request := httptest.NewRequest(http.MethodPost, "/api/v1/quality/exclusions", strings.NewReader(tc.body))
			request.Header.Set("Content-Type", "application/json")
			recorder := ts.do(t, request)
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d, body %s", recorder.Code, tc.wantStatus, recorder.Body)
			}
			var apiErr apiError
			decodeBody(t, recorder, &apiErr)
			if apiErr.Error.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", apiErr.Error.Code, tc.wantCode)
			}
			if strings.Contains(recorder.Body.String(), "database broke") {
				t.Fatal("internal error detail appeared in the response")
			}
		})
	}
}

func TestRestoreQualityExclusion(t *testing.T) {
	reports := &fakeReports{}
	ts := newTestServer(t, func(deps *Deps) { deps.Reports = reports })

	recorder := ts.do(t, httptest.NewRequest(http.MethodDelete, "/api/v1/quality/exclusions/series/series-1", nil))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body)
	}
	if reports.restoredKind != analytics.QualityExclusionSeries || reports.restoredID != "series-1" {
		t.Fatalf("restored = %q %q", reports.restoredKind, reports.restoredID)
	}
}

func TestRestoreQualityExclusionRejectsUnknownKind(t *testing.T) {
	reports := &fakeReports{restoreErr: analytics.ErrInvalidExclusionKind}
	ts := newTestServer(t, func(deps *Deps) { deps.Reports = reports })

	recorder := ts.do(t, httptest.NewRequest(http.MethodDelete, "/api/v1/quality/exclusions/collection/x", nil))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body)
	}
	var apiErr apiError
	decodeBody(t, recorder, &apiErr)
	if apiErr.Error.Code != "invalid_exclusion_kind" {
		t.Fatalf("code = %q", apiErr.Error.Code)
	}
}

func TestReportsNotConfigured(t *testing.T) {
	ts := newTestServer(t)
	for _, path := range []string{
		"/api/v1/overview", "/api/v1/activity", "/api/v1/podium", "/api/v1/peak-hours",
		"/api/v1/genres", "/api/v1/playback", "/api/v1/users/u1",
		"/api/v1/catalog", "/api/v1/quality", "/api/v1/history/status",
	} {
		recorder := ts.do(t, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s status = %d, want 503", path, recorder.Code)
		}
		var apiErr apiError
		decodeBody(t, recorder, &apiErr)
		if apiErr.Error.Code != "not_configured" {
			t.Fatalf("%s code = %q", path, apiErr.Error.Code)
		}
	}
}

func TestActivityQueryParsing(t *testing.T) {
	from := "2026-12-01T00:00:00Z"
	to := "2026-12-02T00:00:00Z"
	cursor := analytics.EncodeActivityCursor(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), "row-2")
	reports := &fakeReports{}
	ts := newTestServer(t, func(deps *Deps) { deps.Reports = reports })

	path := "/api/v1/activity?from=" + from + "&to=" + to + "&cursor=" + cursor
	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, path, nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body)
	}
	wantFrom, _ := time.Parse(time.RFC3339, from)
	wantTo, _ := time.Parse(time.RFC3339, to)
	if !reports.lastActivity.From.Equal(wantFrom) || !reports.lastActivity.To.Equal(wantTo) {
		t.Fatalf("window = %+v", reports.lastActivity)
	}
	if reports.lastActivity.Cursor != cursor {
		t.Fatalf("cursor = %q", reports.lastActivity.Cursor)
	}

	for _, bad := range []string{
		"/api/v1/activity?from=yesterday",
		"/api/v1/activity?to=not-a-time",
	} {
		recorder := ts.do(t, httptest.NewRequest(http.MethodGet, bad, nil))
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400", bad, recorder.Code)
		}
		var apiErr apiError
		decodeBody(t, recorder, &apiErr)
		if apiErr.Error.Code != "invalid_parameter" {
			t.Fatalf("%s code = %q", bad, apiErr.Error.Code)
		}
	}
}

func TestSyncRoutes(t *testing.T) {
	started := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	finished := started.Add(time.Minute)
	sync := &fakeSync{
		run: ports.JobRun{ID: "run-1", JobType: jobs.TypeCatalogSync, Status: jobs.StatusRunning, StartedAt: started},
		runs: []ports.JobRun{
			{ID: "run-2", JobType: jobs.TypeCatalogSync, Status: jobs.StatusRunning, StartedAt: finished},
			{ID: "run-1", JobType: jobs.TypeCatalogSync, Status: "succeeded", StartedAt: started, FinishedAt: &finished},
		},
	}
	ts := newTestServer(t, func(deps *Deps) { deps.Sync = sync })

	recorder := ts.do(t, httptest.NewRequest(http.MethodPost, "/api/v1/sync", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("POST status = %d, body %s", recorder.Code, recorder.Body)
	}
	var startedBody syncResponse
	decodeBody(t, recorder, &startedBody)
	if startedBody.JobID != "run-1" || startedBody.Status != jobs.StatusRunning || sync.calls != 1 {
		t.Fatalf("sync body = %#v, calls = %d", startedBody, sync.calls)
	}

	recorder = ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/sync/status", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body)
	}
	var status syncStatusResponse
	decodeBody(t, recorder, &status)
	if status.Current == nil || status.Current.ID != "run-2" {
		t.Fatalf("current = %#v", status.Current)
	}
	if status.Last == nil || status.Last.ID != "run-1" || status.Last.FinishedAt == nil {
		t.Fatalf("last = %#v", status.Last)
	}

	// Wrong method stays JSON.
	recorder = ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/sync", nil))
	if recorder.Code != http.StatusMethodNotAllowed || recorder.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("GET /sync = %d, allow %q", recorder.Code, recorder.Header().Get("Allow"))
	}
}

func TestSyncErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"not configured", ErrNotConfigured, http.StatusServiceUnavailable, "not_configured"},
		{"internal", errors.New("runner exploded"), http.StatusInternalServerError, "internal_error"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestServer(t, func(deps *Deps) {
				deps.Sync = &fakeSync{runErr: tc.err}
			})
			recorder := ts.do(t, httptest.NewRequest(http.MethodPost, "/api/v1/sync", nil))
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", recorder.Code, tc.wantStatus)
			}
			var apiErr apiError
			decodeBody(t, recorder, &apiErr)
			if apiErr.Error.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", apiErr.Error.Code, tc.wantCode)
			}
		})
	}

	ts := newTestServer(t)
	recorder := ts.do(t, httptest.NewRequest(http.MethodPost, "/api/v1/sync", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil sync status = %d", recorder.Code)
	}
}

func TestImageProxy(t *testing.T) {
	images := &fakeImages{item: jellyfin.Image{ContentType: "image/jpeg", Data: []byte("poster-bytes")}}
	ts := newTestServer(t, func(deps *Deps) { deps.Images = images })

	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/images/item/item-1/primary?maxWidth=5000", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body)
	}
	if got := recorder.Body.String(); got != "poster-bytes" {
		t.Fatalf("body = %q", got)
	}
	if got := recorder.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("content type = %q", got)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("cache control = %q, want no-store", got)
	}
	if images.lastWidth != maxImageWidth {
		t.Fatalf("max width = %d, want cap %d", images.lastWidth, maxImageWidth)
	}

	// The same request is served from the cache.
	if recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/images/item/item-1/primary?maxWidth=5000", nil)); recorder.Code != http.StatusOK {
		t.Fatalf("cached status = %d", recorder.Code)
	}
	if images.itemCalls != 1 {
		t.Fatalf("item calls = %d, want 1", images.itemCalls)
	}

	// A different width is a different cache entry.
	ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/images/item/item-1/primary?maxWidth=200", nil))
	if images.itemCalls != 2 {
		t.Fatalf("item calls after width change = %d, want 2", images.itemCalls)
	}

	images.user = jellyfin.Image{ContentType: "image/png", Data: []byte("avatar")}
	recorder = ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/images/user/user-1/primary", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "avatar" {
		t.Fatalf("user image status = %d, body %q", recorder.Code, recorder.Body)
	}
	if images.userCalls != 1 || images.lastID != "user-1" {
		t.Fatalf("user calls = %d, id = %q", images.userCalls, images.lastID)
	}
}

func TestImageProxyErrors(t *testing.T) {
	notFound := &jellyfin.APIError{Method: http.MethodGet, Path: "/Items/x", StatusCode: http.StatusNotFound}
	tests := []struct {
		name       string
		image      jellyfin.Image
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "non-image content type",
			image:      jellyfin.Image{ContentType: "application/json", Data: []byte(`{"x":1}`)},
			wantStatus: http.StatusBadGateway,
			wantCode:   "image_unavailable",
		},
		{
			name:       "jellyfin 404",
			err:        notFound,
			wantStatus: http.StatusNotFound,
			wantCode:   "not_found",
		},
		{
			name:       "not configured",
			err:        ErrNotConfigured,
			wantStatus: http.StatusServiceUnavailable,
			wantCode:   "not_configured",
		},
		{
			name:       "upstream failure",
			err:        errors.New("upstream failed"),
			wantStatus: http.StatusBadGateway,
			wantCode:   "image_unavailable",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			images := &fakeImages{item: tc.image, itemErr: tc.err}
			ts := newTestServer(t, func(deps *Deps) { deps.Images = images })
			recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/images/item/item-1/primary", nil))
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", recorder.Code, tc.wantStatus, recorder.Body)
			}
			var apiErr apiError
			decodeBody(t, recorder, &apiErr)
			if apiErr.Error.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", apiErr.Error.Code, tc.wantCode)
			}
			if strings.Contains(recorder.Body.String(), "upstream failed") {
				t.Fatal("upstream error detail appeared in the response")
			}
		})
	}

	// No fetcher configured at all.
	ts := newTestServer(t)
	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/images/item/item-1/primary", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil images status = %d", recorder.Code)
	}
}

func TestImageCacheEvictsLeastRecentlyUsed(t *testing.T) {
	cache := newImageCache(2)
	cache.put("a", jellyfin.Image{ContentType: "image/jpeg", Data: []byte("a")})
	cache.put("b", jellyfin.Image{ContentType: "image/jpeg", Data: []byte("b")})
	if _, ok := cache.get("a"); !ok {
		t.Fatal("a missing")
	}
	cache.put("c", jellyfin.Image{ContentType: "image/jpeg", Data: []byte("c")})

	if _, ok := cache.get("b"); ok {
		t.Fatal("b was not evicted")
	}
	if _, ok := cache.get("a"); !ok {
		t.Fatal("a was evicted")
	}
	if _, ok := cache.get("c"); !ok {
		t.Fatal("c missing")
	}
}

func TestImageCacheSkipsOversizedImages(t *testing.T) {
	cache := newImageCache(4)
	tooBig := make([]byte, maxCachedImage+1)
	cache.put("big", jellyfin.Image{ContentType: "image/jpeg", Data: tooBig})
	if _, ok := cache.get("big"); ok {
		t.Fatal("oversized image was cached")
	}

	// A replace refreshes the entry and its byte count.
	cache.put("small", jellyfin.Image{ContentType: "image/jpeg", Data: []byte("one")})
	cache.put("small", jellyfin.Image{ContentType: "image/jpeg", Data: []byte("two!")})
	image, ok := cache.get("small")
	if !ok || string(image.Data) != "two!" {
		t.Fatalf("replaced entry = %v, %v", image, ok)
	}
}

// TestActivityRowsLabelItemsMissingFromTheCatalog pins the wording for a play of
// something Jellyfin no longer has: the row says so plainly instead of the vague
// "Unknown item" that read like a sync failure.
func TestActivityRowsLabelItemsMissingFromTheCatalog(t *testing.T) {
	rows := activityRowsToDTO([]analytics.ActivityRow{{
		ID: "entry-1", Type: "playback_start", UserID: "u1", UserName: "Alice",
		ItemID: "deleted-item", OccurredAt: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
		Source: analytics.SourceActivityLog,
	}})
	if len(rows) != 1 || rows[0].ItemName != "Removed from library" {
		t.Fatalf("rows = %#v", rows)
	}
}
