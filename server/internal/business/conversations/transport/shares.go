package transport

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/conversations"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// CreateShare publishes the messages this person ticked.
func (h *Handler) CreateShare(w http.ResponseWriter, r *http.Request) {
	var in conversations.CreateShareInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	share, err := h.service.Share(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("conversationID"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"share": share})
}

// ListShares is the links this conversation has, for the page that manages them.
func (h *Handler) ListShares(w http.ResponseWriter, r *http.Request) {
	shares, err := h.service.Shares(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("conversationID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"shares": shares})
}

// RevokeShare ends a link.
func (h *Handler) RevokeShare(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Revoke(r.Context(), httpx.Actor(r.Context()), r.PathValue("token")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// SharedObject serves a picture a share copied. The token answers first — a revoked or expired link
// serves nothing — and the object has to live under that link's own prefix, so one link's pictures
// are not another's.
func (h *Handler) SharedObject(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if _, err := h.service.Shared(r.Context(), token); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, body, err := h.service.SharedObject(r.Context(), token, r.PathValue("objectID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", item.ContentType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(body)
}

// SharedConversation is the public side: the token is the whole authorization, so this route is
// registered without one. It answers a share and nothing else — no account, no conversation.
func (h *Handler) SharedConversation(w http.ResponseWriter, r *http.Request) {
	share, err := h.service.Shared(r.Context(), r.PathValue("token"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"share": share})
}
