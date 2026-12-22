package catalog

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/jobs"
	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/quality"
	"github.com/samuelloranger/jellymetrics/internal/store"
)

type fakeCatalogStore struct {
	settings map[string]string

	upserted    []store.CatalogItem
	seenAt      time.Time
	facts       []quality.Media
	findings    []quality.Finding
	ruleVersion string
	findingsAt  time.Time

	getErr   error
	setErr   error
	factsErr error
}

func newFakeCatalogStore() *fakeCatalogStore {
	return &fakeCatalogStore{settings: map[string]string{}}
}

func (f *fakeCatalogStore) GetSetting(_ context.Context, key string) (string, error) {
	if f.getErr != nil {
		return "", f.getErr
	}
	if value, ok := f.settings[key]; ok {
		return value, nil
	}
	return "", ports.ErrNotFound
}

func (f *fakeCatalogStore) SetSetting(_ context.Context, key, value string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.settings[key] = value
	return nil
}

func (f *fakeCatalogStore) UpsertCatalogItems(_ context.Context, items []store.CatalogItem, seenAt time.Time) (int, error) {
	f.upserted = append(f.upserted, items...)
	f.seenAt = seenAt
	return len(items), nil
}

func (f *fakeCatalogStore) MediaFacts(context.Context, time.Time) ([]quality.Media, error) {
	return f.facts, f.factsErr
}

func (f *fakeCatalogStore) ReplaceQualityFindings(_ context.Context, findings []quality.Finding, ruleVersion string, updatedAt time.Time) error {
	f.findings = findings
	f.ruleVersion = ruleVersion
	f.findingsAt = updatedAt
	return nil
}

type fakeSource struct {
	pages    map[int]jellyfin.CatalogPage
	counts   jellyfin.ItemCounts
	countErr error
	users    []jellyfin.User
	usersErr error
	err      error
	calls    []jellyfin.CatalogQuery
}

func (f *fakeSource) Users(context.Context) ([]jellyfin.User, error) {
	return f.users, f.usersErr
}

func (f *fakeSource) Items(_ context.Context, q jellyfin.CatalogQuery) (jellyfin.CatalogPage, error) {
	f.calls = append(f.calls, q)
	if f.err != nil {
		return jellyfin.CatalogPage{}, f.err
	}
	page, ok := f.pages[q.StartIndex]
	if !ok {
		return jellyfin.CatalogPage{StartIndex: q.StartIndex}, nil
	}
	return page, nil
}

func (f *fakeSource) ItemsCounts(context.Context) (jellyfin.ItemCounts, error) {
	return f.counts, f.countErr
}

