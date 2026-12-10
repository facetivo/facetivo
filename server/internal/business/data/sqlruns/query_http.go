package sqlruns

import (
	"errors"
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

// DatasetQuery registers and reads temporary dataset queries. Deleting a finished query
// acknowledges receipt and releases the result, without making a lost GET response unrecoverable.
func (h *Handler) DatasetQuery(w http.ResponseWriter, r *http.Request) {
	s := h.service
	if s == nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx, actor := r.Context(), httpx.Actor(r.Context())
	if r.Method == http.MethodPost {
		var input SQLRunInput
		if err := httpx.DecodeJSON(r, &input); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		run, err := s.submit(ctx, actor, input, "", "", true)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusAccepted, map[string]string{"runId": run.ID})
		return
	}
	id, err := uuid.Parse(r.PathValue("runID"))
	if err != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	run, err := s.repo.getDatasetQuery(ctx, id.String(), actor.ID)
	if r.Method == http.MethodDelete && errors.Is(err, httpx.ErrNotFound) {
		httpx.NoContent(w)
		return
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if r.Method == http.MethodDelete {
		if run.FinishedAt == nil {
			httpx.Fail(w, r, httpx.NewError(http.StatusConflict, "query_active", "Wait for the query to finish before releasing it."))
			return
		}
		if err := s.repo.releaseQuery(ctx, run); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		httpx.NoContent(w)
		return
	}
	if run.ExpiresAt != nil && time.Now().After(*run.ExpiresAt) {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	if err := s.datasets.RequireQueryGroup(ctx, actor, run.GroupID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	response := struct {
		Status string       `json:"status"`
		Answer *queryAnswer `json:"answer,omitempty"`
		Error  *httpx.Error `json:"error,omitempty"`
	}{Status: run.Status, Error: queryFailure(run)}
	if run.Status == "succeeded" {
		if err := s.authorizeResult(ctx, actor, run); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		answer, err := s.repo.datasetQueryAnswer(ctx, run)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		response.Answer = answer
	}
	httpx.JSON(w, http.StatusOK, response)
}

func queryFailure(run *SQLRun) *httpx.Error {
	if run.Error != nil {
		return run.Error
	}
	switch run.Status {
	case "timed_out":
		return httpx.NewError(http.StatusGatewayTimeout, "query_timeout", "The data query timed out.")
	case "cancelled":
		return httpx.NewError(http.StatusConflict, "query_cancelled", "The data query was cancelled.")
	case "interrupted":
		return httpx.NewError(http.StatusServiceUnavailable, "query_interrupted", "The data query was interrupted. Try running it again.")
	case "failed":
		return httpx.NewError(http.StatusInternalServerError, "sql_run_failed", "Could not complete the data query.")
	default:
		return nil
	}
}
