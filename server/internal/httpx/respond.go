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

func Fail(w http.ResponseWriter, r *http.Request, err error) {
	var apiErr *Error
	if !errors.As(err, &apiErr) {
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