func TestSyncWalksLibraryAndRecomputesQuality(t *testing.T) {
	now := time.Date(2026, 12, 6, 3, 30, 0, 0, time.UTC)
	created := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)

	storeFake := newFakeCatalogStore()
	storeFake.facts = []quality.Media{
		{ItemID: "dvd", ItemName: "DVD", Width: 720, Height: 480},
		{ItemID: "thin", ItemName: "Thin", Width: 1920, Height: 1080, Bitrate: 750_000},
		{ItemID: "fine", ItemName: "Fine", Width: 1920, Height: 1080, Bitrate: 8_000_000},
	}
	source := &fakeSource{
		pages: map[int]jellyfin.CatalogPage{
			0: {
				StartIndex: 0,
				Items: []jellyfin.CatalogItem{
					{ID: "dvd", Name: "DVD", Type: "Movie", Width: 720, Height: 480, DateCreated: &created},
					{ID: "thin", Name: "Thin", Type: "Movie", Width: 1920, Height: 1080, VideoBitrate: 750_000},
				},
			},
			2: {
				StartIndex: 2,
				Items: []jellyfin.CatalogItem{
					{ID: "fine", Name: "Fine", Type: "Movie", Width: 1920, Height: 1080, VideoBitrate: 8_000_000, AudioCodecs: []string{"aac"}},
				},
			},
		},
		counts: jellyfin.ItemCounts{MovieCount: 3},
		users: []jellyfin.User{
			{ID: "viewer-hidden", Name: "Hidden", IsHidden: true, EnableAllFolders: true},
			{ID: "viewer-admin", Name: "Admin", IsAdministrator: true, EnableAllFolders: true},
		},
	}

	service := &Service{
		Store:    storeFake,
		Source:   source,
		Now:      func() time.Time { return now },
		PageSize: 2,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	result, err := service.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Items != 3 || result.Findings != 2 {
		t.Fatalf("result = %#v", result)
	}
	if result.ServerCounts.MovieCount != 3 {
		t.Fatalf("server counts = %#v", result.ServerCounts)
	}
	if len(source.calls) != 2 {
		t.Fatalf("source calls = %d, want 2", len(source.calls))
	}
	if source.calls[0].StartIndex != 0 || source.calls[1].StartIndex != 2 {
		t.Fatalf("start indexes = %d, %d", source.calls[0].StartIndex, source.calls[1].StartIndex)
	}
	if source.calls[0].Limit != 2 {
		t.Fatalf("page limit = %d, want 2", source.calls[0].Limit)
	}
	// Every page is scoped to one user: Jellyfin 12 answers an unscoped
	// /Items with a partial library.
	for i, call := range source.calls {
		if call.UserID != "viewer-admin" {
			t.Fatalf("call %d user = %q, want the admin with all folders", i, call.UserID)
		}
	}

	if len(storeFake.upserted) != 3 {
		t.Fatalf("upserted = %d", len(storeFake.upserted))
	}
	first := storeFake.upserted[0]
	if first.ID != "dvd" || first.DateCreated != created.Format(time.RFC3339) {
		t.Fatalf("first item = %#v", first)
	}
	if !storeFake.seenAt.Equal(now) {
		t.Fatalf("seen at = %v, want %v", storeFake.seenAt, now)
	}

	if storeFake.ruleVersion != quality.RulesVersion {
		t.Fatalf("rule version = %q", storeFake.ruleVersion)
	}
	if !storeFake.findingsAt.Equal(now) {
		t.Fatalf("findings at = %v", storeFake.findingsAt)
	}
	if len(storeFake.findings) != 2 {
		t.Fatalf("findings = %#v", storeFake.findings)
	}
	// Sorted by score: the high-confidence SD finding first.
	if storeFake.findings[0].RuleID != quality.RuleSDWidth || storeFake.findings[1].RuleID != quality.RuleLowBitrate {
		t.Fatalf("findings order = %#v", storeFake.findings)
	}

	if got := storeFake.settings[SettingCatalogSyncedAt]; got != now.Format(time.RFC3339) {
		t.Fatalf("sync stamp = %q", got)
	}
}

