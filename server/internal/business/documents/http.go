package documents

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// handleListDocuments returns the caller's pages as a flat list. Flat rather than nested: the tree
// is a shape a page paints, and a server that nested them would have to decide what happens to a
// page whose parent is gone.
// Handler is this module's HTTP surface: the routes a page calls, wired to the same service the
// tools and the editor use.
type Handler struct {
	docs *Service
}

func NewHandler(docs *Service) *Handler { return &Handler{docs: docs} }

// Trusts is what this person has vouched for: documents as they are, writers, and places.
func (h *Handler) Trusts(w http.ResponseWriter, r *http.Request) {
	items, err := h.docs.Trusts(r.Context(), httpx.Actor(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) SetTrust(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		Trusted bool   `json:"trusted"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := h.docs.SetTrust(r.Context(), httpx.Actor(r.Context()), body.Type, body.ID, body.Trusted); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// documentListResponse is one page of one tree, and how many top-level pages that tree has: a tree
// that stopped at a round number without saying so is a tree somebody will swear a page is missing
// from.
type documentListResponse struct {
	Items    []domain.DocumentNode `json:"items"`
	Total    int                   `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"pageSize"`
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if query.Get("view") == "library" {
		result, err := h.docs.Library(r.Context(), httpx.Actor(r.Context()), query.Get("group"),
			query.Get("q"), query.Get("filter"), httpx.IntQuery(query.Get("page"), 1), httpx.IntQuery(query.Get("pageSize"), 50))
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, result)
		return
	}
	if view := query.Get("view"); view != "" && view != "tree" {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"view": "unknown document collection view"}))
		return
	}
	result, err := h.docs.List(r.Context(), httpx.Actor(r.Context()), query.Get("group"),
		httpx.IntQuery(query.Get("page"), 1), httpx.IntQuery(query.Get("pageSize"), 50))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, documentListResponse{
		Items: result.Nodes, Total: result.Total, Page: result.Page, PageSize: result.PageSize,
	})
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var body DocumentInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.docs.Create(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// A write that succeeded is its own answer to "may I write this": the pane keeps what it gets
	// back, and a page that came back without the right would turn read-only until the next poll.
	httpx.JSON(w, http.StatusCreated, map[string]any{
		"document": documentFull{Document: *item, CanEdit: true},
	})
}

// handleGetDocument returns the page as published, and — if this reader is also its writer and has
// something unfinished — the draft beside it: the pane cannot open without knowing which of the two
// it is showing.
//
// It answers with no text. A page is kilobytes of words beside a few hundred bytes of metadata, and
// the pane asks this every few seconds, so the words are a resource of their own — `GET .../body` —
// and this one carries a validator that a poll can be answered from with a 304.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r.Context())
	item, err := h.docs.Get(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	draft, err := h.docs.DraftOf(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// Whether this reader may write it is the pane's own question, and it is asked here rather than
	// answered on the client: a page anybody may read is written only by the people it belongs to.
	canEdit, err := h.docs.CanWrite(r.Context(), actor, item)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if httpx.NotModified(w, r, documentTag(item, draft)) {
		return
	}
	answer := map[string]any{"document": metaOf(item, canEdit), "draft": nil}
	if draft != nil {
		answer["draft"] = draftMetaOf(draft)
	}
	httpx.JSON(w, http.StatusOK, answer)
}

// handleGetDocumentBody is the published page's text, and nothing else. Plain text rather than a
// JSON envelope: the body is somebody's markdown or markup, and quoting it would pay for escaping
// characters that mean exactly what they say.
func (h *Handler) GetBody(w http.ResponseWriter, r *http.Request) {
	item, err := h.docs.Get(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if item.BodySHA256 != "" && httpx.NotModified(w, r, bodyTag(item.BodySHA256)) {
		return
	}
	httpx.Text(w, item.Body)
}

// handleGetDraftBody is the unfinished page's text. A draft that is not there is a 404 rather than
// an empty 200: "nobody is writing this" and "somebody is writing nothing" are different answers,
// and the reader's own pane has to tell them apart.
func (h *Handler) GetDraftBody(w http.ResponseWriter, r *http.Request) {
	draft, err := h.docs.DraftOf(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if draft == nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	if draft.BodySHA256 != "" && httpx.NotModified(w, r, bodyTag(draft.BodySHA256)) {
		return
	}
	httpx.Text(w, draft.Body)
}

// A page without its text. Every field the pane reads, none of the weight — and the digest of the
// text, which is how the pane knows whether the copy it holds is still the right one.
type documentMeta struct {
	ID         string                    `json:"id"`
	OwnerID    string                    `json:"ownerId"`
	GroupID    *string                   `json:"groupId"`
	ParentID   *string                   `json:"parentId"`
	Position   int                       `json:"position"`
	Title      string                    `json:"title"`
	Slug       string                    `json:"slug"`
	Format     domain.DocumentFormat     `json:"format"`
	Visibility domain.DocumentVisibility `json:"visibility"`
	BodySHA256 string                    `json:"bodySha256"`
	Published  bool                      `json:"published"`
	Version    int64                     `json:"version"`
	CreatedAt  time.Time                 `json:"createdAt"`
	UpdatedAt  time.Time                 `json:"updatedAt"`
	// CanEdit is this reader's answer, not the row's: the pane opens in the editor or in the
	// reading room depending on it.
	CanEdit bool `json:"canEdit"`
}

func metaOf(item *domain.Document, canEdit bool) documentMeta {
	return documentMeta{
		ID: item.ID, OwnerID: item.OwnerID, GroupID: item.GroupID, ParentID: item.ParentID,
		Position: item.Position, Title: item.Title, Slug: item.Slug, Format: item.Format,
		Visibility: item.Visibility, BodySHA256: item.BodySHA256, Version: item.Version, Published: item.Published,
		CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt, CanEdit: canEdit,
	}
}

type draftMeta struct {
	DocumentID  string    `json:"documentId"`
	OwnerID     string    `json:"ownerId"`
	Title       string    `json:"title"`
	BodySHA256  string    `json:"bodySha256"`
	BaseVersion int64     `json:"baseVersion"`
	NeedsReview bool      `json:"needsReview"`
	Seq         int64     `json:"seq"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func draftMetaOf(draft *domain.DocumentDraft) draftMeta {
	return draftMeta{
		DocumentID: draft.DocumentID, OwnerID: draft.OwnerID, Title: draft.Title,
		BodySHA256: draft.BodySHA256, BaseVersion: draft.BaseVersion, Seq: draft.Seq,
		UpdatedAt: draft.UpdatedAt, NeedsReview: draft.NeedsReview,
	}
}

// documentTag is the validator for that metadata: which row, which version, where it sits in the
// tree, and which draft the reader has. Every one of those is something the answer says, so a tag
// that matches is an answer that would say nothing new.
//
// The row's id is in it because a slug is reusable; the draft's owner is in it because a draft
// belongs to one person, and two people with this page open hold different unfinished text under the
// same slug. Position is in it for the pages a move *displaces*: the page that moves gets a new
// version, but its siblings are renumbered without one.
func documentTag(item *domain.Document, draft *domain.DocumentDraft) string {
	parent := "top"
	if item.ParentID != nil {
		parent = *item.ParentID
	}
	if draft == nil {
		return fmt.Sprintf(`W/"%s-v%d-%s-%d"`, item.ID, item.Version, parent, item.Position)
	}
	return fmt.Sprintf(`W/"%s-v%d-%s-%d-d%s-%d-%d"`,
		item.ID, item.Version, parent, item.Position, draft.OwnerID, draft.Seq, draft.UpdatedAt.UnixMicro())
}

// A body's validator is its digest. Two bodies with the same digest are the same text, which is the
// only claim a conditional request has to make.
func bodyTag(digest string) string { return `"` + digest + `"` }

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	var body DocumentInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.docs.Update(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"document": documentFull{Document: *item, CanEdit: true},
	})
}

// handleMoveDocument is both gestures of a drag: a new parent, and a place among that parent's
// children. One endpoint, because a page's position is one fact.
func (h *Handler) Move(w http.ResponseWriter, r *http.Request) {
	var body MoveInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.docs.Move(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"document": documentFull{Document: *item, CanEdit: true},
	})
}

