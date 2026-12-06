package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeImporter struct {
	calls   int
	started bool
	err     error
}

func (f *fakeImporter) TriggerInitialImport(context.Context) (bool, error) {
	f.calls++
	return f.started, f.err
}

type testApp struct {
	app       *App
	paths     Paths
	importer  *fakeImporter
	logs      *bytes.Buffer
	bootstrap string
}

func newTestApp(t *testing.T, opts ...func(*Options)) *testApp {
	t.Helper()
	dir := t.TempDir()
	paths := PathsFor(filepath.Join(dir, "data"))
	logs := &bytes.Buffer{}
	importer := &fakeImporter{started: true}

	options := Options{
		Config: Config{DataDir: paths.DataDir},
		Paths:  paths,
		Logger: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Now:    func() time.Time { return time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC) },
		ServerInfo: func(string, string) ServerInfoClient {
			return StaticServerInfoClient{Version: "12.4.0"}
		},
		HistoryImporter: importer,
	}
	for _, opt := range opts {
		opt(&options)
	}

	application, err := New(context.Background(), options)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		if err := application.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	return &testApp{
		app:       application,
		paths:     paths,
		importer:  importer,
		logs:      logs,
		bootstrap: application.Secrets().Snapshot().BootstrapCode,
	}
}

func (ta *testApp) validInput() SetupInput {
	return SetupInput{
		BootstrapCode: ta.bootstrap,
		JellyfinURL:   "http://jellyfin.lan:8096/",
		APIKey:        "0123456789abcdef0123456789abcdef",
		Timezone:      "America/Toronto",
	}
}

func TestSetupRequiresBootstrapCode(t *testing.T) {
	ta := newTestApp(t)
	if ta.bootstrap == "" {
		t.Fatal("app.New did not generate a bootstrap code")
	}
	if len(ta.bootstrap) != 9 {
		t.Fatalf("bootstrap code %q is not XXXX-XXXX", ta.bootstrap)
	}

	status, err := ta.app.Setup().Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !status.SetupRequired || status.SetupComplete {
		t.Fatalf("status = %#v, want setup required", status)
	}
	if status.ServerVersion != "" || status.TrackingStartedAt != nil {
		t.Fatalf("pre-setup status leaked values: %#v", status)
	}
}

func TestSetupRejectsWrongBootstrapCode(t *testing.T) {
	ta := newTestApp(t)
	input := ta.validInput()
	input.BootstrapCode = "WRNG-CODE"

	if _, err := ta.app.Setup().Submit(context.Background(), input); !errors.Is(err, ErrInvalidBootstrapCode) {
		t.Fatalf("Submit wrong code = %v, want ErrInvalidBootstrapCode", err)
	}
	// A failed attempt must not consume the code.
	if ta.app.Secrets().Snapshot().BootstrapUsedAt != nil {
		t.Fatal("failed setup consumed the bootstrap code")
	}
	status, err := ta.app.Setup().Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !status.SetupRequired {
		t.Fatal("setup marked complete after a rejected attempt")
	}
}

func TestSetupValidatesFields(t *testing.T) {
	ta := newTestApp(t)
	cases := map[string]struct {
		mutate func(*SetupInput)
		field  string
	}{
		"missing bootstrap code": {func(in *SetupInput) { in.BootstrapCode = " " }, "bootstrap_code"},
		"bad url scheme":         {func(in *SetupInput) { in.JellyfinURL = "ftp://jellyfin.lan" }, "jellyfin_url"},
		"url with credentials":   {func(in *SetupInput) { in.JellyfinURL = "http://u:p@jellyfin.lan" }, "jellyfin_url"},
		"missing api key":        {func(in *SetupInput) { in.APIKey = "" }, "api_key"},
		"short api key":          {func(in *SetupInput) { in.APIKey = "short" }, "api_key"},
		"api key with space":     {func(in *SetupInput) { in.APIKey = "01234567 89abcdef" }, "api_key"},
		"missing timezone":       {func(in *SetupInput) { in.Timezone = "" }, "timezone"},
		"bogus timezone":         {func(in *SetupInput) { in.Timezone = "Mars/Olympus" }, "timezone"},
		"local timezone":         {func(in *SetupInput) { in.Timezone = "Local" }, "timezone"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			input := ta.validInput()
			tc.mutate(&input)
			_, err := ta.app.Setup().Submit(context.Background(), input)
			var validation *ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("Submit = %v, want ValidationError", err)
			}
			if _, ok := validation.Fields[tc.field]; !ok {
				t.Fatalf("fields = %#v, want %q", validation.Fields, tc.field)
			}
		})
	}
}

