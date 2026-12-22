package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
	"github.com/samuelloranger/jellymetrics/internal/ports"
	"github.com/samuelloranger/jellymetrics/internal/quality"
)

// ReportsService is the range-scoped read surface the Wave 2 routes need.
type ReportsService interface {
	Overview(ctx context.Context, req analytics.RangeRequest) (analytics.Overview, error)
	Activity(ctx context.Context, query analytics.ActivityQuery) (analytics.ActivityPage, error)
	Podium(ctx context.Context, req analytics.RangeRequest) (analytics.Podium, error)
	PeakHours(ctx context.Context, req analytics.RangeRequest) (analytics.PeakHoursReport, error)
	Genres(ctx context.Context, req analytics.RangeRequest) (analytics.GenresReport, error)
	Playback(ctx context.Context, req analytics.RangeRequest) (analytics.PlaybackReport, error)
	TopTitles(ctx context.Context, req analytics.RangeRequest) (analytics.TopTitlesReport, error)
	UserDetail(ctx context.Context, userID string, req analytics.RangeRequest) (analytics.UserDetail, error)
	Live(ctx context.Context) (analytics.LiveReport, error)
	HistoryStatus(ctx context.Context) (analytics.HistoryStatus, error)
	Catalog(ctx context.Context) (analytics.CatalogView, error)
	Quality(ctx context.Context, cursor string) (analytics.QualityPage, error)
	ExcludeQualityItem(ctx context.Context, itemID string) (analytics.QualityExclusion, error)
	RemoveQualityExclusion(ctx context.Context, kind, targetID string) error
}

// SyncService starts and reads catalog sync through the shared job runner.
// Trigger is non-blocking: the handler answers "running" and the client polls
// /sync/status, so a library that takes minutes cannot outlive the server's
// write timeout.
type SyncService interface {
	Trigger(ctx context.Context, jobType string) (ports.JobRun, error)
	ListJobRuns(ctx context.Context, jobType string, limit int) ([]ports.JobRun, error)
}

// ImageFetcher fetches Jellyfin images server-side, keeping the API key out of
// the browser. jellyfin.Client satisfies it directly.
type ImageFetcher interface {
	ItemImage(ctx context.Context, itemID string, maxWidth int) (jellyfin.Image, error)
	UserImage(ctx context.Context, userID string) (jellyfin.Image, error)
}

// ErrNotConfigured means the dependency a route needs is not available (for
// example before setup completes).
var ErrNotConfigured = errors.New("httpapi: dependency not configured")

type coverageDTO struct {
	HistoryFrom     *string `json:"history_from,omitempty"`
	HistoryTo       *string `json:"history_to,omitempty"`
	HistoryStatus   string  `json:"history_status"`
	WatchTimeStatus string  `json:"watch_time_status"`
}

type freshnessDTO struct {
	CatalogSyncedAt       *string `json:"catalog_synced_at,omitempty"`
	ActivityPolledAt      *string `json:"activity_polled_at,omitempty"`
	HistoryImportStatus   string  `json:"history_import_status"`
	LiveTrackingStartedAt *string `json:"live_tracking_started_at,omitempty"`
}

type overviewMetricsDTO struct {
	Plays                int               `json:"plays"`
	ObservedWatchSeconds int64             `json:"observed_watch_seconds"`
	ActiveViewers        int               `json:"active_viewers"`
	Previous             *periodMetricsDTO `json:"previous"`
}

// periodMetricsDTO is the previous equal-length window's headline numbers.
type periodMetricsDTO struct {
	Plays                int    `json:"plays"`
	ObservedWatchSeconds *int64 `json:"observed_watch_seconds"`
	ActiveViewers        int    `json:"active_viewers"`
	From                 string `json:"from"`
	To                   string `json:"to"`
}

type podiumEntryDTO struct {
	UserID               string `json:"user_id"`
	UserName             string `json:"user_name"`
	Plays                int    `json:"plays"`
	ObservedWatchSeconds *int64 `json:"observed_watch_seconds"`
}

type activityEntryDTO struct {
	ID                      string  `json:"id"`
	Type                    string  `json:"type"`
	UserID                  string  `json:"user_id"`
	UserName                string  `json:"user_name"`
	ItemID                  string  `json:"item_id"`
	ItemName                string  `json:"item_name"`
	ItemType                string  `json:"item_type"`
	SeriesName              string  `json:"series_name"`
	SeriesID                string  `json:"series_id"`
	OccurredAt              string  `json:"occurred_at"`
	DurationSeconds         *int64  `json:"duration_seconds"`
	Source                  string  `json:"source"`
	Status                  string  `json:"status"`
	EndedAt                 *string `json:"ended_at"`
	RuntimeSeconds          *int64  `json:"runtime_seconds"`
	FurthestPositionSeconds *int64  `json:"furthest_position_seconds"`
}

