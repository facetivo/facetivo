package briefs

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

const maxImportBytes = 8 << 20

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := h.service.List(r.Context(), httpx.Actor(r.Context()), query.Get("home"), query.Get("q"),
		query.Get("published") == "true", httpx.IntQuery(query.Get("page"), 1), httpx.IntQuery(query.Get("pageSize"), 40))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Get(r.Context(), httpx.Actor(r.Context()), r.PathValue("briefID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"brief": item})
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var input Input
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Create(r.Context(), httpx.Actor(r.Context()), input)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"brief": item})
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	var input Input
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Update(r.Context(), httpx.Actor(r.Context()), r.PathValue("briefID"), input)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"brief": item})
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	var version int64
	if raw := r.URL.Query().Get("version"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 1 {
			httpx.Fail(w, r, httpx.ValidationError(map[string]string{"version": "Use a positive version number."}))
			return
		}
		version = value
	}
	if err := h.service.Delete(r.Context(), httpx.Actor(r.Context()), r.PathValue("briefID"), version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *Handler) Import(w http.ResponseWriter, r *http.Request) {
	var input ImportInput
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&input)
	if err == nil {
		var extra json.RawMessage
		switch extraErr := decoder.Decode(&extra); {
		case extraErr == nil:
			err = errors.New("provide a single JSON object")
		case !errors.Is(extraErr, io.EOF):
			err = extraErr
		}
	}
	if err != nil {
		var maxBytes *http.MaxBytesError
		if errors.As(err, &maxBytes) {
			httpx.Fail(w, r, httpx.NewError(http.StatusRequestEntityTooLarge, "brief_import_too_large", "Import at most 8 MiB at a time."))
		} else {
			httpx.Fail(w, r, httpx.ValidationError(map[string]string{"rows": "Malformed import payload: " + err.Error()}))
		}
		return
	}
	result, err := h.service.Import(r.Context(), httpx.Actor(r.Context()), input)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}
