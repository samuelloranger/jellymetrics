package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
)

// TestInsightRoutesEmptyArraysAreJSONLists pins the contract's "empty arrays,
// never null" rule for the three insight routes.
func TestInsightRoutesEmptyArraysAreJSONLists(t *testing.T) {
	ts := newTestServer(t, func(deps *Deps) { deps.Reports = &fakeReports{} })

	cases := []struct {
		path string
		keys []string
	}{
		{"/api/v1/genres", []string{"genres"}},
		{"/api/v1/top-titles", []string{"titles"}},
		{"/api/v1/playback", []string{"methods", "devices", "users"}},
		{"/api/v1/users/u1", []string{"series", "genres", "devices", "play_methods", "recent_activity"}},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			recorder := ts.do(t, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body)
			}
			var raw map[string]any
			decodeBody(t, recorder, &raw)
			for _, key := range tc.keys {
				value, ok := raw[key]
				if !ok {
					t.Fatalf("missing key %q in %#v", key, raw)
				}
				list, ok := value.([]any)
				if !ok || list == nil {
					t.Fatalf("%s = %#v, want []", key, value)
				}
				if len(list) != 0 {
					t.Fatalf("%s = %#v, want []", key, list)
				}
			}
			if tc.path == "/api/v1/users/u1" {
				if peak, ok := raw["peak_hour"]; !ok || peak != nil {
					t.Fatalf("peak_hour = %#v (present %v), want null", peak, ok)
				}
				if _, ok := raw["metrics"].(map[string]any)["last_watched_at"]; ok {
					t.Fatalf("last_watched_at should be omitted: %#v", raw["metrics"])
				}
			}
		})
	}
}

func TestInsightRoutesRejectWrongMethod(t *testing.T) {
	ts := newTestServer(t, func(deps *Deps) { deps.Reports = &fakeReports{} })
	for _, path := range []string{"/api/v1/genres", "/api/v1/top-titles", "/api/v1/playback", "/api/v1/users/u1"} {
		recorder := ts.do(t, httptest.NewRequest(http.MethodPost, path, nil))
		if recorder.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s status = %d, want 405", path, recorder.Code)
		}
		if got := recorder.Header().Get("Allow"); got != http.MethodGet {
			t.Fatalf("%s Allow = %q, want GET", path, got)
		}
		var apiErr apiError
		decodeBody(t, recorder, &apiErr)
		if apiErr.Error.Code != "method_not_allowed" {
			t.Fatalf("%s code = %q", path, apiErr.Error.Code)
		}
	}
}

// TestTopTitlesForwardsCustomWindow pins that ?from=&to= reach the service
// alongside ?range= so the preset and the pair can travel together.
func TestTopTitlesForwardsCustomWindow(t *testing.T) {
	seconds := int64(3600)
	reports := &fakeReports{topTitles: analytics.TopTitlesReport{
		Range:      "custom",
		TotalPlays: 3,
		Titles: []analytics.TitlePlays{
			{ID: "s1", Name: "Example Show", SeriesID: "s1", ItemType: "Series", Plays: 2, UniqueViewers: 2, ObservedWatchSeconds: &seconds},
			{ID: "m1", Name: "Example Film", ItemType: "Movie", Plays: 1, UniqueViewers: 1},
		},
	}}
	ts := newTestServer(t, func(deps *Deps) { deps.Reports = reports })

	path := "/api/v1/top-titles?range=30d&from=2026-11-01T00:00:00Z&to=2026-12-01T00:00:00Z"
	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, path, nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body)
	}
	want := analytics.RangeRequest{Range: "30d", From: "2026-11-01T00:00:00Z", To: "2026-12-01T00:00:00Z"}
	if reports.lastRangeReq != want {
		t.Fatalf("forwarded request = %#v, want %#v", reports.lastRangeReq, want)
	}
	var raw struct {
		Range      string `json:"range"`
		TotalPlays int    `json:"total_plays"`
		Titles     []struct {
			ID                   string `json:"id"`
			Name                 string `json:"name"`
			SeriesID             string `json:"series_id"`
			ItemType             string `json:"item_type"`
			Plays                int    `json:"plays"`
			UniqueViewers        int    `json:"unique_viewers"`
			ObservedWatchSeconds *int64 `json:"observed_watch_seconds"`
		} `json:"titles"`
	}
	decodeBody(t, recorder, &raw)
	if raw.Range != "custom" || raw.TotalPlays != 3 || len(raw.Titles) != 2 {
		t.Fatalf("body = %+v", raw)
	}
	if raw.Titles[0].ID != "s1" || raw.Titles[0].Plays != 2 || raw.Titles[0].UniqueViewers != 2 ||
		raw.Titles[0].ObservedWatchSeconds == nil || *raw.Titles[0].ObservedWatchSeconds != 3600 {
		t.Fatalf("show row = %+v", raw.Titles[0])
	}
	if raw.Titles[1].ID != "m1" || raw.Titles[1].ObservedWatchSeconds != nil {
		t.Fatalf("film row = %+v, want observed null", raw.Titles[1])
	}
}