type overviewResponse struct {
	Range          string             `json:"range"`
	GeneratedAt    string             `json:"generated_at"`
	Freshness      freshnessDTO       `json:"freshness"`
	Coverage       coverageDTO        `json:"coverage"`
	Metrics        overviewMetricsDTO `json:"metrics"`
	Podium         []podiumEntryDTO   `json:"podium"`
	RecentActivity []activityEntryDTO `json:"recent_activity"`
	Quality        qualityCountDTO    `json:"quality"`
}

type qualityCountDTO struct {
	OpenCount int `json:"open_count"`
}

type activityResponse struct {
	Items      []activityEntryDTO `json:"items"`
	NextCursor *string            `json:"next_cursor"`
	Coverage   coverageDTO        `json:"coverage"`
}

type podiumResponse struct {
	Range         string           `json:"range"`
	RankingMetric string           `json:"ranking_metric"`
	Entries       []podiumEntryDTO `json:"entries"`
	Coverage      coverageDTO      `json:"coverage"`
}

type peakCellDTO struct {
	Weekday int `json:"weekday"`
	Hour    int `json:"hour"`
	Count   int `json:"count"`
}

type peakHoursResponse struct {
	Range    string        `json:"range"`
	Timezone string        `json:"timezone"`
	Cells    []peakCellDTO `json:"cells"`
	Peak     *peakCellDTO  `json:"peak"`
	Coverage coverageDTO   `json:"coverage"`
}

type catalogTypeCountDTO struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

type catalogResolutionCountDTO struct {
	Resolution string `json:"resolution"`
	Count      int    `json:"count"`
}

type metadataCoverageDTO struct {
	ResolutionKnownPercent float64 `json:"resolution_known_percent"`
	BitrateKnownPercent    float64 `json:"bitrate_known_percent"`
}

type catalogResponse struct {
	TotalItems       int                         `json:"total_items"`
	ByType           []catalogTypeCountDTO       `json:"by_type"`
	ByResolution     []catalogResolutionCountDTO `json:"by_resolution"`
	MetadataCoverage metadataCoverageDTO         `json:"metadata_coverage"`
	LastSyncedAt     *string                     `json:"last_synced_at,omitempty"`
}

type qualityFindingDTO struct {
	ID         string        `json:"id"`
	ItemID     string        `json:"item_id"`
	ItemName   string        `json:"item_name"`
	ItemType   string        `json:"item_type"`
	SeriesName string        `json:"series_name"`
	SeriesID   string        `json:"series_id"`
	Reason     string        `json:"reason"`
	Confidence string        `json:"confidence"`
	Score      int           `json:"score"`
	Facts      quality.Facts `json:"facts"`
	PosterURL  *string       `json:"poster_url,omitempty"`
}

type qualityExclusionDTO struct {
	Kind     string `json:"kind"`
	TargetID string `json:"target_id"`
	Label    string `json:"label"`
}

type qualityResponse struct {
	Items      []qualityFindingDTO   `json:"items"`
	Exclusions []qualityExclusionDTO `json:"exclusions"`
	NextCursor *string               `json:"next_cursor"`
}

// maxQualityBodyBytes bounds the exclusion payload: one id, so a couple of
// hundred bytes. 4 KiB leaves room without accepting a library dump.
const maxQualityBodyBytes = 4 << 10

type excludeQualityRequest struct {
	ItemID string `json:"item_id"`
}

type historyGapDTO struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

type historyStatusResponse struct {
	Source            string          `json:"source"`
	Status            string          `json:"status"`
	ImportedCount     int64           `json:"imported_count"`
	OldestEntryAt     *string         `json:"oldest_entry_at,omitempty"`
	NewestEntryAt     *string         `json:"newest_entry_at,omitempty"`
	LastPolledAt      *string         `json:"last_polled_at,omitempty"`
	TrackingStartedAt *string         `json:"tracking_started_at,omitempty"`
	LastError         string          `json:"last_error,omitempty"`
	Gaps              []historyGapDTO `json:"gaps"`
}

