package httpapi

import (
	"log/slog"
	"net/http"
	"time"
)

// settingsResponse mirrors SettingsResponse in docs/api-contract.md. It has no
// secret fields by construction.
type settingsResponse struct {
	JellyfinURL          string  `json:"jellyfin_url"`
	ServerVersion        string  `json:"server_version"`
	Timezone             string  `json:"timezone"`
	SetupComplete        bool    `json:"setup_complete"`
	ConnectionOK         bool    `json:"connection_ok"`
	LastConnectionTestAt *string `json:"last_connection_test_at,omitempty"`
}

func (h *handlers) settings(w http.ResponseWriter, r *http.Request) {
	view, err := h.deps.Settings.Settings(r.Context())
	if err != nil {
		h.deps.Logger.Error("read settings", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error",
			"Settings could not be read.", nil)
		return
	}
	response := settingsResponse{
		JellyfinURL:   view.JellyfinURL,
		ServerVersion: view.ServerVersion,
		Timezone:      view.Timezone,
		SetupComplete: view.SetupComplete,
		ConnectionOK:  view.ConnectionOK,
	}
	if view.LastConnectionTestAt != nil {
		formatted := view.LastConnectionTestAt.UTC().Format(time.RFC3339)
		response.LastConnectionTestAt = &formatted
	}
	writeJSON(w, http.StatusOK, response)
}
