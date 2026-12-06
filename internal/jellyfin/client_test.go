package jellyfin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

const testAPIKey = "s3cr3t-api-key-value"

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

// newTestClient starts an httptest server running handler and returns a client
// pointed at it, plus a pointer to the last observed request URL.
func newTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *url.URL) {
	t.Helper()
	var lastURL url.URL
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastURL = *r.URL
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient(Config{BaseURL: srv.URL, APIKey: testAPIKey})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return c, &lastURL
}

func TestNewClientValidation(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{"empty url", Config{APIKey: "k"}},
		{"bad scheme", Config{BaseURL: "ftp://host", APIKey: "k"}},
		{"no host", Config{BaseURL: "http://", APIKey: "k"}},
		{"missing key", Config{BaseURL: "http://host:8096"}},
		{"query in url", Config{BaseURL: "http://host:8096/?x=1", APIKey: "k"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewClient(tc.cfg); err == nil {
				t.Fatalf("NewClient(%+v) succeeded, want error", tc.cfg)
			}
		})
	}

	c, err := NewClient(Config{BaseURL: "http://host:8096/jellyfin/", APIKey: "k"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if got, want := c.BaseURL(), "http://host:8096/jellyfin"; got != want {
		t.Fatalf("BaseURL() = %q, want %q", got, want)
	}
	if strings.Contains(c.String(), "k") && strings.Contains(c.String(), "Token") {
		t.Fatalf("String() leaks credentials: %q", c.String())
	}
}

func TestRequestAuthHeaderAndPathPrefix(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.Header.Get("Authorization"), `MediaBrowser Token="`+testAPIKey+`"`; got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q, want application/json", got)
		}
		if got := r.Header.Get("User-Agent"); got != "JellyMetrics" {
			t.Errorf("User-Agent = %q, want JellyMetrics", got)
		}
		if _, ok := r.URL.Query()["api_key"]; ok {
			t.Errorf("API key must not travel in the query string: %s", r.URL)
		}
		if strings.Contains(r.URL.String(), testAPIKey) {
			t.Errorf("API key leaked into URL: %s", r.URL)
		}
		if got, want := r.URL.Path, "/jellyfin/System/Info"; got != want {
			t.Errorf("path = %q, want %q", got, want)
		}
		_, _ = w.Write([]byte(`{"ServerName":"Test Server","Version":"12.4.0","Id":"server-0000"}`))
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient(Config{BaseURL: srv.URL + "/jellyfin/", APIKey: testAPIKey})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	info, err := c.SystemInfo(context.Background())
	if err != nil {
		t.Fatalf("SystemInfo: %v", err)
	}
	if info.Version != "12.4.0" || info.ServerName != "Test Server" {
		t.Fatalf("SystemInfo = %+v", info)
	}
}

func TestActivityLogEntriesRequestAndDecode(t *testing.T) {
	page1 := readFixture(t, "activity_log_page1.json")
	c, lastURL := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.Path, "/System/ActivityLog/Entries"; got != want {
			t.Errorf("path = %q, want %q", got, want)
		}
		_, _ = w.Write(page1)
	})

	page, err := c.ActivityLogEntries(context.Background(), ActivityQuery{
		Limit:     3,
		MaxDate:   time.Date(2025, 7, 12, 19, 0, 0, 0, time.UTC),
		Ascending: false,
	})
	if err != nil {
		t.Fatalf("ActivityLogEntries: %v", err)
	}

	q := lastURL.Query()
	wantQuery := map[string]string{
		"limit":      "3",
		"startIndex": "0",
		"sortBy":     "DateCreated",
		"sortOrder":  "Descending",
		"maxDate":    "2025-07-12T19:00:00Z",
	}
	for key, want := range wantQuery {
		if got := q.Get(key); got != want {
			t.Errorf("query %s = %q, want %q", key, got, want)
		}
	}
	if _, ok := q["minDate"]; ok {
		t.Errorf("unset MinDate must not be sent, got %q", q.Get("minDate"))
	}

	if page.TotalRecordCount != 6 || page.StartIndex != 0 {
		t.Fatalf("page header = %+v", page)
	}
	if len(page.Items) != 3 {
		t.Fatalf("len(Items) = %d, want 3", len(page.Items))
	}
	first := page.Items[0]
	if first.ID != 9006 || first.Type != "playback.stop" {
		t.Fatalf("first entry = %+v", first)
	}
	if want := time.Date(2025, 7, 12, 21, 42, 11, 123456700, time.UTC); !first.Date.Equal(want) {
		t.Fatalf("first entry date = %s, want %s", first.Date, want)
	}
	if first.UserID != "8f0c0d00-2222-4222-8222-00000000000a" {
		t.Fatalf("first entry user = %q", first.UserID)
	}
	if got := page.Items[2]; got.ItemID != "0a1b2c3d-1111-4111-8111-000000000002" || got.UserID != "00000000-0000-0000-0000-000000000000" {
		t.Fatalf("system entry = %+v", got)
	}
}

