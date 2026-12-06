package httpapi

import "net/http"

type healthResponse struct {
	Status string `json:"status"`
}

type readyResponse struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

func (h *handlers) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}

func (h *handlers) readyz(w http.ResponseWriter, r *http.Request) {
	checks, ok := h.deps.Ready(r.Context())
	if checks == nil {
		checks = map[string]string{}
	}
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, readyResponse{Status: "unavailable", Checks: checks})
		return
	}
	writeJSON(w, http.StatusOK, readyResponse{Status: "ok", Checks: checks})
}