// documentFull is a page as a write answers with it: the row that was written, text included, and
// the reader's right to have written it — which a write that just succeeded has by definition.
type documentFull struct {
	domain.Document
	CanEdit bool `json:"canEdit"`
}

// SaveDraft writes the unfinished copy without adding a published version to the history.
func (h *Handler) SaveDraft(w http.ResponseWriter, r *http.Request) {
	var body DocumentInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	draft, err := h.docs.SaveDraft(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"draft": draft})
}

func (h *Handler) DiscardDraft(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	seq, err := strconv.ParseInt(query.Get("seq"), 10, 64)
	var updatedAt time.Time
	if err == nil && seq > 0 {
		updatedAt, err = time.Parse(time.RFC3339Nano, query.Get("updatedAt"))
	}
	if err != nil || seq < 0 || seq > 0 && updatedAt.IsZero() {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"seq": "Read the current draft before discarding it."}))
		return
	}
	var expectedVersion int64
	if value := query.Get("expectedVersion"); value != "" {
		expectedVersion, err = strconv.ParseInt(value, 10, 64)
		if err != nil || expectedVersion <= 0 {
			httpx.Fail(w, r, httpx.ValidationError(map[string]string{"expectedVersion": "Read the current document before discarding it."}))
			return
		}
	}
	removed, err := h.docs.DiscardDraft(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"),
		DocumentDraftRevision{Seq: seq, UpdatedAt: updatedAt}, expectedVersion)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"removed": removed})
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	version := int64(httpx.IntQuery(r.URL.Query().Get("version"), 0))
	if err := h.docs.Delete(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"),
		version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