func TestActivityLogAscendingWindow(t *testing.T) {
	c, lastURL := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(readFixture(t, "activity_log_overlap.json"))
	})

	from := time.Date(2025, 7, 12, 20, 0, 0, 0, time.UTC)
	to := time.Date(2025, 7, 12, 20, 35, 0, 0, time.UTC)
	page, err := c.ActivityLogEntries(context.Background(), ActivityQuery{
		Limit:     200,
		MinDate:   from,
		MaxDate:   to,
		Ascending: true,
	})
	if err != nil {
		t.Fatalf("ActivityLogEntries: %v", err)
	}
	q := lastURL.Query()
	if got := q.Get("sortOrder"); got != "Ascending" {
		t.Fatalf("sortOrder = %q, want Ascending", got)
	}
	if got := q.Get("minDate"); got != "2025-07-12T20:00:00Z" {
		t.Fatalf("minDate = %q", got)
	}
	if got := q.Get("maxDate"); got != "2025-07-12T20:35:00Z" {
		t.Fatalf("maxDate = %q", got)
	}
	if len(page.Items) != 2 || page.Items[1].ID != 9007 {
		t.Fatalf("overlap page = %+v", page.Items)
	}
}

func TestActivityLogRejectsZeroLimit(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("server must not be called for an invalid limit")
	})
	if _, err := c.ActivityLogEntries(context.Background(), ActivityQuery{}); err == nil {
		t.Fatal("want error for zero limit")
	}
}

func TestSessionsFixture(t *testing.T) {
	c, lastURL := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.Path, "/Sessions"; got != want {
			t.Errorf("path = %q, want %q", got, want)
		}
		_, _ = w.Write(readFixture(t, "sessions.json"))
	})

	sessions, err := c.Sessions(context.Background())
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	if len(lastURL.Query()) != 0 {
		t.Fatalf("Sessions must not send filters, got %s", lastURL.RawQuery)
	}
	if len(sessions) != 3 {
		t.Fatalf("len(sessions) = %d, want 3", len(sessions))
	}

	playing := sessions[0]
	if playing.ID != "session-0001" || playing.UserName != "ada" || !playing.IsActive {
		t.Fatalf("playing session = %+v", playing)
	}
	if playing.PlayState.PositionTicks == nil || *playing.PlayState.PositionTicks != 1_200_000_000 {
		t.Fatalf("position ticks = %v", playing.PlayState.PositionTicks)
	}
	if playing.PlayState.IsPaused {
		t.Fatal("session 1 should not be paused")
	}
	if playing.PlayState.PlayMethod != "DirectPlay" {
		t.Fatalf("play method = %q", playing.PlayState.PlayMethod)
	}
	if playing.NowPlayingItem == nil || playing.NowPlayingItem.Type != "Episode" {
		t.Fatalf("now playing = %+v", playing.NowPlayingItem)
	}
	if playing.DeviceName != "Living Room TV" || playing.Client != "Jellyfin Android TV" {
		t.Fatalf("device/client = %q/%q", playing.DeviceName, playing.Client)
	}

	if !sessions[1].PlayState.IsPaused || sessions[1].UserID != "8f0c0d00-3333-4333-8333-00000000000b" {
		t.Fatalf("paused session = %+v", sessions[1])
	}
	if sessions[2].PlayState.PositionTicks != nil {
		t.Fatalf("browsing session must have nil position, got %v", *sessions[2].PlayState.PositionTicks)
	}
	if sessions[2].NowPlayingItem != nil {
		t.Fatalf("browsing session must have no item, got %+v", sessions[2].NowPlayingItem)
	}
}

