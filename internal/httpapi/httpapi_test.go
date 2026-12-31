package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/app"
)

type fakeSetup struct {
	status    app.SetupStatus
	statusErr error
	result    app.SetupResult
	submitErr error

	calls     int
	lastInput app.SetupInput
}

func (f *fakeSetup) Status(context.Context) (app.SetupStatus, error) {
	return f.status, f.statusErr
}

func (f *fakeSetup) Submit(_ context.Context, input app.SetupInput) (app.SetupResult, error) {
	f.calls++
	f.lastInput = input
	if f.submitErr != nil {
		return app.SetupResult{}, f.submitErr
	}
	return f.result, nil
}

type fakeSettings struct {
	view  app.SettingsView
	err   error
	panic bool
}

func (f *fakeSettings) Settings(context.Context) (app.SettingsView, error) {
	if f.panic {
		panic("settings exploded")
	}
	return f.view, f.err
}

type testServer struct {
	handler  http.Handler
	setup    *fakeSetup
	settings *fakeSettings
	logs     *bytes.Buffer
}

func newTestServer(t *testing.T, mutate ...func(*Deps)) *testServer {
	t.Helper()
	logs := &bytes.Buffer{}
	setup := &fakeSetup{
		status: app.SetupStatus{SetupRequired: true},
		result: app.SetupResult{SetupRequired: false, ImportStarted: true, ServerVersion: "12.4.0"},
	}
	settings := &fakeSettings{view: app.SettingsView{}}
	deps := Deps{
		Setup:    setup,
		Settings: settings,
		Ready: func(context.Context) (map[string]string, bool) {
			return map[string]string{"database": "ok"}, true
		},
		Logger: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	for _, fn := range mutate {
		fn(&deps)
	}
	return &testServer{handler: New(deps), setup: setup, settings: settings, logs: logs}
}

func (ts *testServer) do(t *testing.T, request *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	ts.handler.ServeHTTP(recorder, request)
	return recorder
}

func newSetupHTTPRequest(body string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Host = "jellymetrics.lan"
	return request
}

func decodeBody(t *testing.T, recorder *httptest.ResponseRecorder, into any) {
	t.Helper()
	if err := json.Unmarshal(recorder.Body.Bytes(), into); err != nil {
		t.Fatalf("decode body %q: %v", recorder.Body.String(), err)
	}
}

func TestHealthz(t *testing.T) {
	ts := newTestServer(t)
	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var body map[string]string
	decodeBody(t, recorder, &body)
	if body["status"] != "ok" {
		t.Fatalf("body = %#v", body)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}

func TestReadyz(t *testing.T) {
	ts := newTestServer(t)
	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var body readyResponse
	decodeBody(t, recorder, &body)
	if body.Status != "ok" || body.Checks["database"] != "ok" {
		t.Fatalf("body = %#v", body)
	}

	ts = newTestServer(t, func(deps *Deps) {
		deps.Ready = func(context.Context) (map[string]string, bool) {
			return map[string]string{"database": "unavailable"}, false
		}
	})
	recorder = ts.do(t, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
	decodeBody(t, recorder, &body)
	if body.Status != "unavailable" || body.Checks["database"] != "unavailable" {
		t.Fatalf("body = %#v", body)
	}
}

func TestSetupStatus(t *testing.T) {
	tracking := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	ts := newTestServer(t, func(deps *Deps) {
		deps.Setup.(*fakeSetup).status = app.SetupStatus{
			SetupRequired:     false,
			SetupComplete:     true,
			ServerVersion:     "12.4.0",
			TrackingStartedAt: &tracking,
		}
	})
	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/setup/status", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var body setupStatusResponse
	decodeBody(t, recorder, &body)
	if body.SetupRequired || !body.SetupComplete || body.ServerVersion != "12.4.0" {
		t.Fatalf("body = %#v", body)
	}
	if body.TrackingStartedAt == nil || *body.TrackingStartedAt != "2026-12-06T12:00:00Z" {
		t.Fatalf("tracking_started_at = %v", body.TrackingStartedAt)
	}

	var raw map[string]any
	decodeBody(t, recorder, &raw)
	if _, ok := raw["tracking_started_at"]; !ok {
		t.Fatalf("tracking_started_at missing from JSON: %#v", raw)
	}
}

func TestSetupSubmitSuccess(t *testing.T) {
	ts := newTestServer(t)
	body := `{"bootstrap_code":"ABCD-EFGH","jellyfin_url":"http://jellyfin.lan:8096","api_key":"0123456789abcdef0123456789abcdef","timezone":"America/Toronto"}`
	recorder := ts.do(t, newSetupHTTPRequest(body))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
	}
	var response setupResponse
	decodeBody(t, recorder, &response)
	if !response.OK || response.SetupRequired || !response.ImportStarted || response.ServerVersion != "12.4.0" {
		t.Fatalf("response = %#v", response)
	}
	if ts.setup.calls != 1 {
		t.Fatalf("setup calls = %d, want 1", ts.setup.calls)
	}
	if ts.setup.lastInput.APIKey != "0123456789abcdef0123456789abcdef" {
		t.Fatal("api key was not passed through to the service")
	}
}

func TestSetupRejectsCrossOrigin(t *testing.T) {
	body := `{"bootstrap_code":"ABCD-EFGH","jellyfin_url":"http://jellyfin.lan","api_key":"1234567890abcdef","timezone":"UTC"}`

	ts := newTestServer(t)
	request := newSetupHTTPRequest(body)
	request.Header.Set("Origin", "http://evil.example")
	recorder := ts.do(t, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403", recorder.Code)
	}
	var apiErr apiError
	decodeBody(t, recorder, &apiErr)
	if apiErr.Error.Code != "origin_rejected" {
		t.Fatalf("error code = %q", apiErr.Error.Code)
	}
	if ts.setup.calls != 0 {
		t.Fatal("cross-origin request reached the setup service")
	}

	ts = newTestServer(t)
	request = newSetupHTTPRequest(body)
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	recorder = ts.do(t, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("cross-site metadata status = %d, want 403", recorder.Code)
	}
	if ts.setup.calls != 0 {
		t.Fatal("cross-site metadata request reached the setup service")
	}
}

func TestSetupAcceptsSameOrigin(t *testing.T) {
	body := `{"bootstrap_code":"ABCD-EFGH","jellyfin_url":"http://jellyfin.lan","api_key":"1234567890abcdef","timezone":"UTC"}`
	for name, origin := range map[string]string{
		"same host and port": "http://jellymetrics.lan:8080",
		"https default port": "https://jellymetrics.lan",
		"no origin (curl)":   "",
	} {
		t.Run(name, func(t *testing.T) {
			ts := newTestServer(t)
			request := newSetupHTTPRequest(body)
			if origin != "" {
				request.Header.Set("Origin", origin)
			}
			recorder := ts.do(t, request)
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body)
			}
		})
	}
}

