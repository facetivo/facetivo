package externals

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type Interactions interface {
	OAuthInteraction(context.Context, *domain.User, string, int64) (tooling.Await, error)
	ResumeOAuth(context.Context, *domain.User, string, int64) error
}

type Handler struct {
	service      *Service
	interactions Interactions
}

func NewHandler(service *Service, interactions Interactions) *Handler {
	return &Handler{service, interactions}
}

type versionInput struct {
	Version int64 `json:"version"`
}

func connectionGroup(r *http.Request) (string, error) {
	return normalGroup(r.URL.Query().Get("groupId"))
}
func connectionActor(r *http.Request) *domain.User { return httpx.Actor(r.Context()) }

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	group, err := connectionGroup(r)
	if err == nil {
		err = h.service.access(r.Context(), connectionActor(r), group, true)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items, err := h.service.list(r.Context(), connectionActor(r), group)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	for i := range items {
		items[i] = h.service.public(items[i])
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) Catalog(w http.ResponseWriter, r *http.Request) {
	group, err := connectionGroup(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items, err := h.service.Catalog(r.Context(), connectionActor(r), group)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) Identities(w http.ResponseWriter, r *http.Request) {
	group, err := connectionGroup(r)
	actor := connectionActor(r)
	if err == nil {
		err = h.service.access(r.Context(), actor, group, true)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	type option struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	list := []option{}
	for _, identity := range h.service.identities {
		if identity.allowed(group, actor.ID) {
			list = append(list, option{identity.ID, identity.Name})
		}
	}
	slices.SortFunc(list, func(a, b option) int { return strings.Compare(a.ID, b.ID) })
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": list, "oauthAvailable": h.service.callback != "", "oauthCallbackBaseUrl": h.service.callback,
	})
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var input Input
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	group, err := connectionGroup(r)
	actor := connectionActor(r)
	if err == nil {
		err = h.service.access(r.Context(), actor, group, true)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.prepare(r.Context(), input, Connection{groupID: group, ownerID: actor.ID})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	saved, err := h.service.save(r.Context(), item, true)
	h.write(w, r, http.StatusCreated, saved, err)
}

func (h *Handler) managed(r *http.Request) (Connection, error) {
	group, err := connectionGroup(r)
	if err != nil {
		return Connection{}, err
	}
	return h.service.inScope(r.Context(), connectionActor(r), group, r.PathValue("id"), true)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	var input Input
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.managed(r)
	if err == nil {
		err = checkVersion(item, input.Version)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err = h.service.prepare(r.Context(), input, item)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	saved, err := h.service.save(r.Context(), item, false)
	h.write(w, r, http.StatusOK, saved, err)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	version, err := versionQuery(r.URL.Query().Get("version"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.managed(r)
	if err == nil {
		err = checkVersion(item, version)
	}
	if err == nil {
		err = expectChanged(h.service.db.ExecContext(r.Context(), `DELETE FROM external_tool_connections WHERE id=$1 AND version=$2`, item.ID, version))
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *Handler) Discover(w http.ResponseWriter, r *http.Request) {
	var input versionInput
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.managed(r)
	if err == nil {
		err = checkVersion(item, input.Version)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if item.Kind != mcp {
		httpx.Fail(w, r, fail("kind", "Update the imported OpenAPI spec to discover its operations."))
		return
	}
	auth, err := h.service.requestAuth(r.Context(), connectionActor(r), item, false)
	if err != nil {
		httpx.Fail(w, r, externalError(err))
		return
	}
	found, err := h.service.client.DiscoverMCP(r.Context(), item.Endpoint, auth)
	if err != nil {
		httpx.Fail(w, r, externalError(err))
		return
	}
	if err = item.replaceOperations(found); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	saved, err := h.service.save(r.Context(), item, false)
	h.write(w, r, http.StatusOK, saved, err)
}

func (h *Handler) Operations(w http.ResponseWriter, r *http.Request) {
	var input struct {
		versionInput
		Enabled []string `json:"enabled"`
	}
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.managed(r)
	if err == nil {
		err = checkVersion(item, input.Version)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	enabled := map[string]bool{}
	for _, id := range input.Enabled {
		enabled[id] = true
	}
	for i, op := range item.Operations {
		item.Operations[i].Enabled = enabled[op.ID] && op.Supported
		if op.Supported {
			delete(enabled, op.ID)
		}
	}
	if len(enabled) > 0 {
		httpx.Fail(w, r, fail("enabled", "Select supported operations from the current catalog."))
		return
	}
	saved, err := h.service.save(r.Context(), item, false)
	h.write(w, r, http.StatusOK, saved, err)
}

func checkVersion(item Connection, version int64) error {
	if err := requireVersion(version); err != nil {
		return err
	}
	if version != item.Version {
		return httpx.ErrConflict
	}
	return nil
}

func (h *Handler) write(w http.ResponseWriter, r *http.Request, status int, item Connection, err error) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]Connection{"connection": h.service.public(item)})
}

func (h *Handler) AuthorizeConnection(w http.ResponseWriter, r *http.Request) {
	var input versionInput
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.managed(r)
	if err == nil {
		err = checkVersion(item, input.Version)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	h.authorize(w, r, item, "", 0)
}

func (h *Handler) AuthorizeCall(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CallID          string `json:"callId"`
		ExpectedVersion int64  `json:"expectedVersion"`
	}
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(input.CallID); err != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	await, err := h.interactions.OAuthInteraction(r.Context(), connectionActor(r), input.CallID, input.ExpectedVersion)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.inScope(r.Context(), connectionActor(r), await.GroupID, await.ConnectionID, false)
	if err == nil {
		err = checkVersion(item, await.ConnectionVersion)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	h.authorize(w, r, item, input.CallID, input.ExpectedVersion)
}

func (h *Handler) authorize(w http.ResponseWriter, r *http.Request, item Connection, callID string, version int64) {
	address, err := h.service.startOAuth(r.Context(), connectionActor(r), item, callID, version)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]string{"url": address})
}

func (h *Handler) OAuthCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	session, err := h.service.finishOAuth(r.Context(), connectionActor(r), q.Get("state"), q.Get("code"), q.Get("iss"), r.PathValue("issuer"))
	grantSaved := err == nil
	if err == nil && session.CallID != "" {
		err = h.interactions.ResumeOAuth(r.Context(), connectionActor(r), session.CallID, session.CallVersion)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	if err != nil {
		if grantSaved && errors.Is(err, httpx.ErrConflict) {
			_, _ = w.Write([]byte(`<!doctype html><title>Authorized</title><p>Authorization saved. Return to Facetivo to make a new request.</p>`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`<!doctype html><title>Authorization incomplete</title><p>Authorization could not be completed. Return to Facetivo to retry or skip.</p>`))
		return
	}
	_, _ = w.Write([]byte(`<!doctype html><title>Authorized</title><p>Authorization saved. You can close this window and return to Facetivo.</p><script>window.close()</script>`))
}

func (h *Handler) Authorizations(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.listUserGrants(r.Context(), connectionActor(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) RevokeAuthorization(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	if err := h.service.revokeUserGrant(r.Context(), connectionActor(r), id.String()); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