func TestUsersFixtureIncludesHiddenUsers(t *testing.T) {
	c, lastURL := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.Path, "/Users"; got != want {
			t.Errorf("path = %q, want %q", got, want)
		}
		for _, filter := range []string{"isHidden", "isDisabled"} {
			if _, ok := r.URL.Query()[filter]; ok {
				t.Errorf("GET /Users must not filter by %s; hidden users are required", filter)
			}
		}
		_, _ = w.Write(readFixture(t, "users.json"))
	})

	users, err := c.Users(context.Background())
	if err != nil {
		t.Fatalf("Users: %v", err)
	}
	if len(lastURL.Query()) != 0 {
		t.Fatalf("Users must not send filters, got %s", lastURL.RawQuery)
	}
	if len(users) != 3 {
		t.Fatalf("len(users) = %d, want 3", len(users))
	}
	byName := map[string]User{}
	for _, u := range users {
		byName[u.Name] = u
	}
	if byName["ada"].IsHidden || byName["ada"].IsDisabled {
		t.Fatalf("ada = %+v", byName["ada"])
	}
	if !byName["bo"].IsHidden {
		t.Fatalf("hidden user bo lost its flag: %+v", byName["bo"])
	}
	if !byName["cleo"].IsDisabled {
		t.Fatalf("disabled user cleo lost its flag: %+v", byName["cleo"])
	}
	if byName["ada"].LastActivityDate == nil || !byName["ada"].LastActivityDate.Equal(time.Date(2025, 7, 12, 20, 18, 40, 0, time.UTC)) {
		t.Fatalf("ada last activity = %v", byName["ada"].LastActivityDate)
	}
}

func TestAPIErrorDoesNotLeakKey(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("Unauthorized\n\n"))
	})
	_, err := c.Sessions(context.Background())
	if err == nil {
		t.Fatal("want error")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T, want *APIError", err)
	}
	if !apiErr.IsUnauthorized() || apiErr.IsNotFound() {
		t.Fatalf("status helpers wrong for %d", apiErr.StatusCode)
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Fatalf("error leaks API key: %v", err)
	}
	if strings.Contains(err.Error(), "\n") {
		t.Fatalf("error body was not collapsed: %q", err.Error())
	}
}

func TestAPIErrorNotFound(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	_, err := c.Users(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !apiErr.IsNotFound() {
		t.Fatalf("err = %v, want 404 APIError", err)
	}
}

func TestParseTime(t *testing.T) {
	withFraction := time.Date(2025, 7, 10, 18, 31, 42, 123456700, time.UTC)
	tests := []struct {
		in   string
		want time.Time
	}{
		{"2025-07-10T18:31:42.1234567Z", withFraction},
		{"2025-07-10T18:31:42Z", time.Date(2025, 7, 10, 18, 31, 42, 0, time.UTC)},
		{"2025-07-10T18:31:42.1234567", withFraction},
		{"2025-07-10T18:31:42", time.Date(2025, 7, 10, 18, 31, 42, 0, time.UTC)},
	}
	for _, tc := range tests {
		got, err := ParseTime(tc.in)
		if err != nil {
			t.Fatalf("ParseTime(%q): %v", tc.in, err)
		}
		if !got.Equal(tc.want) {
			t.Fatalf("ParseTime(%q) = %s, want %s", tc.in, got, tc.want)
		}
		if got.Location() != time.UTC {
			t.Fatalf("ParseTime(%q) location = %s, want UTC", tc.in, got.Location())
		}
	}
	for _, bad := range []string{"", "yesterday", "2025-13-01T00:00:00Z"} {
		if _, err := ParseTime(bad); err == nil {
			t.Fatalf("ParseTime(%q) succeeded, want error", bad)
		}
	}
}

func TestTicksToSeconds(t *testing.T) {
	tests := []struct{ ticks, want int64 }{
		{0, 0},
		{-10_000_000, 0},
		{10_000_000, 1},
		{15_999_999, 1},
		{20_000_000, 2},
	}
	for _, tc := range tests {
		if got := TicksToSeconds(tc.ticks); got != tc.want {
			t.Fatalf("TicksToSeconds(%d) = %d, want %d", tc.ticks, got, tc.want)
		}
	}
}
