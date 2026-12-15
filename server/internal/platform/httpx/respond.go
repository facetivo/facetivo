package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
)

// Error is the single error envelope the API speaks. `fields` carries
// per-field validation messages so the UI can render them inline.
type Error struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
	Details any               `json:"details,omitempty"`
}

// Error reads out the reasons as well as the sentence. A form gets them in `fields` and can put
// each one beside its input; everybody else — a log line, a tool result the model reads — only has
// the text, and "Some fields need attention" on its own is a message nobody can act on.
func (e *Error) Error() string {
	if len(e.Fields) == 0 {
		return e.Message
	}
	names := make([]string, 0, len(e.Fields))
	for name := range e.Fields {
		names = append(names, name)
	}
	sort.Strings(names)

	reasons := make([]string, 0, len(names))
	for _, name := range names {
		reasons = append(reasons, e.Fields[name])
	}
	return e.Message + " " + strings.Join(reasons, "; ")
}

func NewError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func ValidationError(fields map[string]string) *Error {
	return &Error{
		Status:  http.StatusUnprocessableEntity,
		Code:    "validation_failed",
		Message: "Some fields need attention.",
		Fields:  fields,
	}
}

var (
	ErrUnauthorized = NewError(http.StatusUnauthorized, "unauthorized", "Sign in to continue.")
	ErrForbidden    = NewError(http.StatusForbidden, "forbidden", "You do not have permission to do that.")
	ErrNotFound     = NewError(http.StatusNotFound, "not_found", "Resource not found.")
	ErrConflict     = NewError(http.StatusConflict, "conflict", "This record changed elsewhere. Reload and retry.")
)

func JSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func NoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// Text answers with a body that is the page's own words rather than a JSON envelope. A document's
// text is what it is — markdown or markup — and wrapping it in JSON would escape every newline and
// every quote to say nothing.
func Text(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

// NotModified sets a resource's validator and answers 304 when the request already holds it, so a
// caller can stop there. It reports whether it wrote a response.
//
// `private` keeps a shared cache out — these are somebody's pages — and `no-cache` lets a browser
// keep a copy but requires it to ask every time, which is the deal an ETag is for.
func NotModified(w http.ResponseWriter, r *http.Request, etag string) bool {
	return conditional(w, r, etag, "private, no-cache")
}

// Immutable is NotModified for a representation that cannot change while its validator stays the
// same. There is nothing to revalidate, so the copy is used without asking at all — one year is what
// browsers honour, and they are free to drop it sooner.
//
// It is a claim, not an optimisation: a reader that says this hands out copies it can no longer
// correct, so the thing behind the URL must be write-once, and deleting it must be allowed to leave
// a page that already has one drawing it until it is closed.
func Immutable(w http.ResponseWriter, r *http.Request, etag string) bool {
	return conditional(w, r, etag, "private, max-age=31536000, immutable")
}

func conditional(w http.ResponseWriter, r *http.Request, etag, cacheControl string) bool {
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", cacheControl)
	if !noneMatch(r, etag) {
		return false
	}
	w.WriteHeader(http.StatusNotModified)
	return true
}

// noneMatch is the weak comparison of RFC 9110 §13.1.2: `W/` is a claim about meaning rather than
// about bytes, so the prefix is stripped from both sides before they are compared. The list form and
// `*` are both legal in the header a client sends.
func noneMatch(r *http.Request, etag string) bool {
	header := strings.TrimSpace(r.Header.Get("If-None-Match"))
	if header == "" {
		return false
	}
	if header == "*" {
		return true
	}
	for _, candidate := range strings.Split(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(candidate), "W/") == strings.TrimPrefix(etag, "W/") {
			return true
		}
	}
	return false
}

func PublicError(err error) error {
	var sqlErr interface{ SQLState() string }
	if errors.As(err, &sqlErr) {
		if sqlErr.SQLState() == "40001" {
			return ErrConflict
		}
		// Class 22 is a data exception: the database was handed something it cannot read — an id that
		// is not a uuid, a number that is not a number. That is the caller's mistake, not ours, and
		// reporting it as a server fault sends every reader looking in the wrong place.
		if strings.HasPrefix(sqlErr.SQLState(), "22") {
			return NewError(http.StatusBadRequest, "invalid_input", "One of the values is not valid.")
		}
		return NewError(http.StatusInternalServerError, "internal_error", "Something went wrong on our side.")
	}
	return err
}

func Fail(w http.ResponseWriter, r *http.Request, err error) {
	var apiErr *Error
	if !errors.As(PublicError(err), &apiErr) {
		apiErr = NewError(http.StatusInternalServerError, "internal_error", "Something went wrong on our side.")
	}
	if apiErr.Status >= 500 {
		Logger(r.Context()).Error("request failed", "error", err, "path", r.URL.Path)
	}
	body := map[string]any{"error": apiErr}
	JSON(w, apiErr.Status, body)
}

// Locale is the primary language tag from Accept-Language, lowercased and
// stripped of its quality value. Rows that carry translations use it to pick one;
// everything else ignores it.
func Locale(r *http.Request) string {
	if tag := LocaleOptional(r); tag != "" {
		return tag
	}
	// A row has to be drawn in some language; English is the catalog's default. A runtime fact
	// is different: reporting "en" to a request that said nothing would be inventing an answer,
	// which is why the context tool reads LocaleOptional instead.
	return "en"
}

// LocaleOptional is Locale without the default: the tag the request actually sent, or "".
func LocaleOptional(r *http.Request) string {
	tag := r.Header.Get("Accept-Language")
	if i := strings.IndexAny(tag, ",;"); i >= 0 {
		tag = tag[:i]
	}
	return strings.ToLower(strings.TrimSpace(tag))
}

// DecodeJSON rejects unknown fields so client/server drift surfaces early.
func DecodeJSON(r *http.Request, dst any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return ValidationError(map[string]string{"body": "Malformed JSON payload: " + err.Error()})
	}
	return nil
}
