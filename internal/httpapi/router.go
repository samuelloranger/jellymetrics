// Package httpapi binds the JellyMetrics service layer to HTTP.
//
// The foundation owns health, setup, and settings routes. Feature lanes add
// their handlers against docs/api-contract.md; every API response is no-store,
// Host-validated, and Origin-checked on state-changing methods.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/samuelloranger/jellymetrics/internal/app"
)

// SetupService is the subset of app.SetupService the setup routes need.
type SetupService interface {
	Status(ctx context.Context) (app.SetupStatus, error)
	Submit(ctx context.Context, input app.SetupInput) (app.SetupResult, error)
}

// SettingsService is the subset of app used by the settings route.
type SettingsService interface {
	Settings(ctx context.Context) (app.SettingsView, error)
}

// Deps are the handler dependencies. Zero values are safe: a nil logger falls
// back to slog.Default and a nil readiness function reports ready.
type Deps struct {
	Setup        SetupService
	Settings     SettingsService
	Reports      ReportsService
	Sync         SyncService
	Images       ImageFetcher
	Ready        func(ctx context.Context) (checks map[string]string, ok bool)
	Logger       *slog.Logger
	AllowedHosts []string
	// Static serves the embedded frontend for every non-API path. Nil keeps the
	// plain 404 used by tests that only exercise the API.
	Static http.Handler
}

// New builds the routing table and middleware chain.
func New(deps Deps) http.Handler {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.Ready == nil {
		deps.Ready = func(context.Context) (map[string]string, bool) {
			return map[string]string{}, true
		}
	}
	h := &handlers{deps: deps, imageCache: newImageCache(imageCacheEntries)}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("GET /readyz", h.readyz)
	mux.HandleFunc("GET /api/v1/setup/status", h.setupStatus)
	mux.HandleFunc("POST /api/v1/setup", h.submitSetup)
	mux.HandleFunc("GET /api/v1/settings", h.settings)
	mux.HandleFunc("GET /api/v1/overview", h.overview)
	mux.HandleFunc("GET /api/v1/activity", h.activity)
	mux.HandleFunc("GET /api/v1/podium", h.podium)
	mux.HandleFunc("GET /api/v1/peak-hours", h.peakHours)
	mux.HandleFunc("GET /api/v1/genres", h.genres)
	mux.HandleFunc("GET /api/v1/playback", h.playback)
	mux.HandleFunc("GET /api/v1/top-titles", h.topTitles)
	mux.HandleFunc("GET /api/v1/live", h.live)
	mux.HandleFunc("GET /api/v1/users/{user_id}", h.userDetail)
	mux.HandleFunc("GET /api/v1/catalog", h.catalog)
	mux.HandleFunc("GET /api/v1/quality", h.quality)
	mux.HandleFunc("POST /api/v1/quality/exclusions", h.excludeQuality)
	mux.HandleFunc("DELETE /api/v1/quality/exclusions/{kind}/{target_id}", h.restoreQualityExclusion)
	mux.HandleFunc("GET /api/v1/history/status", h.historyStatus)
	mux.HandleFunc("GET /api/v1/sync/status", h.syncStatus)
	mux.HandleFunc("POST /api/v1/sync", h.runSync)
	mux.HandleFunc("GET /api/v1/images/item/{id}/primary", h.itemImage)
	mux.HandleFunc("GET /api/v1/images/user/{id}/primary", h.userImage)

	// Method catch-alls keep wrong-method responses in the contract's JSON
	// error shape instead of net/http's plain-text 405.
	mux.HandleFunc("/api/v1/setup/status", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/setup", h.methodNotAllowed(http.MethodPost))
	mux.HandleFunc("/api/v1/settings", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/overview", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/activity", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/podium", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/peak-hours", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/genres", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/playback", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/top-titles", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/live", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/users/{user_id}", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/catalog", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/quality", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/quality/exclusions", h.methodNotAllowed(http.MethodPost))
	mux.HandleFunc("/api/v1/quality/exclusions/{kind}/{target_id}", h.methodNotAllowed(http.MethodDelete))
	mux.HandleFunc("/api/v1/history/status", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/sync/status", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/sync", h.methodNotAllowed(http.MethodPost))
	mux.HandleFunc("/api/v1/images/item/{id}/primary", h.methodNotAllowed(http.MethodGet))
	mux.HandleFunc("/api/v1/images/user/{id}/primary", h.methodNotAllowed(http.MethodGet))

	mux.HandleFunc("/", h.notFound)

	return chain(mux,
		logRequests(deps.Logger),
		recoverPanics(deps.Logger),
		securityHeaders(),
		validateHost(deps.AllowedHosts),
		checkOrigin(deps.AllowedHosts),
	)
}

// handlers holds the dependencies for the route methods.
type handlers struct {
	deps       Deps
	imageCache *imageCache
}

func (h *handlers) methodNotAllowed(allow string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", allow)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed",
			"Method not allowed for this route.", nil)
	}
}

func (h *handlers) notFound(w http.ResponseWriter, r *http.Request) {
	if isAPIPath(r.URL.Path) {
		writeError(w, http.StatusNotFound, "not_found", "No such endpoint.", nil)
		return
	}
	if h.deps.Static != nil {
		h.deps.Static.ServeHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}