func TestHostValidation(t *testing.T) {
	ts := newTestServer(t)
	for _, host := range []string{"bad host", "", "jellymetrics.lan:notaport", "a/b", "jellymetrics.lan:99999"} {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/setup/status", nil)
		request.Host = host
		recorder := ts.do(t, request)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("host %q status = %d, want 400", host, recorder.Code)
		}
		var apiErr apiError
		decodeBody(t, recorder, &apiErr)
		if apiErr.Error.Code != "invalid_host" {
			t.Fatalf("host %q error code = %q", host, apiErr.Error.Code)
		}
	}
}

func TestHostAllowlist(t *testing.T) {
	ts := newTestServer(t, func(deps *Deps) {
		deps.AllowedHosts = []string{"metrics.lan", "jellymetrics.example.test:8443"}
	})
	cases := map[string]int{
		"metrics.lan":                    http.StatusOK,
		"metrics.lan:8080":               http.StatusOK,
		"jellymetrics.example.test:8443": http.StatusOK,
		"jellymetrics.example.test:9999": http.StatusBadRequest,
		"other.lan":                      http.StatusBadRequest,
		"127.0.0.1:8080":                 http.StatusOK,
		"localhost:8080":                 http.StatusOK,
	}
	for host, want := range cases {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/setup/status", nil)
		request.Host = host
		recorder := ts.do(t, request)
		if recorder.Code != want {
			t.Errorf("host %q status = %d, want %d", host, recorder.Code, want)
		}
	}
}

