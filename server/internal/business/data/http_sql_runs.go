package data

import (
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

func (h *Handler) SQLPolicy(w http.ResponseWriter, r *http.Request) {
	if h.sqlRuns == nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx, actor := r.Context(), httpx.Actor(r.Context())
	if err := authorization.Require(ctx, h.sources.authz, actor, domain.PermDataSourcesUpdate); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(r.PathValue("dataSourceID"))
	if err != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	source, err := h.sources.Get(ctx, id.String())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	policy, err := h.sqlRuns.repo.sqlRunPolicy(ctx, source.ID, source.Engine)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if r.Method == http.MethodPut {
		var input SQLRunPolicy
		if err := httpx.DecodeJSON(r, &input); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		fields := map[string]string{}
		if input.Concurrency < 1 || input.Concurrency > sqlWorkers {
			fields["concurrency"] = "Enter a value from 1 to 6."
		}
		if input.QueueTimeout < 1 || input.QueueTimeout > 1800 {
			fields["queueTimeoutSeconds"] = "Enter a value from 1 to 1800 seconds."
		}
		if input.ExecutionTimeout < 1 || input.ExecutionTimeout > 1800 {
			fields["executionTimeoutSeconds"] = "Enter a value from 1 to 1800 seconds."
		}
		if len(fields) > 0 {
			httpx.Fail(w, r, httpx.ValidationError(fields))
			return
		}
		if err := h.sqlRuns.repo.saveSQLRunPolicy(ctx, source.ID, input); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		recordAudit(ctx, h.sqlRuns.repo, actor, domain.AuditDataSource, source.ID, source.Slug, domain.AuditUpdate,
			diff(fieldChange{"sqlPolicy", policy, input}))
		policy = input
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"policy": policy})
}

// SQLCatalog uses the same capabilities and connection grants as SQL submission.
func (h *Handler) SQLCatalog(w http.ResponseWriter, r *http.Request) {
	if h.sqlRuns == nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx, actor := r.Context(), httpx.Actor(r.Context())
	source, err := h.sqlRuns.adminSource(ctx, actor, r.PathValue("dataSourceID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	source, db, err := h.sources.openFor(ctx, personOf(actor), source, true)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	query := r.URL.Query()
	var items any
	switch {
	case query.Get("table") != "":
		var columns []datasource.Column
		columns, err = h.sources.tableColumnsOn(ctx, actor, source, db, query.Get("table"))
		type column struct {
			Name string `json:"name"`
			Type string `json:"type"`
		}
		result := make([]column, 0, len(columns))
		for _, one := range columns {
			result = append(result, column{Name: one.Name, Type: one.Type})
		}
		items = result
	case query.Has("schema"):
		items, err = h.sources.tablesOn(ctx, actor, source, db, query.Get("schema"))
	default:
		items, err = h.sources.schemasOn(ctx, actor, source, db)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

// SQLRuns mounts operations scoped to one API surface, keeping each run's owner and submission
// context. Only Admin routes can create or browse direct SQL runs.
func (h *Handler) SQLRuns(surface, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.sqlRuns == nil {
			httpx.Fail(w, r, httpx.ErrNotFound)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		ctx, actor := r.Context(), httpx.Actor(r.Context())
		if surface == "admin" {
			if err := authorization.Require(ctx, h.sources.authz, actor, domain.PermDataSourcesQuery); err != nil {
				httpx.Fail(w, r, err)
				return
			}
		}
		s := h.sqlRuns
		if action == "submit" {
			var input SQLRunInput
			if err := httpx.DecodeJSON(r, &input); err != nil {
				httpx.Fail(w, r, err)
				return
			}
			run, err := s.submit(ctx, actor, surface, r.PathValue("dataSourceID"), input)
			if err != nil {
				httpx.Fail(w, r, err)
				return
			}
			httpx.JSON(w, http.StatusAccepted, map[string]any{"run": run})
			return
		}
		if action == "list" {
			group := strings.TrimSpace(r.URL.Query().Get("groupId"))
			source := strings.TrimSpace(r.URL.Query().Get("dataSourceId"))
			if surface == "workbench" {
				if err := h.datasets.requireQueryGroup(ctx, actor, group); err != nil {
					httpx.Fail(w, r, err)
					return
				}
				source = ""
			}
			runs, err := s.repo.listSQLRuns(ctx, actor.ID, surface, group, source)
			if err != nil {
				httpx.Fail(w, r, err)
				return
			}
			httpx.JSON(w, http.StatusOK, map[string]any{"items": runs})
			return
		}
		id, err := uuid.Parse(r.PathValue("runID"))
		if err != nil {
			httpx.Fail(w, r, httpx.ErrNotFound)
			return
		}
		run, err := s.repo.getSQLRun(ctx, id.String(), actor.ID, surface)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if action == "cancel" {
			if err := s.repo.cancelSQLRun(ctx, run); err != nil {
				httpx.Fail(w, r, err)
				return
			}
			httpx.NoContent(w)
			return
		}
		expired := run.ExpiresAt != nil && time.Now().After(*run.ExpiresAt)
		if action == "result" {
			if expired {
				httpx.Fail(w, r, httpx.NewError(http.StatusGone, "sql_result_expired", "This query's results have expired."))
				return
			}
			if err := s.authorizeResult(ctx, actor, run); err != nil {
				httpx.Fail(w, r, err)
				return
			}
			position := httpx.IntQuery(r.PathValue("position"), -1)
			offset := httpx.IntQuery(r.URL.Query().Get("offset"), 0)
			limit := httpx.IntQuery(r.URL.Query().Get("limit"), 100)
			if position < 0 || offset < 0 || offset > sqlRunRows || limit < 1 || limit > 200 {
				httpx.Fail(w, r, httpx.ValidationError(map[string]string{"result": "Choose a result and a page of 1 to 200 rows."}))
				return
			}
			page, total, err := s.repo.sqlResultPage(ctx, run.ID, position, offset, limit)
			if err != nil {
				httpx.Fail(w, r, err)
				return
			}
			httpx.JSON(w, http.StatusOK, map[string]any{"rows": page, "total": total, "offset": offset})
			return
		}
		if !expired && run.StartedAt != nil {
			results, err := s.repo.sqlResultInfo(ctx, run.ID)
			if err != nil {
				httpx.Fail(w, r, err)
				return
			}
			lastIsError := len(results) > 0 && results[len(results)-1].Kind == "error"
			if lastIsError && run.Status != "failed" {
				// The worker may have finalized the run between the run and result reads.
				results = results[:len(results)-1]
			}
			// Earlier PostgreSQL runs saved SQL errors on the run alone.
			if run.Script && run.Status == "failed" && run.Error != nil && run.Error.Code == "statement_refused" &&
				strings.HasPrefix(run.Error.Message, "ERROR: ") && !lastIsError {
				position := 0
				if len(results) > 0 {
					position = results[len(results)-1].Position + 1
				}
				results = append(results, SQLRunResult{Position: position, Kind: "error", Error: run.Error})
			}
			if len(results) > 0 {
				if err := s.authorizeResult(ctx, actor, run); err != nil {
					httpx.Fail(w, r, err)
					return
				}
			}
			run.Results = results
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"run": run})
	}
}