func TestSetupUnreachableServerLeavesSetupRetryable(t *testing.T) {
	ta := newTestApp(t, func(o *Options) {
		o.ServerInfo = func(string, string) ServerInfoClient {
			return StaticServerInfoClient{Err: errors.New("connection refused")}
		}
	})

	if _, err := ta.app.Setup().Submit(context.Background(), ta.validInput()); !errors.Is(err, ErrServerUnreachable) {
		t.Fatalf("Submit = %v, want ErrServerUnreachable", err)
	}
	if ta.app.Secrets().APIKey() != "" {
		t.Fatal("API key stored after a failed connectivity check")
	}
	if ta.app.Secrets().Snapshot().BootstrapUsedAt != nil {
		t.Fatal("bootstrap code consumed after a failed connectivity check")
	}
	status, err := ta.app.Setup().Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !status.SetupRequired {
		t.Fatal("setup completed despite unreachable server")
	}
}

func TestSetupCompletesOnceAndPersistsSafely(t *testing.T) {
	ctx := context.Background()
	ta := newTestApp(t)
	input := ta.validInput()

	result, err := ta.app.Setup().Submit(ctx, input)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.SetupRequired {
		t.Fatal("SetupRequired = true after successful setup")
	}
	if !result.ImportStarted {
		t.Fatal("ImportStarted = false, want true")
	}
	if result.ServerVersion != "12.4.0" {
		t.Fatalf("ServerVersion = %q", result.ServerVersion)
	}
	if ta.importer.calls != 1 {
		t.Fatalf("import trigger calls = %d, want 1", ta.importer.calls)
	}

	status, err := ta.app.Setup().Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.SetupRequired || !status.SetupComplete || status.ServerVersion != "12.4.0" {
		t.Fatalf("status = %#v", status)
	}
	if status.TrackingStartedAt == nil || !status.TrackingStartedAt.Equal(ta.app.Now().UTC()) {
		t.Fatalf("tracking start = %v, want %v", status.TrackingStartedAt, ta.app.Now().UTC())
	}

	view, err := ta.app.Settings(ctx)
	if err != nil {
		t.Fatalf("Settings: %v", err)
	}
	if view.JellyfinURL != "http://jellyfin.lan:8096" {
		t.Fatalf("settings url = %q", view.JellyfinURL)
	}
	if view.Timezone != "America/Toronto" || !view.SetupComplete || !view.ConnectionOK {
		t.Fatalf("settings = %#v", view)
	}
	if view.LastConnectionTestAt == nil {
		t.Fatal("last_connection_test_at not recorded")
	}

	// The key lives in secrets.json, never in the database.
	if ta.app.Secrets().APIKey() != input.APIKey {
		t.Fatal("API key not stored in secrets")
	}
	if err := assertKeyAbsentFromStore(t, ta, input.APIKey); err != nil {
		t.Fatal(err)
	}
	if ta.app.Secrets().Snapshot().BootstrapUsedAt == nil {
		t.Fatal("bootstrap code not marked used")
	}

	// Second submit is refused and does not re-trigger the import.
	if _, err := ta.app.Setup().Submit(ctx, input); !errors.Is(err, ErrSetupComplete) {
		t.Fatalf("second Submit = %v, want ErrSetupComplete", err)
	}
	if ta.importer.calls != 1 {
		t.Fatalf("import trigger calls after replay = %d, want 1", ta.importer.calls)
	}
}

func TestSetupImportFailureStillCompletes(t *testing.T) {
	ta := newTestApp(t, func(o *Options) {
		o.HistoryImporter = &fakeImporter{started: false, err: errors.New("queue full")}
	})
	result, err := ta.app.Setup().Submit(context.Background(), ta.validInput())
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.ImportStarted {
		t.Fatal("ImportStarted = true despite importer error")
	}
	status, err := ta.app.Setup().Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !status.SetupComplete {
		t.Fatal("setup not complete after importer error")
	}
}