func TestSetupBodyValidation(t *testing.T) {
	cases := map[string]struct {
		body        string
		contentType string
		wantStatus  int
		wantCode    string
	}{
		"invalid json":      {`{`, "application/json", http.StatusBadRequest, "invalid_json"},
		"trailing data":     {`{} {}`, "application/json", http.StatusBadRequest, "invalid_json"},
		"empty body":        {``, "application/json", http.StatusBadRequest, "invalid_json"},
		"form content type": {`bootstrap_code=x`, "application/x-www-form-urlencoded", http.StatusBadRequest, "unsupported_media_type"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ts := newTestServer(t)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/setup", strings.NewReader(tc.body))
			request.Header.Set("Content-Type", tc.contentType)
			request.Host = "jellymetrics.lan"
			recorder := ts.do(t, request)
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", recorder.Code, tc.wantStatus)
			}
			var apiErr apiError
			decodeBody(t, recorder, &apiErr)
			if apiErr.Error.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", apiErr.Error.Code, tc.wantCode)
			}
			if ts.setup.calls != 0 {
				t.Fatal("malformed request reached the setup service")
			}
		})
	}
}

func TestSetupErrorMapping(t *testing.T) {
	validation := &app.ValidationError{Fields: map[string]string{"timezone": "required"}}
	cases := map[string]struct {
		err        error
		wantStatus int
		wantCode   string
	}{
		"validation":         {validation, http.StatusBadRequest, "invalid_setup"},
		"already complete":   {app.ErrSetupComplete, http.StatusConflict, "setup_complete"},
		"bad code":           {app.ErrInvalidBootstrapCode, http.StatusUnauthorized, "invalid_bootstrap_code"},
		"no code":            {app.ErrBootstrapUnavailable, http.StatusServiceUnavailable, "bootstrap_unavailable"},
		"server unreachable": {app.ErrServerUnreachable, http.StatusBadGateway, "jellyfin_unreachable"},
		"internal":           {errors.New("database on fire"), http.StatusInternalServerError, "internal_error"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ts := newTestServer(t, func(deps *Deps) {
				deps.Setup.(*fakeSetup).submitErr = tc.err
			})
			recorder := ts.do(t, newSetupHTTPRequest(`{"bootstrap_code":"ABCD-EFGH","jellyfin_url":"http://jellyfin.lan","api_key":"1234567890abcdef","timezone":"UTC"}`))
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", recorder.Code, tc.wantStatus, recorder.Body)
			}
			var apiErr apiError
			decodeBody(t, recorder, &apiErr)
			if apiErr.Error.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", apiErr.Error.Code, tc.wantCode)
			}
			if strings.Contains(recorder.Body.String(), "1234567890abcdef") {
				t.Fatal("api key echoed in the error response")
			}
		})
	}

	// Validation errors surface their field map.
	ts := newTestServer(t, func(deps *Deps) {
		deps.Setup.(*fakeSetup).submitErr = validation
	})
	recorder := ts.do(t, newSetupHTTPRequest(`{"bootstrap_code":"ABCD-EFGH","jellyfin_url":"http://jellyfin.lan","api_key":"1234567890abcdef","timezone":""}`))
	var apiErr apiError
	decodeBody(t, recorder, &apiErr)
	if apiErr.Error.Fields["timezone"] != "required" {
		t.Fatalf("fields = %#v", apiErr.Error.Fields)
	}
}

