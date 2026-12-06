package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/app"
)

// setupRequest mirrors SetupRequest in docs/api-contract.md.
type setupRequest struct {
	BootstrapCode string `json:"bootstrap_code"`
	JellyfinURL   string `json:"jellyfin_url"`
	APIKey        string `json:"api_key"`
	Timezone      string `json:"timezone"`
}

// setupResponse mirrors SetupResponse in docs/api-contract.md.
type setupResponse struct {
	OK            bool   `json:"ok"`
	SetupRequired bool   `json:"setup_required"`
	ImportStarted bool   `json:"import_started"`
	ServerVersion string `json:"server_version"`
}

// setupStatusResponse mirrors SetupStatus in docs/api-contract.md.
type setupStatusResponse struct {
	SetupRequired     bool    `json:"setup_required"`
	SetupComplete     bool    `json:"setup_complete"`
	ServerVersion     string  `json:"server_version,omitempty"`
	TrackingStartedAt *string `json:"tracking_started_at,omitempty"`
}

func (h *handlers) setupStatus(w http.ResponseWriter, r *http.Request) {
	status, err := h.deps.Setup.Status(r.Context())
	if err != nil {
		h.deps.Logger.Error("read setup status", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error",
			"Setup status could not be read.", nil)
		return
	}
	response := setupStatusResponse{
		SetupRequired: status.SetupRequired,
		SetupComplete: status.SetupComplete,
		ServerVersion: status.ServerVersion,
	}
	if status.TrackingStartedAt != nil {
		formatted := status.TrackingStartedAt.UTC().Format(time.RFC3339)
		response.TrackingStartedAt = &formatted
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *handlers) submitSetup(w http.ResponseWriter, r *http.Request) {
	var request setupRequest
	if err := decodeJSONBody(w, r, &request, maxSetupBodyBytes); err != nil {
		code := "invalid_json"
		message := "The request body must be a single JSON object."
		if errors.Is(err, errUnsupportedMediaType) {
			code = "unsupported_media_type"
			message = "The request body must use Content-Type: application/json."
		}
		writeError(w, http.StatusBadRequest, code, message, nil)
		return
	}

	result, err := h.deps.Setup.Submit(r.Context(), app.SetupInput{
		BootstrapCode: request.BootstrapCode,
		JellyfinURL:   request.JellyfinURL,
		APIKey:        request.APIKey,
		Timezone:      request.Timezone,
	})
	if err != nil {
		h.writeSetupError(w, request, err)
		return
	}

	writeJSON(w, http.StatusOK, setupResponse{
		OK:            true,
		SetupRequired: result.SetupRequired,
		ImportStarted: result.ImportStarted,
		ServerVersion: result.ServerVersion,
	})
}

// writeSetupError maps service errors to the API contract. Messages stay
// generic: the request body (API key, bootstrap code) is never echoed, and the
// logged error is redacted against both secrets.
func (h *handlers) writeSetupError(w http.ResponseWriter, request setupRequest, err error) {
	var validation *app.ValidationError
	switch {
	case errors.As(err, &validation):
		writeError(w, http.StatusBadRequest, "invalid_setup",
			"Some setup fields need attention.", validation.Fields)
	case errors.Is(err, app.ErrSetupComplete):
		writeError(w, http.StatusConflict, "setup_complete",
			"Setup is already complete.", nil)
	case errors.Is(err, app.ErrInvalidBootstrapCode):
		writeError(w, http.StatusUnauthorized, "invalid_bootstrap_code",
			"The bootstrap code is not valid.", nil)
	case errors.Is(err, app.ErrBootstrapUnavailable):
		writeError(w, http.StatusServiceUnavailable, "bootstrap_unavailable",
			"No bootstrap code is available. Run `jellymetrics setup-code --rotate` on the host.", nil)
	case errors.Is(err, app.ErrServerUnreachable):
		writeError(w, http.StatusBadGateway, "jellyfin_unreachable",
			"Could not reach the Jellyfin server with that URL and API key.", nil)
	default:
		h.deps.Logger.Error("setup failed",
			slog.String("error", app.RedactSecret(app.RedactSecret(err.Error(), request.APIKey), request.BootstrapCode)))
		writeError(w, http.StatusInternalServerError, "internal_error",
			"Setup could not be completed.", nil)
	}
}