func (h *handlers) overview(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "overview")
		return
	}
	view, err := h.deps.Reports.Overview(r.Context(), rangeRequestFrom(r))
	if err != nil {
		h.writeReportsError(w, "overview", err)
		return
	}
	writeJSON(w, http.StatusOK, overviewResponse{
		Range:       view.Range,
		GeneratedAt: formatTimestamp(view.GeneratedAt),
		Freshness:   freshnessToDTO(view.Freshness),
		Coverage:    coverageToDTO(view.Coverage),
		Metrics: overviewMetricsDTO{
			Plays:                view.Plays,
			ObservedWatchSeconds: view.ObservedWatchSeconds,
			ActiveViewers:        view.ActiveViewers,
			Previous:             periodMetricsToDTO(view.Previous),
		},
		Podium:         podiumEntriesToDTO(view.Podium),
		RecentActivity: activityRowsToDTO(view.RecentActivity),
		Quality:        qualityCountDTO{OpenCount: view.QualityOpenCount},
	})
}

func (h *handlers) activity(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "activity")
		return
	}
	query := analytics.ActivityQuery{Cursor: r.URL.Query().Get("cursor")}
	var err error
	if raw := r.URL.Query().Get("from"); raw != "" {
		query.From, err = time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_parameter",
				"The from parameter must be an RFC3339 timestamp.", map[string]string{"from": "invalid timestamp"})
			return
		}
	}
	if raw := r.URL.Query().Get("to"); raw != "" {
		query.To, err = time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_parameter",
				"The to parameter must be an RFC3339 timestamp.", map[string]string{"to": "invalid timestamp"})
			return
		}
	}
	page, err := h.deps.Reports.Activity(r.Context(), query)
	if err != nil {
		h.writeReportsError(w, "activity", err)
		return
	}
	writeJSON(w, http.StatusOK, activityResponse{
		Items:      activityRowsToDTO(page.Items),
		NextCursor: stringPtr(page.NextCursor),
		Coverage:   coverageToDTO(page.Coverage),
	})
}

func (h *handlers) podium(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "podium")
		return
	}
	view, err := h.deps.Reports.Podium(r.Context(), rangeRequestFrom(r))
	if err != nil {
		h.writeReportsError(w, "podium", err)
		return
	}
	metric := "watch_time"
	if view.Coverage.WatchTimeStatus == analytics.WatchNotTracked {
		metric = "plays"
	}
	writeJSON(w, http.StatusOK, podiumResponse{
		Range:         view.Range,
		RankingMetric: metric,
		Entries:       podiumEntriesToDTO(view.Entries),
		Coverage:      coverageToDTO(view.Coverage),
	})
}

func (h *handlers) peakHours(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "peak_hours")
		return
	}
	view, err := h.deps.Reports.PeakHours(r.Context(), rangeRequestFrom(r))
	if err != nil {
		h.writeReportsError(w, "peak_hours", err)
		return
	}
	cells := make([]peakCellDTO, 0, len(view.Cells))
	for _, cell := range view.Cells {
		cells = append(cells, peakCellDTO{Weekday: cell.Weekday, Hour: cell.Hour, Count: cell.Count})
	}
	var peak *peakCellDTO
	if view.Peak != nil {
		peak = &peakCellDTO{Weekday: view.Peak.Weekday, Hour: view.Peak.Hour, Count: view.Peak.Count}
	}
	writeJSON(w, http.StatusOK, peakHoursResponse{
		Range:    view.Range,
		Timezone: view.Timezone,
		Cells:    cells,
		Peak:     peak,
		Coverage: coverageToDTO(view.Coverage),
	})
}

func (h *handlers) catalog(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "catalog")
		return
	}
	view, err := h.deps.Reports.Catalog(r.Context())
	if err != nil {
		h.writeReportsError(w, "catalog", err)
		return
	}
	byType := make([]catalogTypeCountDTO, 0, len(view.ByType))
	for _, row := range view.ByType {
		byType = append(byType, catalogTypeCountDTO{Type: row.Type, Count: row.Count})
	}
	byResolution := make([]catalogResolutionCountDTO, 0, len(view.ByResolution))
	for _, row := range view.ByResolution {
		byResolution = append(byResolution, catalogResolutionCountDTO{Resolution: row.Resolution, Count: row.Count})
	}
	writeJSON(w, http.StatusOK, catalogResponse{
		TotalItems:   view.TotalItems,
		ByType:       byType,
		ByResolution: byResolution,
		MetadataCoverage: metadataCoverageDTO{
			ResolutionKnownPercent: view.ResolutionKnownPct,
			BitrateKnownPercent:    view.BitrateKnownPct,
		},
		LastSyncedAt: timestampPtr(view.LastSyncedAt),
	})
}