func TestSetupDoesNotLogSecrets(t *testing.T) {
	ta := newTestApp(t)
	input := ta.validInput()
	if _, err := ta.app.Setup().Submit(context.Background(), input); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	logs := ta.logs.String()
	if strings.Contains(logs, input.APIKey) {
		t.Fatal("API key appeared in logs")
	}
	if strings.Contains(logs, input.BootstrapCode) {
		t.Fatal("bootstrap code appeared in logs")
	}
	if strings.Contains(logs, ta.bootstrap) {
		t.Fatal("bootstrap code appeared in startup logs")
	}
}

func TestSetupNeedsUsableBootstrapCode(t *testing.T) {
	ta := newTestApp(t)
	// Simulate a consumed code without setup completing (e.g. an operator
	// rotated after a crash). Submit must say the code is unavailable.
	if err := ta.app.Secrets().MarkBootstrapUsed(ta.app.Now()); err != nil {
		t.Fatalf("MarkBootstrapUsed: %v", err)
	}
	if _, err := ta.app.Setup().Submit(context.Background(), ta.validInput()); !errors.Is(err, ErrBootstrapUnavailable) {
		t.Fatalf("Submit = %v, want ErrBootstrapUnavailable", err)
	}
}

func TestReadiness(t *testing.T) {
	ctx := context.Background()
	ta := newTestApp(t)
	checks, ok := ta.app.Readiness(ctx)
	if !ok {
		t.Fatalf("Readiness not ok: %#v", checks)
	}
	for _, key := range []string{"database", "migrations", "secrets"} {
		if checks[key] != "ok" {
			t.Fatalf("checks[%q] = %q, want ok", key, checks[key])
		}
	}

	if err := ta.app.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	checks, ok = ta.app.Readiness(ctx)
	if ok {
		t.Fatal("Readiness still ok after closing the store")
	}
	if checks["database"] != "unavailable" {
		t.Fatalf("checks = %#v", checks)
	}
}

func TestRecordConnectionTest(t *testing.T) {
	ctx := context.Background()
	ta := newTestApp(t)
	at := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)

	if err := ta.app.RecordConnectionTest(ctx, false, at); err != nil {
		t.Fatalf("RecordConnectionTest: %v", err)
	}
	view, err := ta.app.Settings(ctx)
	if err != nil {
		t.Fatalf("Settings: %v", err)
	}
	if view.ConnectionOK {
		t.Fatal("ConnectionOK = true after a failed test")
	}
	if view.LastConnectionTestAt == nil || !view.LastConnectionTestAt.Equal(at) {
		t.Fatalf("last test at = %v, want %v", view.LastConnectionTestAt, at)
	}

	if err := ta.app.RecordConnectionTest(ctx, true, at.Add(time.Hour)); err != nil {
		t.Fatalf("RecordConnectionTest ok: %v", err)
	}
	view, err = ta.app.Settings(ctx)
	if err != nil {
		t.Fatalf("Settings: %v", err)
	}
	if !view.ConnectionOK {
		t.Fatal("ConnectionOK = false after a successful test")
	}
}

// assertKeyAbsentFromStore walks every stored settings value to prove the API
// key never reaches SQLite.
func assertKeyAbsentFromStore(t *testing.T, ta *testApp, key string) error {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+ta.paths.Database+"?mode=ro")
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	var values string
	err = db.QueryRowContext(context.Background(),
		`SELECT coalesce(group_concat(key || '=' || value, '|'), '') FROM app_settings`).Scan(&values)
	if err != nil {
		return err
	}
	if strings.Contains(values, key) {
		return errors.New("api key found in app_settings")
	}

	var users string
	err = db.QueryRowContext(context.Background(),
		`SELECT coalesce(group_concat(name, '|'), '') FROM users`).Scan(&users)
	if err != nil {
		return err
	}
	if strings.Contains(users, key) {
		return errors.New("api key found in users")
	}
	return nil
}
