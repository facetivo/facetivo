package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

type grantInfo struct {
	ID              string                       `json:"id"`
	Name            string                       `json:"name"`
	CreatedAt       time.Time                    `json:"createdAt"`
	ExpiresAt       time.Time                    `json:"expiresAt"`
	FixedExpiration bool                         `json:"fixedExpiration"`
	Workspaces      []conversations.MCPWorkspace `json:"workspaces"`
}

func (h *Handler) ListGrants(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r.Context())
	if !h.active(actor) {
		httpx.Fail(w, r, httpx.ErrForbidden)
		return
	}
	origin, err := h.origin(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	rows, err := h.db.QueryContext(r.Context(), `SELECT g.id,c.name,g.created_at,g.expires_at,g.fixed_expiration,g.workspaces FROM mcp_oauth_grants g
		JOIN mcp_oauth_clients c ON c.id=g.client_id WHERE g.user_id=$1 AND g.expires_at>now()
		ORDER BY g.created_at DESC,g.id`, actor.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer rows.Close()
	items := []grantInfo{}
	for rows.Next() {
		var item grantInfo
		var workspaces []byte
		if err := rows.Scan(&item.ID, &item.Name, &item.CreatedAt, &item.ExpiresAt, &item.FixedExpiration, &workspaces); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if err := json.Unmarshal(workspaces, &item.Workspaces); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items, "serverUrl": origin + ResourcePath})
}

func (h *Handler) RevokeGrant(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r.Context())
	if !h.active(actor) {
		httpx.Fail(w, r, httpx.ErrForbidden)
		return
	}
	id, err := uuid.Parse(r.PathValue("grantID"))
	if err != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	_, err = h.db.ExecContext(r.Context(), `DELETE FROM mcp_oauth_grants WHERE id=$1 AND user_id=$2`, id, actor.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *Handler) Prune(ctx context.Context) error {
	for _, query := range []string{
		`DELETE FROM mcp_oauth_codes WHERE expires_at <= now()`,
		`DELETE FROM mcp_oauth_grants WHERE expires_at <= now()`,
		`DELETE FROM mcp_oauth_access_tokens WHERE expires_at <= now()`,
		`DELETE FROM mcp_oauth_used_refresh_tokens WHERE expires_at <= now()`,
	} {
		if _, err := h.db.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	return nil
}
