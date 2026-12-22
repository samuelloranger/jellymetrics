// Package catalog syncs the Jellyfin library into media_items and recomputes
// the read-only quality shortlist.
//
// It mirrors internal/ingest: one Service exposes the work, the jobs to
// register, and a manual run through the shared job runner. Quality findings are
// derived, never written back to Sonarr/Radarr or the filesystem.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/jobs"
	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/quality"
	"github.com/samuelloranger/jellymetrics/internal/store"
)

const (
	// SyncInterval refreshes the catalog daily.
	//
	// shortcut: the runner is interval-based, so this runs 24h after the last
	// run instead of at a fixed 03:30 local time. Upgrade jobs.Job with a
	// wall-clock schedule if exact local timing ever matters.
	SyncInterval = 24 * time.Hour

	// DefaultPageSize matches the ingestion default: 200 items per request.
	DefaultPageSize = 200

	// maxPages bounds one sync so a misbehaving server cannot spin the job.
	maxPages = 10_000

	// syncTimeout bounds one sync run; a wedged connection stops holding the job.
	syncTimeout = 15 * time.Minute

	// SettingCatalogSyncedAt is the persisted completeness stamp the catalog
	// page and overview freshness read.
	SettingCatalogSyncedAt = "catalog_synced_at"
)

// Store is the persistence surface catalog sync needs.
type Store interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	UpsertCatalogItems(ctx context.Context, items []store.CatalogItem, seenAt time.Time) (int, error)
	MediaFacts(ctx context.Context, seenSince time.Time) ([]quality.Media, error)
	ReplaceQualityFindings(ctx context.Context, findings []quality.Finding, ruleVersion string, updatedAt time.Time) error
}

// Source is the Jellyfin catalog endpoints.
type Source interface {
	Items(ctx context.Context, q jellyfin.CatalogQuery) (jellyfin.CatalogPage, error)
	ItemsCounts(ctx context.Context) (jellyfin.ItemCounts, error)
	Users(ctx context.Context) ([]jellyfin.User, error)
}

// Service owns catalog sync.
type Service struct {
	Store  Store
	Source Source
	// Now is injectable for tests; time.Now when nil.
	Now func() time.Time
	// PageSize overrides DefaultPageSize when positive.
	PageSize int
	// Logger is optional; slog.Default() when nil.
	Logger *slog.Logger
}

// New builds a Service around a concrete store and Jellyfin client.
func New(store Store, source Source) *Service {
	return &Service{Store: store, Source: source}
}

// Result reports what one sync did.
type Result struct {
	Items        int
	Findings     int
	ServerCounts jellyfin.ItemCounts
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *Service) pageSize() int {
	if s.PageSize > 0 {
		return s.PageSize
	}
	return DefaultPageSize
}

