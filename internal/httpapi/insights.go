package httpapi

import (
	"net/http"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
	"github.com/samuelloranger/jellymetrics/internal/jellyfin"
)

type genreEntryDTO struct {
	Genre string `json:"genre"`
	Plays int    `json:"plays"`
}

type genresResponse struct {
	Range      string          `json:"range"`
	Genres     []genreEntryDTO `json:"genres"`
	TotalPlays int             `json:"total_plays"`
	Coverage   coverageDTO     `json:"coverage"`
}

type playbackMethodDTO struct {
	Method               string  `json:"method"`
	Sessions             int     `json:"sessions"`
	ObservedWatchSeconds int64   `json:"observed_watch_seconds"`
	SharePercent         float64 `json:"share_percent"`
}

type playbackDeviceDTO struct {
	DeviceName           string `json:"device_name"`
	ClientName           string `json:"client_name"`
	Sessions             int    `json:"sessions"`
	ObservedWatchSeconds int64  `json:"observed_watch_seconds"`
}

type playbackUserDTO struct {
	UserID               string `json:"user_id"`
	UserName             string `json:"user_name"`
	TranscodedSeconds    int64  `json:"transcoded_seconds"`
	ObservedWatchSeconds int64  `json:"observed_watch_seconds"`
}

type playbackResponse struct {
	Range    string              `json:"range"`
	Methods  []playbackMethodDTO `json:"methods"`
	Devices  []playbackDeviceDTO `json:"devices"`
	Users    []playbackUserDTO   `json:"users"`
	Coverage coverageDTO         `json:"coverage"`
}

type userRefDTO struct {
	UserID   string `json:"user_id"`
	UserName string `json:"user_name"`
}

type userMetricsDTO struct {
	Plays                int     `json:"plays"`
	ObservedWatchSeconds int64   `json:"observed_watch_seconds"`
	ActiveDays           int     `json:"active_days"`
	LastWatchedAt        *string `json:"last_watched_at,omitempty"`
}

type seriesPlayDTO struct {
	Name  string `json:"name"`
	Plays int    `json:"plays"`
}

type playMethodDTO struct {
	Method               string `json:"method"`
	Sessions             int    `json:"sessions"`
	ObservedWatchSeconds int64  `json:"observed_watch_seconds"`
}

type userDetailResponse struct {
	Range          string              `json:"range"`
	User           userRefDTO          `json:"user"`
	Metrics        userMetricsDTO      `json:"metrics"`
	Series         []seriesPlayDTO     `json:"series"`
	Genres         []genreEntryDTO     `json:"genres"`
	Devices        []playbackDeviceDTO `json:"devices"`
	PlayMethods    []playMethodDTO     `json:"play_methods"`
	PeakHour       *int                `json:"peak_hour"`
	RecentActivity []activityEntryDTO  `json:"recent_activity"`
	Coverage       coverageDTO         `json:"coverage"`
}

// genres serves GET /api/v1/genres.
func (h *handlers) genres(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "genres")
		return
	}
	view, err := h.deps.Reports.Genres(r.Context(), rangeRequestFrom(r))
	if err != nil {
		h.writeReportsError(w, "genres", err)
		return
	}
	writeJSON(w, http.StatusOK, genresResponse{
		Range:      view.Range,
		Genres:     genreEntriesToDTO(view.Genres),
		TotalPlays: view.TotalPlays,
		Coverage:   coverageToDTO(view.Coverage),
	})
}

// playback serves GET /api/v1/playback.
func (h *handlers) playback(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "playback")
		return
	}
	view, err := h.deps.Reports.Playback(r.Context(), rangeRequestFrom(r))
	if err != nil {
		h.writeReportsError(w, "playback", err)
		return
	}
	writeJSON(w, http.StatusOK, playbackResponse{
		Range:    view.Range,
		Methods:  playbackMethodsToDTO(view.Methods),
		Devices:  playbackDevicesToDTO(view.Devices),
		Users:    playbackUsersToDTO(view.Users),
		Coverage: coverageToDTO(view.Coverage),
	})
}

