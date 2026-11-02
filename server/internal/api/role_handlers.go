package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/accounts"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func (a *API) handleCreateRole(w http.ResponseWriter, r *http.Request) {
	var body accounts.CreateRoleInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	role, err := a.roles.Create(r.Context(), actorFrom(r.Context()), httpx.Locale(r), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"role": role})
}

func (a *API) handleUpdateRole(w http.ResponseWriter, r *http.Request) {
	var body accounts.UpdateRoleInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	role, err := a.roles.Update(r.Context(), actorFrom(r.Context()), httpx.Locale(r), r.PathValue("roleKey"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"role": role})
}

func (a *API) handleDeleteRole(w http.ResponseWriter, r *http.Request) {
	version := int64(httpx.IntQuery(r.URL.Query().Get("version"), 0))
	if err := a.roles.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("roleKey"), version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	items, err := a.roles.Permissions(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) handleListRolePermissions(w http.ResponseWriter, r *http.Request) {
	keys, err := a.roles.RolePermissions(r.Context(), r.PathValue("roleKey"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": keys})
}

func (a *API) handleSetRolePermissions(w http.ResponseWriter, r *http.Request) {
	var body accounts.SetPermissionsInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	role, err := a.roles.SetPermissions(r.Context(), actorFrom(r.Context()), httpx.Locale(r), r.PathValue("roleKey"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"role": role})
}

func (a *API) handleListRoleMembers(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := a.roles.Members(r.Context(), actorFrom(r.Context()), r.PathValue("roleKey"),
		httpx.IntQuery(query.Get("page"), 1), httpx.IntQuery(query.Get("pageSize"), 100))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, userListResponse{
		Items: result.Items, Total: result.Total, Page: result.Page, PageSize: result.PageSize,
	})
}
