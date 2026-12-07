package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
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
	for _, path := range []string{"/api/v1/genres", "/api/v1/playback", "/api/v1/users/u1"} {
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
