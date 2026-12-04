package handbook

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) Group(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor := httpx.Actor(ctx)
	id := r.PathValue("groupID")
	if r.Method == http.MethodGet {
		result, err := h.service.GetGroup(ctx, actor, id)
		respond(w, r, result, err)
		return
	}
	var input struct {
		Defaults        *domain.HandbookDefaults `json:"defaults"`
		ExpectedVersion int64                    `json:"expectedVersion"`
	}
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if input.Defaults == nil {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"defaults": "Provide the group's Handbook defaults."}))
		return
	}
	result, err := h.service.SaveGroup(ctx, actor, id, *input.Defaults, input.ExpectedVersion)
	respond(w, r, result, err)
}

func (h *Handler) Agent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor := httpx.Actor(ctx)
	id := r.PathValue("agentID")
	if r.Method == http.MethodGet {
		result, err := h.service.GetAgent(ctx, actor, id)
		respond(w, r, result, err)
		return
	}
	var input struct {
		Overrides       *domain.HandbookOverrides `json:"overrides"`
		ExpectedVersion int64                     `json:"expectedVersion"`
	}
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if input.Overrides == nil {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"overrides": "Provide the Agent's Handbook overrides."}))
		return
	}
	result, err := h.service.SaveAgent(ctx, actor, id, *input.Overrides, input.ExpectedVersion)
	respond(w, r, result, err)
}

func (h *Handler) Effective(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := h.service.GetEffective(r.Context(), httpx.Actor(r.Context()), query.Get("home"), query.Get("agentId"))
	respond(w, r, result, err)
}

func respond(w http.ResponseWriter, r *http.Request, result any, err error) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}