func (h *handlers) quality(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "quality")
		return
	}
	page, err := h.deps.Reports.Quality(r.Context(), r.URL.Query().Get("cursor"))
	if err != nil {
		h.writeReportsError(w, "quality", err)
		return
	}
	exclusions := make([]qualityExclusionDTO, 0, len(page.Exclusions))
	for _, exclusion := range page.Exclusions {
		exclusions = append(exclusions, qualityExclusionDTO{
			Kind:     exclusion.Kind,
			TargetID: exclusion.TargetID,
			Label:    exclusion.Label,
		})
	}
	items := make([]qualityFindingDTO, 0, len(page.Items))
	for _, finding := range page.Items {
		items = append(items, qualityFindingDTO{
			ID:         finding.ID,
			ItemID:     finding.ItemID,
			ItemName:   fallback(finding.ItemName, "Unknown item"),
			ItemType:   fallback(finding.ItemType, "Unknown"),
			SeriesName: finding.SeriesName,
			SeriesID:   finding.SeriesID,
			Reason:     finding.Reason,
			Confidence: finding.Confidence,
			Score:      finding.Score,
			Facts:      finding.Facts,
			PosterURL:  posterURL(finding.ItemID),
		})
	}
	writeJSON(w, http.StatusOK, qualityResponse{
		Items:      items,
		Exclusions: exclusions,
		NextCursor: stringPtr(page.NextCursor),
	})
}

// excludeQuality hides one title from the review shortlist. Picking an episode
// ignores its show, which is what the household means by "stop reviewing this";
// the response says which exclusion was actually stored.
func (h *handlers) excludeQuality(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "exclude_quality")
		return
	}
	var request excludeQualityRequest
	if err := decodeJSONBody(w, r, &request, maxQualityBodyBytes); err != nil {
		code := "invalid_json"
		message := "The request body must be a single JSON object."
		if errors.Is(err, errUnsupportedMediaType) {
			code = "unsupported_media_type"
			message = "The request body must use Content-Type: application/json."
		}
		writeError(w, http.StatusBadRequest, code, message, nil)
		return
	}
	itemID := strings.TrimSpace(request.ItemID)
	if itemID == "" {
		writeError(w, http.StatusBadRequest, "invalid_item_id",
			"The item_id field is required.", map[string]string{"item_id": "required"})
		return
	}
	exclusion, err := h.deps.Reports.ExcludeQualityItem(r.Context(), itemID)
	if err != nil {
		h.writeReportsError(w, "exclude_quality", err)
		return
	}
	writeJSON(w, http.StatusCreated, qualityExclusionDTO{
		Kind:     exclusion.Kind,
		TargetID: exclusion.TargetID,
		Label:    exclusion.Label,
	})
}

// restoreQualityExclusion puts an ignored title back on the shortlist. It is
// idempotent: restoring something already restored still answers 204.
func (h *handlers) restoreQualityExclusion(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "restore_quality_exclusion")
		return
	}
	kind := r.PathValue("kind")
	targetID := r.PathValue("target_id")
	if err := h.deps.Reports.RemoveQualityExclusion(r.Context(), kind, targetID); err != nil {
		h.writeReportsError(w, "restore_quality_exclusion", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) historyStatus(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "history_status")
		return
	}
	view, err := h.deps.Reports.HistoryStatus(r.Context())
	if err != nil {
		h.writeReportsError(w, "history_status", err)
		return
	}
	gaps := make([]historyGapDTO, 0, len(view.Gaps))
	for _, gap := range view.Gaps {
		gaps = append(gaps, historyGapDTO{
			From:   formatTimestamp(gap.FromAt),
			To:     formatTimestamp(gap.ToAt),
			Reason: gap.Reason,
		})
	}
	writeJSON(w, http.StatusOK, historyStatusResponse{
		Source:            view.Source,
		Status:            view.Status,
		ImportedCount:     view.ImportedCount,
		OldestEntryAt:     timestampPtr(view.OldestEntryAt),
		NewestEntryAt:     timestampPtr(view.NewestEntryAt),
		LastPolledAt:      timestampPtr(view.LastPolledAt),
		TrackingStartedAt: timestampPtr(view.TrackingStartedAt),
		LastError:         view.LastError,
		Gaps:              gaps,
	})
}

// rangeRequestFrom reads ?range= plus the optional ?from=&to= pair that
// overrides the preset with a custom window.
func rangeRequestFrom(r *http.Request) analytics.RangeRequest {
	query := r.URL.Query()
	return analytics.RangeRequest{
		Range: query.Get("range"),
		From:  query.Get("from"),
		To:    query.Get("to"),
	}
}

