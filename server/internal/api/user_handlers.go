package api

import (
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

// Version is overridable at build time via -ldflags "-X ...api.Version=x.y.z".
var Version = "0.1.0"

type userListResponse struct {
	Items    []domain.User `json:"items"`
	Total    int           `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize"`
}

func (a *API) handleListUsers(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	excludeGroup := query.Get("excludeGroupId")
	if excludeGroup != "" {
		if _, err := uuid.Parse(excludeGroup); err != nil {
			httpx.Fail(w, r, httpx.ValidationError(map[string]string{"excludeGroupId": "Choose a valid group."}))
			return
		}
		access, err := a.groups.Access(r.Context(), actorFrom(r.Context()), excludeGroup)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if !access.CanManage {
			httpx.Fail(w, r, httpx.ErrForbidden)
			return
		}
	}
	result, err := a.users.List(r.Context(), accounts.ListParams{
		ExcludeGroup: excludeGroup,
		Query:        query.Get("q"),
		Role:         query.Get("role"),
		Status:       query.Get("status"),
		Page:         httpx.IntQuery(query.Get("page"), 1),
		PageSize:     httpx.IntQuery(query.Get("pageSize"), 20),
		Sort:         query.Get("sort"),
		Order:        query.Get("order"),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, userListResponse{
		Items: result.Items, Total: result.Total, Page: result.Page, PageSize: result.PageSize,
	})
}

func (a *API) handleGetUser(w http.ResponseWriter, r *http.Request) {
	user, err := a.users.Get(r.Context(), r.PathValue("userID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"user": user})
}

func (a *API) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var body accounts.CreateUserInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	user, err := a.users.Create(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (a *API) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	var body accounts.UpdateUserInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	user, err := a.users.Update(r.Context(), actorFrom(r.Context()), r.PathValue("userID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"user": user})
}

func (a *API) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	version := int64(httpx.IntQuery(r.URL.Query().Get("version"), 0))
	if err := a.users.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("userID"), version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) handleListRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := a.roles.List(r.Context(), httpx.Locale(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": roles})
}

func (a *API) handleOverview(w http.ResponseWriter, r *http.Request) {
	overview, err := a.users.Overview(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// The group count belongs to groups, so the page asks both and joins them here rather than
	// making one module read the other's table.
	count, err := a.groups.Count(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	overview.GroupCount = count
	httpx.JSON(w, http.StatusOK, overview)
}

type resetPasswordRequest struct {
	Password string `json:"password"`
}

// handleResetPassword replaces somebody else's secret. Mounted only in standalone
// mode: where an issuer opens accounts, there is no secret here to replace.
func (a *API) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	var body resetPasswordRequest
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := a.users.ResetPassword(r.Context(), actorFrom(r.Context()), r.PathValue("userID"), body.Password); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) handleHealth(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]any{
		"status":        "ok",
		"version":       Version,
		"env":           a.cfg.Env,
		"roles":         []string{"admin", "workbench"},
		"mode":          a.cfg.AuthMode,
		"time":          time.Now().UTC(),
		"uptimeSeconds": int(time.Since(a.startedAt).Seconds()),
	})
}
