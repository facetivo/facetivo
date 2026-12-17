package audit

import (
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// handleAudit reads the trail of changes to datasets and datasources.
//
// The filters are the ones a person actually asks with: which entity, what was done, by whom, and
// between which two moments. Nothing here pages by cursor — a trail is read newest-first and the
// window is the filter.
func (h *Handler) AuditEntities(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := AuditFilter{
		EntityType: domain.AuditEntity(query.Get("entityType")),
		EntityID:   query.Get("entityId"),
		ActorID:    query.Get("actorId"),
		Action:     domain.AuditAction(query.Get("action")),
		Limit:      httpx.IntQuery(query.Get("pageSize"), 50),
		Offset:     httpx.IntQuery(query.Get("offset"), 0),
	}
	if from := query.Get("from"); from != "" {
		at, err := time.Parse(time.RFC3339, from)
		if err != nil {
			httpx.Fail(w, r, httpx.ValidationError(map[string]string{
				"from": "a moment is written as 2026-10-01T00:00:00Z",
			}))
			return
		}
		filter.From = at
	}
	if to := query.Get("to"); to != "" {
		at, err := time.Parse(time.RFC3339, to)
		if err != nil {
			httpx.Fail(w, r, httpx.ValidationError(map[string]string{
				"to": "a moment is written as 2026-10-01T00:00:00Z",
			}))
			return
		}
		filter.To = at
	}

	page, err := h.service.Audit(r.Context(), httpx.Actor(r.Context()), filter)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": page.Items, "total": page.Total})
}

// handleAuditQueries is the other trail: every statement the platform ran, newest first.
//
// It is a separate endpoint rather than a `kind` on the one above because the two are different
// populations — a handful of changes a week against thousands of statements a day — and they are
// read, permissioned and eventually archived on different clocks.
func (h *Handler) AuditQueries(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := QueryFilter{
		Target:       query.Get("target"),
		DatasetID:    query.Get("datasetId"),
		DataSourceID: query.Get("dataSourceId"),
		ActorID:      query.Get("actorId"),
		Status:       query.Get("status"),
		Q:            strings.TrimSpace(query.Get("q")),
		MinElapsedMS: httpx.IntQuery(query.Get("minElapsedMs"), 0),
		MinRows:      httpx.IntQuery(query.Get("minRows"), 0),
		Sort:         query.Get("sort"),
		Asc:          query.Get("dir") == "asc",
		Limit:        httpx.IntQuery(query.Get("pageSize"), 50),
		Offset:       httpx.IntQuery(query.Get("offset"), 0),
	}
	for name, target := range map[string]*time.Time{"from": &filter.From, "to": &filter.To} {
		value := query.Get(name)
		if value == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, value)
		if err != nil {
			httpx.Fail(w, r, httpx.ValidationError(map[string]string{
				name: "a moment is written as 2026-10-01T00:00:00Z",
			}))
			return
		}
		*target = at
	}

	page, err := h.service.Queries(r.Context(), httpx.Actor(r.Context()), filter)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": page.Items, "total": page.Total})
}

// handleVerifyAudit walks the digest chain and says where it stops adding up.
func (h *Handler) VerifyAudit(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.VerifyAudit(r.Context(), httpx.Actor(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}