func TestSettingsResponse(t *testing.T) {
	testedAt := time.Date(2026, 12, 5, 8, 30, 0, 0, time.UTC)
	ts := newTestServer(t, func(deps *Deps) {
		deps.Settings.(*fakeSettings).view = app.SettingsView{
			JellyfinURL:          "http://jellyfin.lan:8096",
			ServerVersion:        "12.4.0",
			Timezone:             "America/Toronto",
			SetupComplete:        true,
			ConnectionOK:         true,
			LastConnectionTestAt: &testedAt,
		}
	})
	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var body settingsResponse
	decodeBody(t, recorder, &body)
	if body.JellyfinURL != "http://jellyfin.lan:8096" || body.Timezone != "America/Toronto" {
		t.Fatalf("body = %#v", body)
	}
	if body.LastConnectionTestAt == nil || *body.LastConnectionTestAt != "2026-12-05T08:30:00Z" {
		t.Fatalf("last_connection_test_at = %v", body.LastConnectionTestAt)
	}
	var raw map[string]any
	decodeBody(t, recorder, &raw)
	for _, key := range []string{"api_key", "bootstrap_code", "jellyfin_api_key"} {
		if _, ok := raw[key]; ok {
			t.Fatalf("settings leaked %q: %#v", key, raw)
		}
	}
}

func TestNoCorsHeaders(t *testing.T) {
	ts := newTestServer(t)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	request.Header.Set("Origin", "http://evil.example")
	recorder := ts.do(t, request)
	for header := range recorder.Header() {
		if strings.HasPrefix(strings.ToLower(header), "access-control-") {
			t.Fatalf("unexpected CORS header %q", header)
		}
	}
}

func TestMethodNotAllowedIsJSON(t *testing.T) {
	ts := newTestServer(t)
	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/setup", nil))
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", recorder.Code)
	}
	if got := recorder.Header().Get("Allow"); got != http.MethodPost {
		t.Fatalf("Allow = %q, want POST", got)
	}
	var apiErr apiError
	decodeBody(t, recorder, &apiErr)
	if apiErr.Error.Code != "method_not_allowed" {
		t.Fatalf("code = %q", apiErr.Error.Code)
	}
}

func TestAPINotFoundIsJSON(t *testing.T) {
	ts := newTestServer(t)
	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/nope", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
	var apiErr apiError
	decodeBody(t, recorder, &apiErr)
	if apiErr.Error.Code != "not_found" {
		t.Fatalf("code = %q", apiErr.Error.Code)
	}

	recorder = ts.do(t, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("root status = %d, want 404", recorder.Code)
	}
}

func TestPanicReturnsJSON(t *testing.T) {
	ts := newTestServer(t, func(deps *Deps) {
		deps.Settings.(*fakeSettings).panic = true
	})
	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
	var apiErr apiError
	decodeBody(t, recorder, &apiErr)
	if apiErr.Error.Code != "internal_error" {
		t.Fatalf("code = %q", apiErr.Error.Code)
	}
	if !strings.Contains(ts.logs.String(), "panic serving request") {
		t.Fatal("panic was not logged")
	}
}

func TestLogsRedactSecrets(t *testing.T) {
	ts := newTestServer(t, func(deps *Deps) {
		deps.Setup.(*fakeSetup).submitErr = errors.New("upstream rejected key 0123456789abcdef0123456789abcdef")
	})
	body := `{"bootstrap_code":"WXYZ-2345","jellyfin_url":"http://jellyfin.lan","api_key":"0123456789abcdef0123456789abcdef","timezone":"UTC"}`
	recorder := ts.do(t, newSetupHTTPRequest(body))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
	logs := ts.logs.String()
	if strings.Contains(logs, "0123456789abcdef0123456789abcdef") {
		t.Fatal("api key appeared in logs")
	}
	if strings.Contains(logs, "WXYZ-2345") {
		t.Fatal("bootstrap code appeared in logs")
	}
}

func TestSecurityHeaders(t *testing.T) {
	ts := newTestServer(t)
	recorder := ts.do(t, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	for header, want := range map[string]string{
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
		"X-Frame-Options":        "DENY",
	} {
		if got := recorder.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}
