package objects

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Handler is this module's HTTP surface.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

// CreateObject takes bytes and puts them away, in one request.
//
// The bytes are the request entity and the content type is the request's own: that is what an upload
// is, and anything else — a JSON envelope with a base64 field, a two-step handshake with a row that
// exists before its contents do — invents a state this table does not have. A row here is written
// once, whole, and never rewritten, which is what makes the id a validator and the read cacheable.
//
// What is said about it goes in the query: the prefix it sits under, the pairs it carries, and the
// space it belongs to. All three are the caller's own choices, and none of them widens what they may
// do — the space is checked against their membership, and the rest are filters on their own view.
func (h *Handler) CreateObject(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	meta, err := parseMeta(query["meta"])
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// One read of a bounded body: the limit is the size at which a row stops being the right place
	// for bytes, and a caller over it is told so rather than streamed into the database.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxObjectBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if !errors.As(err, &tooBig) {
			httpx.Fail(w, r, httpx.NewError(http.StatusBadRequest, "invalid_input",
				"The body could not be read."))
			return
		}
		httpx.Fail(w, r, httpx.NewError(http.StatusRequestEntityTooLarge, "too_large",
			fmt.Sprintf("An object holds at most %d MiB.", maxObjectBytes>>20)))
		return
	}
	item, err := h.service.Put(r.Context(), httpx.Actor(r.Context()), PutInput{
		GroupID:     strings.TrimSpace(query.Get("group")),
		Kind:        KindUpload,
		ContentType: r.Header.Get("Content-Type"),
		Body:        body,
		Prefix:      strings.TrimSpace(query.Get("prefix")),
		Meta:        meta,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/objects/"+item.ID)
	httpx.JSON(w, http.StatusCreated, map[string]any{"object": item})
}

// GetObject hands back the record, without the bytes. What a listing already has, asked for by id:
// who put it there, where it sits, what the bytes are and how many.
//
// It is conditional, and the condition is answered before anything is read: a row here is written
// once and never rewritten, so the id is the validator. That is also why the copy is marked
// immutable — the reader keeps the record rather than asking for it.
func (h *Handler) GetObject(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Get(r.Context(), httpx.Actor(r.Context()), r.PathValue("objectID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if httpx.Immutable(w, r, objectTag(item.ID)) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"object": item})
}

// GetObjectBody is the bytes as they were put away, under the content type they were put away with.
//
// Nothing is sniffed and nothing is wrapped: a value that was stored as JSON is JSON, a page that was
// stored as text is text, and bytes nobody named are octet-stream. A JSON envelope around them would
// have to spell out an encoding for everything that is not text, which is a decision the caller
// already made when it said what its bytes were.
func (h *Handler) GetObjectBody(w http.ResponseWriter, r *http.Request) {
	disposition, err := downloadDisposition(r.URL.Query())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Get(r.Context(), httpx.Actor(r.Context()), r.PathValue("objectID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	if httpx.Immutable(w, r, objectTag(item.ID)) {
		return
	}
	body, err := h.service.Body(r.Context(), item)
	if err != nil {
		w.Header().Del("Content-Disposition")
		w.Header().Del("ETag")
		w.Header().Set("Cache-Control", "no-store")
		httpx.Fail(w, r, err)
		return
	}
	// The type is the row's, and it is not up for negotiation: a caller that wanted something else
	// stored something else. No sniffing, so the browser does not decide to read these bytes as
	// something they are not.
	w.Header().Set("Content-Type", item.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func downloadDisposition(query url.Values) (string, error) {
	values, present := query["download"]
	if !present {
		return "", nil
	}
	if len(values) != 1 {
		return "", httpx.NewError(http.StatusBadRequest, "invalid_input", "Specify one download filename.")
	}
	filename := strings.TrimSpace(values[0])
	if filename == "" || filename == "." || filename == ".." || len(filename) > 255 ||
		!utf8.ValidString(filename) || strings.ContainsAny(filename, `/\`) ||
		strings.IndexFunc(values[0], unicode.IsControl) >= 0 {
		return "", httpx.NewError(http.StatusBadRequest, "invalid_input",
			"download must be a filename of at most 255 bytes, without paths or control characters.")
	}
	return mime.FormatMediaType("attachment", map[string]string{"filename": filename}), nil
}

// ListObjects is what the reader may read, newest first. A page asks with the prefix it was given and
// the pairs it wrote down, and both are filters over rows it could have found anyway — nothing named
// here decides what it is allowed to see, and nothing named here can widen that. Both arrive in the
// query string, so whatever a prefix contains is URL-encoded the way any query value is.
func (h *Handler) ListObjects(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	// The cursor is the creation time of the oldest row the reader already has. Whatever is sent as
	// `before` is a claim about a place in a list, and a claim that cannot be parsed is a request the
	// caller has to fix rather than one this side guesses at.
	var before time.Time
	if raw := strings.TrimSpace(query.Get("before")); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			httpx.Fail(w, r, httpx.NewError(http.StatusBadRequest, "invalid_input",
				"before has to be a time, written as RFC 3339."))
			return
		}
		before = parsed
	}
	meta, err := parseMeta(query["meta"])
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	page, err := h.service.List(r.Context(), httpx.Actor(r.Context()),
		strings.TrimSpace(query.Get("prefix")), meta,
		before, httpx.IntQuery(query.Get("limit"), 20))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// No bodies here either: a page that found the row it wants asks for it by id, and that is the
	// request the item endpoint answers with a validator.
	httpx.JSON(w, http.StatusOK, map[string]any{"items": page.Items, "more": page.More})
}

// DeleteObject throws one away, by whoever put it there. A shared one is not somebody else's to
// throw away, and that refusal is the same 404 the service gives for a row that is not there.
func (h *Handler) DeleteObject(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Delete(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("objectID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// parseMeta is the pair form a URL can carry, one parameter per pair: `?meta=report:revenue`. It is
// repeated rather than comma-joined, because a value is allowed to contain the separators a page
// might have written into it — everything after the first colon is the value.
//
// A pair that cannot be read is a filter the caller meant something else by, and answering it with
// every row would be answering a different question than the one asked.
func parseMeta(raw []string) (map[string]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	meta := make(map[string]string, len(raw))
	for _, pair := range raw {
		key, value, found := strings.Cut(pair, ":")
		if !found {
			return nil, httpx.NewError(http.StatusBadRequest, "invalid_input",
				"meta is written key:value — meta=report:revenue, for instance.")
		}
		meta[key] = value
	}
	return meta, nil
}

// A strong tag, not a weak one: nothing about the response is derived from the reader, and the same
// id is always the same bytes. Deriving it from the id rather than from a digest of the body keeps
// the check off the body, which is the whole point of answering a condition here.
func objectTag(id string) string { return `"` + id + `"` }
