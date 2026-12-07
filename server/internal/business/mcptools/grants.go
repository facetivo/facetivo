package mcptools

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"mime"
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

func (h *Handler) GrantPermissions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	actor := httpx.Actor(ctx)
	if !h.active(actor) {
		httpx.Fail(w, r, httpx.ErrForbidden)
		return
	}
	id, err := uuid.Parse(r.PathValue("grantID"))
	if err != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	var stored []byte
	err = h.db.QueryRowContext(ctx, `SELECT workspaces FROM mcp_oauth_grants
		WHERE id=$1 AND user_id=$2 AND expires_at>clock_timestamp()`, id, actor.ID).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		err = httpx.ErrNotFound
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	workspaces, err := h.threads.MCPWorkspaces(ctx, actor)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		var approved []conversations.MCPWorkspace
		if err := json.Unmarshal(stored, &approved); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{
			"workspaces": workspaces,
			"selection":  editableGrantSelection(workspaces, approved),
		})
		return
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		httpx.Fail(w, r, invalidRequest.apiError())
		return
	}
	var in struct {
		Workspaces []workspaceSelection `json:"workspaces"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	approved, err := approveWorkspaces(workspaces, in.Workspaces)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// Refresh updates credentials and lifetime on the same row. Each operation writes only its own fields.
	var updated string
	err = h.db.QueryRowContext(ctx, `UPDATE mcp_oauth_grants SET workspaces=$3
		WHERE id=$1 AND user_id=$2 AND expires_at>clock_timestamp() RETURNING id`, id, actor.ID, approved).Scan(&updated)
	if errors.Is(err, sql.ErrNoRows) {
		err = httpx.ErrNotFound
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func editableGrantSelection(offered, approved []conversations.MCPWorkspace) []workspaceSelection {
	selected := make(map[string]map[string]bool, len(approved))
	for _, workspace := range approved {
		tools := make(map[string]bool, len(workspace.Tools))
		for _, tool := range workspace.Tools {
			tools[tool.Name] = true
		}
		selected[workspace.ID] = tools
	}
	selection := make([]workspaceSelection, 0, len(approved))
	for _, workspace := range offered {
		entry := workspaceSelection{ID: workspace.ID}
		for _, tool := range workspace.Tools {
			if selected[workspace.ID][tool.Name] {
				entry.Tools = append(entry.Tools, tool.Name)
			}
		}
		if len(entry.Tools) > 0 {
			selection = append(selection, entry)
		}
	}
	return selection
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