// Sync walks the whole catalog, replaces media rows, recomputes quality findings
// and only then stamps the sync time. A failed quality pass leaves the previous
// stamp in place, so the UI never claims a completed sync it did not get.
func (s *Service) Sync(ctx context.Context) (Result, error) {
	if s.Store == nil || s.Source == nil {
		return Result{}, errors.New("catalog: store and source are required")
	}
	now := s.now()
	pageSize := s.pageSize()
	res := Result{}

	// Scope the listing to one user's view. Jellyfin 12 returns a partial
	// library for an unscoped GET /Items, which silently drops movies and
	// shows from the catalog, so their plays would read "Unknown item".
	viewer := ""
	if users, err := s.Source.Users(ctx); err != nil {
		s.logger().Warn("catalog: list users failed, listing without a viewer", "error", err)
	} else {
		viewer = catalogViewer(users)
		if viewer == "" {
			s.logger().Warn("catalog: no user to scope the listing, catalog may be partial")
		}
	}

	startIndex := 0
	for page := 0; page < maxPages; page++ {
		pg, err := s.Source.Items(ctx, jellyfin.CatalogQuery{
			StartIndex:       startIndex,
			Limit:            pageSize,
			IncludeItemTypes: "Movie,Episode,Series",
			UserID:           viewer,
		})
		if err != nil {
			return res, fmt.Errorf("catalog: fetch page %d: %w", page, err)
		}
		items := make([]store.CatalogItem, 0, len(pg.Items))
		for _, item := range pg.Items {
			items = append(items, catalogItem(item))
		}
		written, err := s.Store.UpsertCatalogItems(ctx, items, now)
		if err != nil {
			return res, fmt.Errorf("catalog: persist page %d: %w", page, err)
		}
		res.Items += written
		if len(pg.Items) < pageSize {
			break
		}
		startIndex += len(pg.Items)
		if pg.TotalRecordCount > 0 && startIndex >= pg.TotalRecordCount {
			break
		}
		if page == maxPages-1 {
			return res, fmt.Errorf("catalog: did not reach the end of the library within %d pages", maxPages)
		}
	}

	// Counts are a cheap integrity check; a mismatch is logged, not fatal.
	serverTotal := 0
	counts, err := s.Source.ItemsCounts(ctx)
	if err != nil {
		s.logger().Warn("catalog: item counts failed", "error", err)
	} else {
		res.ServerCounts = counts
		serverTotal = counts.MovieCount + counts.EpisodeCount + counts.SeriesCount
		if serverTotal > 0 && res.Items < serverTotal {
			s.logger().Warn("catalog: sync read fewer items than the server reports",
				"synced", res.Items, "server", serverTotal)
		}
	}

	// Counts and findings treat items this sync did not see as gone. A listing
	// known to be partial must not make that claim: keep the previous stamp and
	// findings. The names it did bring back are already saved.
	if viewer == "" || (res.Items == 0 && serverTotal > 0) {
		return res, errors.New("catalog: the listing was partial, keeping the previous sync")
	}

	facts, err := s.Store.MediaFacts(ctx, now)
	if err != nil {
		return res, fmt.Errorf("catalog: load quality facts: %w", err)
	}
	findings := make([]quality.Finding, 0, len(facts))
	for _, fact := range facts {
		findings = append(findings, quality.Evaluate(fact)...)
	}
	quality.Sort(findings)
	if err := s.Store.ReplaceQualityFindings(ctx, findings, quality.RulesVersion, now); err != nil {
		return res, fmt.Errorf("catalog: replace quality findings: %w", err)
	}
	res.Findings = len(findings)

	if err := s.Store.SetSetting(ctx, SettingCatalogSyncedAt, now.Format(time.RFC3339)); err != nil {
		return res, fmt.Errorf("catalog: save sync time: %w", err)
	}
	s.logger().Debug("catalog: synced", "items", res.Items, "findings", res.Findings)
	return res, nil
}

// catalogViewer picks the user whose library view is the least filtered: an
// administrator who sees every folder, then any user who sees every folder,
// then an administrator, then any enabled user. An empty result means the sync
// has to list without a viewer and may come back partial.
func catalogViewer(users []jellyfin.User) string {
	candidates := make([]jellyfin.User, 0, len(users))
	for _, user := range users {
		if user.ID != "" && !user.IsDisabled {
			candidates = append(candidates, user)
		}
	}
	for _, want := range []func(jellyfin.User) bool{
		func(u jellyfin.User) bool { return u.IsAdministrator && u.EnableAllFolders },
		func(u jellyfin.User) bool { return u.EnableAllFolders },
		func(u jellyfin.User) bool { return u.IsAdministrator },
	} {
		for _, user := range candidates {
			if want(user) {
				return user.ID
			}
		}
	}
	if len(candidates) > 0 {
		return candidates[0].ID
	}
	return ""
}

// Jobs returns the catalog schedule. A missing sync stamp makes the job overdue
// on boot, which is how a fresh install gets its first catalog.
func (s *Service) Jobs() []jobs.Job {
	return []jobs.Job{{
		Type:     jobs.TypeCatalogSync,
		Interval: SyncInterval,
		Timeout:  syncTimeout,
		Overdue:  s.neverSynced,
		Run: func(ctx context.Context) error {
			_, err := s.Sync(ctx)
			return err
		},
	}}
}

// RegisterJobs registers the catalog schedule on runner.
func (s *Service) RegisterJobs(runner *jobs.Runner) error {
	for _, job := range s.Jobs() {
		if err := runner.Register(job); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) neverSynced(ctx context.Context) (bool, error) {
	raw, err := s.Store.GetSetting(ctx, SettingCatalogSyncedAt)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return true, nil
		}
		return false, err
	}
	return raw == "", nil
}

func catalogItem(item jellyfin.CatalogItem) store.CatalogItem {
	out := store.CatalogItem{
		ID:            item.ID,
		Type:          item.Type,
		Name:          item.Name,
		SeriesID:      item.SeriesID,
		SeasonNumber:  item.SeasonNumber,
		EpisodeNumber: item.EpisodeNumber,
		RuntimeTicks:  item.RuntimeTicks,
		Container:     item.Container,
		VideoCodec:    item.VideoCodec,
		Width:         item.Width,
		Height:        item.Height,
		VideoBitrate:  item.VideoBitrate,
		AudioCodecs:   item.AudioCodecs,
		SizeBytes:     item.SizeBytes,
		Path:          item.Path,
		Genres:        item.Genres,
	}
	if item.DateCreated != nil {
		out.DateCreated = item.DateCreated.UTC().Format(time.RFC3339)
	}
	return out
}