func TestSyncFailureLeavesPreviousStamp(t *testing.T) {
	storeFake := newFakeCatalogStore()
	storeFake.settings[SettingCatalogSyncedAt] = "2026-12-01T00:00:00Z"
	source := &fakeSource{err: errors.New("jellyfin down")}

	service := &Service{
		Store:  storeFake,
		Source: source,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if _, err := service.Sync(context.Background()); err == nil {
		t.Fatal("Sync succeeded with a failing source")
	}
	if got := storeFake.settings[SettingCatalogSyncedAt]; got != "2026-12-01T00:00:00Z" {
		t.Fatalf("sync stamp changed to %q", got)
	}
	if storeFake.ruleVersion != "" || len(storeFake.findings) != 0 {
		t.Fatal("quality findings were replaced after a failed sync")
	}
}

func TestSyncRequiresDependencies(t *testing.T) {
	if _, err := (&Service{}).Sync(context.Background()); err == nil {
		t.Fatal("Sync succeeded without store and source")
	}
}

func TestJobs(t *testing.T) {
	storeFake := newFakeCatalogStore()
	source := &fakeSource{users: []jellyfin.User{{ID: "admin"}}}
	service := &Service{Store: storeFake, Source: source, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}

	jobList := service.Jobs()
	if len(jobList) != 1 {
		t.Fatalf("jobs = %d", len(jobList))
	}
	job := jobList[0]
	if job.Type != jobs.TypeCatalogSync || job.Interval != SyncInterval || job.Timeout != syncTimeout {
		t.Fatalf("job = %#v", job)
	}

	overdue, err := job.Overdue(context.Background())
	if err != nil || !overdue {
		t.Fatalf("overdue = (%v, %v), want true", overdue, err)
	}

	storeFake.settings[SettingCatalogSyncedAt] = "2026-12-01T00:00:00Z"
	overdue, err = job.Overdue(context.Background())
	if err != nil || overdue {
		t.Fatalf("overdue after sync = (%v, %v), want false", overdue, err)
	}

	if err := job.Run(context.Background()); err != nil {
		t.Fatalf("job Run: %v", err)
	}
	if _, ok := storeFake.settings[SettingCatalogSyncedAt]; !ok {
		t.Fatal("job Run did not stamp the sync")
	}
}

func TestNeverSyncedReadsStamp(t *testing.T) {
	storeFake := newFakeCatalogStore()
	storeFake.settings[SettingCatalogSyncedAt] = ""
	service := &Service{Store: storeFake}
	if never, err := service.neverSynced(context.Background()); err != nil || !never {
		t.Fatalf("empty stamp = (%v, %v), want true", never, err)
	}

	storeFake.settings[SettingCatalogSyncedAt] = "2026-12-01T00:00:00Z"
	if never, err := service.neverSynced(context.Background()); err != nil || never {
		t.Fatalf("set stamp = (%v, %v), want false", never, err)
	}

	storeFake.getErr = errors.New("database on fire")
	if _, err := service.neverSynced(context.Background()); err == nil {
		t.Fatal("neverSynced swallowed a read error")
	}
}

func TestCatalogViewerPrefersAnUnfilteredAdministrator(t *testing.T) {
	cases := []struct {
		name  string
		users []jellyfin.User
		want  string
	}{
		{
			name:  "none",
			users: nil,
			want:  "",
		},
		{
			name: "admin with every folder wins over a wider non-admin",
			users: []jellyfin.User{
				{ID: "every-folder", EnableAllFolders: true},
				{ID: "admin", IsAdministrator: true, EnableAllFolders: true},
			},
			want: "admin",
		},
		{
			name: "non-admin with every folder before a restricted admin",
			users: []jellyfin.User{
				{ID: "restricted-admin", IsAdministrator: true},
				{ID: "every-folder", EnableAllFolders: true},
			},
			want: "every-folder",
		},
		{
			name: "restricted admin before a plain user",
			users: []jellyfin.User{
				{ID: "plain"},
				{ID: "restricted-admin", IsAdministrator: true},
			},
			want: "restricted-admin",
		},
		{
			name: "any enabled user before giving up",
			users: []jellyfin.User{
				{ID: "plain"},
			},
			want: "plain",
		},
		{
			name: "disabled users never list the library",
			users: []jellyfin.User{
				{ID: "disabled", IsDisabled: true, EnableAllFolders: true},
			},
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := catalogViewer(tc.users); got != tc.want {
				t.Fatalf("catalogViewer = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSyncWithoutAViewerKeepsThePreviousSync(t *testing.T) {
	storeFake := newFakeCatalogStore()
	source := &fakeSource{
		usersErr: errors.New("forbidden"),
		pages:    map[int]jellyfin.CatalogPage{0: {Items: []jellyfin.CatalogItem{{ID: "a", Name: "A", Type: "Movie"}}}},
	}
	service := &Service{
		Store:    storeFake,
		Source:   source,
		PageSize: 2,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if _, err := service.Sync(context.Background()); err == nil {
		t.Fatal("Sync claimed a partial listing was complete")
	}
	if stamp, err := storeFake.GetSetting(context.Background(), SettingCatalogSyncedAt); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("sync stamp = %q, %v, want none", stamp, err)
	}
	if len(source.calls) != 1 || source.calls[0].UserID != "" {
		t.Fatalf("calls = %#v, want one unscoped call", source.calls)
	}
}