// userDetail serves GET /api/v1/users/{user_id}.
func (h *handlers) userDetail(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "user_detail")
		return
	}
	view, err := h.deps.Reports.UserDetail(r.Context(), r.PathValue("user_id"), rangeRequestFrom(r))
	if err != nil {
		h.writeReportsError(w, "user_detail", err)
		return
	}
	writeJSON(w, http.StatusOK, userDetailResponse{
		Range: view.Range,
		User: userRefDTO{
			UserID:   view.UserID,
			UserName: fallback(view.UserName, "Unknown user"),
		},
		Metrics: userMetricsDTO{
			Plays:                view.Plays,
			ObservedWatchSeconds: view.ObservedWatchSeconds,
			ActiveDays:           view.ActiveDays,
			LastWatchedAt:        timestampPtr(view.LastWatchedAt),
		},
		Series:         seriesPlaysToDTO(view.Series),
		Genres:         genreEntriesToDTO(view.Genres),
		Devices:        playbackDevicesToDTO(view.Devices),
		PlayMethods:    playMethodsToDTO(view.PlayMethods),
		PeakHour:       view.PeakHour,
		RecentActivity: activityRowsToDTO(view.RecentActivity),
		Coverage:       coverageToDTO(view.Coverage),
	})
}

type titleEntryDTO struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	SeriesID             string `json:"series_id"`
	ItemType             string `json:"item_type"`
	Plays                int    `json:"plays"`
	UniqueViewers        int    `json:"unique_viewers"`
	ObservedWatchSeconds *int64 `json:"observed_watch_seconds"`
}

type topTitlesResponse struct {
	Range      string          `json:"range"`
	Titles     []titleEntryDTO `json:"titles"`
	TotalPlays int             `json:"total_plays"`
	Coverage   coverageDTO     `json:"coverage"`
}

// topTitles serves GET /api/v1/top-titles.
func (h *handlers) topTitles(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "top_titles")
		return
	}
	view, err := h.deps.Reports.TopTitles(r.Context(), rangeRequestFrom(r))
	if err != nil {
		h.writeReportsError(w, "top_titles", err)
		return
	}
	titles := make([]titleEntryDTO, 0, len(view.Titles))
	for _, title := range view.Titles {
		titles = append(titles, titleEntryDTO{
			ID:                   title.ID,
			Name:                 fallback(title.Name, "Unknown item"),
			SeriesID:             title.SeriesID,
			ItemType:             fallback(title.ItemType, "Unknown"),
			Plays:                title.Plays,
			UniqueViewers:        title.UniqueViewers,
			ObservedWatchSeconds: title.ObservedWatchSeconds,
		})
	}
	writeJSON(w, http.StatusOK, topTitlesResponse{
		Range:      view.Range,
		Titles:     titles,
		TotalPlays: view.TotalPlays,
		Coverage:   coverageToDTO(view.Coverage),
	})
}

func genreEntriesToDTO(entries []analytics.GenrePlays) []genreEntryDTO {
	out := make([]genreEntryDTO, 0, len(entries))
	for _, entry := range entries {
		out = append(out, genreEntryDTO{Genre: entry.Genre, Plays: entry.Plays})
	}
	return out
}

func seriesPlaysToDTO(entries []analytics.SeriesPlays) []seriesPlayDTO {
	out := make([]seriesPlayDTO, 0, len(entries))
	for _, entry := range entries {
		out = append(out, seriesPlayDTO{Name: fallback(entry.Name, "Unknown item"), Plays: entry.Plays})
	}
	return out
}

func playbackMethodsToDTO(methods []analytics.PlaybackMethod) []playbackMethodDTO {
	out := make([]playbackMethodDTO, 0, len(methods))
	for _, method := range methods {
		out = append(out, playbackMethodDTO{
			Method:               method.Method,
			Sessions:             method.Sessions,
			ObservedWatchSeconds: method.ObservedWatchSeconds,
			SharePercent:         method.SharePercent,
		})
	}
	return out
}

func playMethodsToDTO(methods []analytics.PlaybackMethod) []playMethodDTO {
	out := make([]playMethodDTO, 0, len(methods))
	for _, method := range methods {
		out = append(out, playMethodDTO{
			Method:               method.Method,
			Sessions:             method.Sessions,
			ObservedWatchSeconds: method.ObservedWatchSeconds,
		})
	}
	return out
}

