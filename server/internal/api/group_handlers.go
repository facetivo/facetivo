package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/groups"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

type groupListResponse struct {
	Items    []domain.Group `json:"items"`
	Total    int            `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
}

type addMemberRequest struct {
	UserID string `json:"userId"`
}

func (a *API) handleListGroups(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	// `mine=1` is the workbench's list: the places this account may enter — its memberships and the
	// ones open to everyone — not every place the deployment has. The console asks without it,
	// because an administrator is looking at groups they are not in.
	mine := ""
	if query.Get("mine") == "1" {
		mine = actorFrom(r.Context()).ID
	}
	result, err := a.groups.List(r.Context(), groups.ListParams{
		Query:    query.Get("q"),
		Mine:     mine,
		Page:     httpx.IntQuery(query.Get("page"), 1),
		PageSize: httpx.IntQuery(query.Get("pageSize"), 20),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, groupListResponse{
		Items: result.Items, Total: result.Total, Page: result.Page, PageSize: result.PageSize,
	})
}

func (a *API) handleGetGroup(w http.ResponseWriter, r *http.Request) {
	group, err := a.groups.Get(r.Context(), r.PathValue("groupID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"group": group})
}

func (a *API) handleGroupAccess(w http.ResponseWriter, r *http.Request) {
	access, err := a.groups.Access(r.Context(), actorFrom(r.Context()), r.PathValue("groupID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, access)
}

func (a *API) requireGroupDataEditor(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("groupID"))
		if err != nil {
			httpx.Fail(w, r, httpx.ErrNotFound)
			return
		}
		access, err := a.groups.Access(r.Context(), actorFrom(r.Context()), id.String())
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if !access.CanEdit {
			httpx.Fail(w, r, httpx.ErrForbidden)
			return
		}
		r.SetPathValue("groupID", id.String())
		next(w, r)
	}
}

func (a *API) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var body groups.CreateInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	group, err := a.groups.Create(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"group": group})
}

func (a *API) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	var body groups.UpdateInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	group, err := a.groups.Update(r.Context(), actorFrom(r.Context()), r.PathValue("groupID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"group": group})
}

func (a *API) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	version := int64(httpx.IntQuery(r.URL.Query().Get("version"), 0))
	if err := a.groups.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("groupID"), version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) handleListGroupMembers(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := a.groups.Members(r.Context(), r.PathValue("groupID"),
		query.Get("q"), httpx.IntQuery(query.Get("page"), 1), httpx.IntQuery(query.Get("pageSize"), 20))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, groups.MemberListResult{
		Items: result.Items, Total: result.Total, Page: result.Page, PageSize: result.PageSize,
	})
}

// handleSetGroupMemberRole is the space promoting one of its own to manager, or taking it back.
func (a *API) handleSetGroupMemberRole(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Role string `json:"role"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := a.groups.SetMemberRole(r.Context(), actorFrom(r.Context()),
		r.PathValue("groupID"), r.PathValue("userID"), body.Role); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) handleAddGroupMember(w http.ResponseWriter, r *http.Request) {
	var body addMemberRequest
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	err := a.groups.AddMember(r.Context(), actorFrom(r.Context()), r.PathValue("groupID"), body.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) handleRemoveGroupMember(w http.ResponseWriter, r *http.Request) {
	err := a.groups.RemoveMember(r.Context(), actorFrom(r.Context()),
		r.PathValue("groupID"), r.PathValue("userID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
