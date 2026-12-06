package promquery

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service} }

func (h *Handler) require(r *http.Request, permission string) error {
	actor := httpx.Actor(r.Context())
	if actor == nil {
		return httpx.ErrUnauthorized
	}
	return authorization.Require(r.Context(), h.service.authz, actor, permission)
}

func (h *Handler) requireRead(r *http.Request) error {
	actor := httpx.Actor(r.Context())
	if actor == nil {
		return httpx.ErrUnauthorized
	}
	for _, permission := range []string{domain.PermDataSourcesQuery, domain.PermDataSourcesCreate,
		domain.PermDataSourcesUpdate, domain.PermDataSourcesDelete, domain.PermDataSourcesTest} {
		ok, err := authorization.Allow(r.Context(), h.service.authz, actor, permission)
		if err != nil || ok {
			return err
		}
	}
	return httpx.ErrForbidden
}

func (h *Handler) Connections(w http.ResponseWriter, r *http.Request) {
	if err := h.requireRead(r); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items, err := h.service.repo.listConnections(r.Context())
	respond(w, r, http.StatusOK, "items", items, err)
}

func (h *Handler) SaveConnection(w http.ResponseWriter, r *http.Request) {
	id, permission, status := r.PathValue("connectionID"), domain.PermDataSourcesCreate, http.StatusCreated
	if id != "" {
		permission, status = domain.PermDataSourcesUpdate, http.StatusOK
	}
	if err := h.require(r, permission); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var in ConnectionInput
	if !read(w, r, &in, id) {
		return
	}
	item, err := h.service.prepareConnection(r.Context(), id, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	saved, err := h.service.repo.saveConnection(r.Context(), id, item, in.Version)
	respond(w, r, status, "connection", saved, err)
}

func (h *Handler) DeleteConnection(w http.ResponseWriter, r *http.Request) {
	if err := h.require(r, domain.PermDataSourcesDelete); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, version, ok := deleteInput(w, r, "connectionID")
	if ok {
		respond(w, r, http.StatusNoContent, "", nil, h.service.repo.deleteConnection(r.Context(), id, version))
	}
}

func (h *Handler) TestConnection(w http.ResponseWriter, r *http.Request) {
	if err := h.require(r, domain.PermDataSourcesTest); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id := r.PathValue("connectionID")
	var in ConnectionInput
	if !read(w, r, &in, id) {
		return
	}
	item, err := h.service.prepareConnection(r.Context(), id, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	_, err = h.service.run(r.Context(), item, RunInput{Expression: "vector(1)"}, interactiveSeriesLimit, true)
	respond(w, r, http.StatusNoContent, "", nil, err)
}

func (h *Handler) Debug(w http.ResponseWriter, r *http.Request) {
	if err := h.require(r, domain.PermDataSourcesQuery); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id := r.PathValue("connectionID")
	var in RunInput
	if !read(w, r, &in, id) {
		return
	}
	item, err := h.service.repo.connection(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result, err := h.service.run(r.Context(), item, in, interactiveSeriesLimit, true)
	respond(w, r, http.StatusOK, "result", result, err)
}

func (h *Handler) WorkspaceConnections(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.visibleConnections(r.Context(), httpx.Actor(r.Context()), r.URL.Query().Get("group"))
	respond(w, r, http.StatusOK, "items", items, err)
}

func (h *Handler) WorkspaceQuery(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.visibleConnection(r.Context(), httpx.Actor(r.Context()), r.URL.Query().Get("group"),
		r.PathValue("connectionID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var in RunInput
	if !read(w, r, &in, "") {
		return
	}
	result, err := h.service.run(r.Context(), item, in, interactiveSeriesLimit, false)
	respond(w, r, http.StatusOK, "result", result, err)
}

func (h *Handler) WorkspaceMetrics(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.visibleConnection(r.Context(), httpx.Actor(r.Context()), r.URL.Query().Get("group"),
		r.PathValue("connectionID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	query := r.URL.Query()
	var patterns []string
	if query.Has("pattern") {
		patterns = []string{query.Get("pattern")}
	}
	result, err := h.service.metrics(r.Context(), item, query.Get("q"), query.Get("cursor"), patterns...)
	respond(w, r, http.StatusOK, "metrics", result, err)
}

func (h *Handler) WorkspacePatterns(w http.ResponseWriter, r *http.Request) {
	actor, ctx := httpx.Actor(r.Context()), r.Context()
	group := r.PathValue("groupID")
	if r.Method == http.MethodGet {
		result, err := h.service.repo.workspacePatterns(ctx, actor.ID, group)
		respond(w, r, http.StatusOK, "settings", result, err)
		return
	}
	var input WorkspacePatterns
	if !read(w, r, &input, "") {
		return
	}
	result, err := h.service.saveWorkspacePatterns(ctx, actor, group, input)
	respond(w, r, http.StatusOK, "settings", result, err)
}

func (h *Handler) AgentPatterns(w http.ResponseWriter, r *http.Request) {
	actor, ctx := httpx.Actor(r.Context()), r.Context()
	group := r.PathValue("groupID")
	id, err := uuid.Parse(r.PathValue("agentID"))
	if err != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	if err := h.service.repo.checkPatternAgent(ctx, actor.ID, group, id.String()); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if r.Method == http.MethodGet {
		result, err := h.service.repo.agentPatterns(ctx, id.String(), actor.ID, group)
		respond(w, r, http.StatusOK, "settings", result, err)
		return
	}
	var input AgentPatterns
	if !read(w, r, &input, "") {
		return
	}
	result, err := h.service.saveAgentPatterns(ctx, actor, group, id.String(), input)
	respond(w, r, http.StatusOK, "settings", result, err)
}

func read(w http.ResponseWriter, r *http.Request, dst any, id string) bool {
	if id != "" && uuid.Validate(id) != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return false
	}
	if err := httpx.DecodeJSON(r, dst); err != nil {
		httpx.Fail(w, r, err)
		return false
	}
	return true
}

func deleteInput(w http.ResponseWriter, r *http.Request, path string) (string, int64, bool) {
	id := r.PathValue(path)
	if uuid.Validate(id) != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return "", 0, false
	}
	version, err := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	if err != nil || version < 1 {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"version": "A record version is required."}))
		return "", 0, false
	}
	return id, version, true
}

func respond(w http.ResponseWriter, r *http.Request, status int, key string, value any, err error) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if status == http.StatusNoContent {
		httpx.NoContent(w)
		return
	}
	httpx.JSON(w, status, map[string]any{key: value})
}