func playbackDevicesToDTO(devices []analytics.PlaybackDevice) []playbackDeviceDTO {
	out := make([]playbackDeviceDTO, 0, len(devices))
	for _, device := range devices {
		out = append(out, playbackDeviceDTO{
			DeviceName:           device.DeviceName,
			ClientName:           device.ClientName,
			Sessions:             device.Sessions,
			ObservedWatchSeconds: device.ObservedWatchSeconds,
		})
	}
	return out
}

func playbackUsersToDTO(users []analytics.PlaybackUser) []playbackUserDTO {
	out := make([]playbackUserDTO, 0, len(users))
	for _, user := range users {
		out = append(out, playbackUserDTO{
			UserID:               user.UserID,
			UserName:             fallback(user.UserName, "Unknown user"),
			TranscodedSeconds:    user.TranscodedSeconds,
			ObservedWatchSeconds: user.ObservedWatchSeconds,
		})
	}
	return out
}

type liveSessionDTO struct {
	SessionKey      string `json:"session_key"`
	UserID          string `json:"user_id"`
	UserName        string `json:"user_name"`
	ItemID          string `json:"item_id"`
	ItemName        string `json:"item_name"`
	ItemType        string `json:"item_type"`
	SeriesID        string `json:"series_id"`
	SeriesName      string `json:"series_name"`
	SeasonNumber    *int   `json:"season_number"`
	EpisodeNumber   *int   `json:"episode_number"`
	PositionSeconds int64  `json:"position_seconds"`
	RuntimeSeconds  *int64 `json:"runtime_seconds"`
	PlayMethod      string `json:"play_method"`
	DeviceName      string `json:"device_name"`
	ClientName      string `json:"client_name"`
	Paused          bool   `json:"paused"`
	StartedAt       string `json:"started_at"`
	LastSeenAt      string `json:"last_seen_at"`
	ObservedSeconds int64  `json:"observed_seconds"`
}

type liveResponse struct {
	Sessions    []liveSessionDTO `json:"sessions"`
	GeneratedAt string           `json:"generated_at"`
}

// live serves GET /api/v1/live: the sessions the sampler still sees.
func (h *handlers) live(w http.ResponseWriter, r *http.Request) {
	if h.deps.Reports == nil {
		h.writeNotConfigured(w, "live")
		return
	}
	view, err := h.deps.Reports.Live(r.Context())
	if err != nil {
		h.writeReportsError(w, "live", err)
		return
	}
	sessions := make([]liveSessionDTO, 0, len(view.Sessions))
	for _, session := range view.Sessions {
		dto := liveSessionDTO{
			SessionKey:      session.SessionKey,
			UserID:          session.UserID,
			UserName:        fallback(session.UserName, "Unknown user"),
			ItemID:          session.ItemID,
			ItemName:        fallback(session.ItemName, "Unknown item"),
			ItemType:        fallback(session.ItemType, "Unknown"),
			SeriesID:        session.SeriesID,
			SeriesName:      session.SeriesName,
			SeasonNumber:    session.SeasonNumber,
			EpisodeNumber:   session.EpisodeNumber,
			PositionSeconds: jellyfin.TicksToSeconds(session.PositionTicks),
			PlayMethod:      session.PlayMethod,
			DeviceName:      session.DeviceName,
			ClientName:      session.ClientName,
			Paused:          session.Paused,
			StartedAt:       formatTimestamp(session.StartedAt),
			LastSeenAt:      formatTimestamp(session.LastSampleAt),
			ObservedSeconds: session.ObservedSeconds,
		}
		if session.RuntimeTicks > 0 {
			runtime := jellyfin.TicksToSeconds(session.RuntimeTicks)
			dto.RuntimeSeconds = &runtime
		}
		sessions = append(sessions, dto)
	}
	writeJSON(w, http.StatusOK, liveResponse{
		Sessions:    sessions,
		GeneratedAt: formatTimestamp(view.GeneratedAt),
	})
}
