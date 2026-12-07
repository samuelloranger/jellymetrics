package httpapi

import (
	"net/http"

	"github.com/samuelloranger/jellymetrics/internal/analytics"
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
	view, err := h.deps.Reports.Genres(r.Context(), r.URL.Query().Get("range"))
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
	view, err := h.deps.Reports.Playback(r.Context(), r.URL.Query().Get("range"))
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
	view, err := h.deps.Reports.UserDetail(r.Context(), r.PathValue("user_id"), r.URL.Query().Get("range"))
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