func periodMetricsToDTO(previous *analytics.PeriodMetrics) *periodMetricsDTO {
	if previous == nil {
		return nil
	}
	return &periodMetricsDTO{
		Plays:                previous.Plays,
		ObservedWatchSeconds: previous.ObservedWatchSeconds,
		ActiveViewers:        previous.ActiveViewers,
		From:                 formatTimestamp(previous.From),
		To:                   formatTimestamp(previous.To),
	}
}

// writeReportsError maps analytics sentinels to the contract's error shape.
func (h *handlers) writeReportsError(w http.ResponseWriter, operation string, err error) {
	switch {
	case errors.Is(err, analytics.ErrInvalidRange):
		writeError(w, http.StatusBadRequest, "invalid_range",
			"The range must be one of 7d, 30d, 90d, 12m, or all, or a valid from/to pair.", nil)
	case errors.Is(err, analytics.ErrInvalidCursor):
		writeError(w, http.StatusBadRequest, "invalid_cursor",
			"The cursor is not valid.", nil)
	case errors.Is(err, analytics.ErrInvalidWindow):
		writeError(w, http.StatusBadRequest, "invalid_window",
			"The time window is not valid.", nil)
	case errors.Is(err, analytics.ErrUserNotFound):
		writeError(w, http.StatusNotFound, "user_not_found",
			"The user was not found.", nil)
	case errors.Is(err, analytics.ErrInvalidExclusionKind):
		writeError(w, http.StatusBadRequest, "invalid_exclusion_kind",
			"The exclusion kind must be item or series.", nil)
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusNotFound, "item_not_found",
			"The item was not found in the catalog.", nil)
	default:
		h.deps.Logger.Error("read "+operation, "error", err.Error())
		writeError(w, http.StatusInternalServerError, "internal_error",
			"The data could not be read.", nil)
	}
}

func (h *handlers) writeNotConfigured(w http.ResponseWriter, operation string) {
	h.deps.Logger.Warn("route dependency not configured", "operation", operation)
	writeError(w, http.StatusServiceUnavailable, "not_configured",
		"This feature is not available yet.", nil)
}

func freshnessToDTO(view analytics.Freshness) freshnessDTO {
	return freshnessDTO{
		CatalogSyncedAt:       timestampPtr(view.CatalogSyncedAt),
		ActivityPolledAt:      timestampPtr(view.ActivityPolledAt),
		HistoryImportStatus:   view.HistoryImportStatus,
		LiveTrackingStartedAt: timestampPtr(view.LiveTrackingStartedAt),
	}
}

func coverageToDTO(view analytics.Coverage) coverageDTO {
	return coverageDTO{
		HistoryFrom:     timestampPtr(view.HistoryFrom),
		HistoryTo:       timestampPtr(view.HistoryTo),
		HistoryStatus:   view.HistoryStatus,
		WatchTimeStatus: view.WatchTimeStatus,
	}
}

func podiumEntriesToDTO(entries []analytics.PodiumEntry) []podiumEntryDTO {
	out := make([]podiumEntryDTO, 0, len(entries))
	for _, entry := range entries {
		out = append(out, podiumEntryDTO{
			UserID:               entry.UserID,
			UserName:             fallback(entry.UserName, "Unknown user"),
			Plays:                entry.Plays,
			ObservedWatchSeconds: entry.ObservedWatchSeconds,
		})
	}
	return out
}

func activityRowsToDTO(rows []analytics.ActivityRow) []activityEntryDTO {
	out := make([]activityEntryDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, activityEntryDTO{
			ID:                      row.ID,
			Type:                    row.Type,
			UserID:                  row.UserID,
			UserName:                fallback(row.UserName, "Unknown user"),
			ItemID:                  row.ItemID,
			ItemName:                fallback(row.ItemName, "Removed from library"),
			ItemType:                fallback(row.ItemType, "Unknown"),
			SeriesName:              row.SeriesName,
			SeriesID:                row.SeriesID,
			OccurredAt:              formatTimestamp(row.OccurredAt),
			DurationSeconds:         row.DurationSeconds,
			Source:                  row.Source,
			Status:                  fallback(row.Status, analytics.WatchUnknown),
			EndedAt:                 timestampPtr(row.EndedAt),
			RuntimeSeconds:          row.RuntimeSeconds,
			FurthestPositionSeconds: row.FurthestPositionSeconds,
		})
	}
	return out
}

func formatTimestamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func timestampPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	formatted := formatTimestamp(*t)
	return &formatted
}

func stringPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func fallback(value, replacement string) string {
	if value == "" {
		return replacement
	}
	return value
}

func posterURL(itemID string) *string {
	if itemID == "" {
		return nil
	}
	value := fmt.Sprintf("/api/v1/images/item/%s/primary?maxWidth=480", url.PathEscape(itemID))
	return &value
}
