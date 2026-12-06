package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/samuelloranger/jellymetrics/internal/jobs"
	"github.com/samuelloranger/jellymetrics/internal/ports"
)

type syncResponse struct {
	JobID  string `json:"job_id"`
	Status string `json:"status"`
}

type jobRunDTO struct {
	ID         string  `json:"id"`
	JobType    string  `json:"job_type"`
	Status     string  `json:"status"`
	StartedAt  string  `json:"started_at"`
	FinishedAt *string `json:"finished_at,omitempty"`
	Error      *string `json:"error,omitempty"`
}

type syncStatusResponse struct {
	Current *jobRunDTO `json:"current,omitempty"`
	Last    *jobRunDTO `json:"last,omitempty"`
}

// runSync starts a catalog sync through the shared job runner. The request
// context is detached so a client that gives up (or a browser timing out on a
// slow library) does not abort a run that is already recorded in job_runs; the
// status route keeps reporting it either way.
func (h *handlers) runSync(w http.ResponseWriter, r *http.Request) {
	if h.deps.Sync == nil {
		h.writeNotConfigured(w, "sync")
		return
	}
	run, err := h.deps.Sync.RunNow(context.WithoutCancel(r.Context()), jobs.TypeCatalogSync)
	if err != nil {
		if errors.Is(err, ErrNotConfigured) {
			h.writeNotConfigured(w, "sync")
			return
		}
		h.deps.Logger.Error("start catalog sync", "error", err.Error())
		writeError(w, http.StatusInternalServerError, "internal_error",
			"The sync could not be started.", nil)
		return
	}
	writeJSON(w, http.StatusOK, syncResponse{JobID: run.ID, Status: run.Status})
}

func (h *handlers) syncStatus(w http.ResponseWriter, r *http.Request) {
	if h.deps.Sync == nil {
		h.writeNotConfigured(w, "sync_status")
		return
	}
	runs, err := h.deps.Sync.ListJobRuns(r.Context(), jobs.TypeCatalogSync, 5)
	if err != nil {
		h.deps.Logger.Error("read sync status", "error", err.Error())
		writeError(w, http.StatusInternalServerError, "internal_error",
			"The sync status could not be read.", nil)
		return
	}
	response := syncStatusResponse{}
	for i := range runs {
		dto := jobRunToDTO(runs[i])
		if runs[i].Status == jobs.StatusRunning {
			if response.Current == nil {
				current := dto
				response.Current = &current
			}
			continue
		}
		if response.Last == nil {
			last := dto
			response.Last = &last
		}
	}
	writeJSON(w, http.StatusOK, response)
}

func jobRunToDTO(run ports.JobRun) jobRunDTO {
	dto := jobRunDTO{
		ID:        run.ID,
		JobType:   run.JobType,
		Status:    run.Status,
		StartedAt: formatTimestamp(run.StartedAt),
	}
	if run.FinishedAt != nil {
		finished := formatTimestamp(*run.FinishedAt)
		dto.FinishedAt = &finished
	}
	if run.Error != "" {
		message := run.Error
		dto.Error = &message
	}
	return dto
}
