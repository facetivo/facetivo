package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/schedule"
)

type Handler struct {
	service *Service
	actor   func(context.Context) *domain.User
}

func NewHandler(service *Service, actor func(context.Context) *domain.User) *Handler {
	return &Handler{service: service, actor: actor}
}

func reply(w http.ResponseWriter, r *http.Request, status int, value any, err error) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if status == http.StatusNoContent {
		httpx.NoContent(w)
		return
	}
	httpx.JSON(w, status, value)
}

func (h *Handler) Index(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.index(r.Context(), h.actor(r.Context()).ID, r.URL.Query().Get("includeRuns") != "false")
	reply(w, r, http.StatusOK, result, err)
}

func (h *Handler) Outbound(ctx context.Context, actor, ownerType, ownerID string) ([]Binding, error) {
	return h.service.Outbound(ctx, actor, ownerType, ownerID)
}

func (h *Handler) EffectiveOutbound(ctx context.Context, actor, agentID, conversationID string) ([]Binding, error) {
	return h.service.OutboundBindings(ctx, actor, agentID, conversationID)
}

func (h *Handler) CreateBinding(w http.ResponseWriter, r *http.Request) {
	h.save(w, r, "", http.StatusCreated)
}
func (h *Handler) UpdateBinding(w http.ResponseWriter, r *http.Request) {
	h.save(w, r, r.PathValue("bindingID"), http.StatusOK)
}
func (h *Handler) save(w http.ResponseWriter, r *http.Request, id string, status int) {
	var body Binding
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result, err := h.service.SaveBinding(r.Context(), h.actor(r.Context()).ID, id, body)
	reply(w, r, status, map[string]Binding{"binding": result}, err)
}
func (h *Handler) DeleteBinding(w http.ResponseWriter, r *http.Request) {
	err := h.service.DeleteBinding(r.Context(), h.actor(r.Context()).ID, r.PathValue("bindingID"))
	reply(w, r, http.StatusNoContent, nil, err)
}

func (h *Handler) CreateEndpoint(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	endpoint, secret, err := h.service.CreateEndpoint(r.Context(), h.actor(r.Context()).ID, body.Name)
	w.Header().Set("Cache-Control", "no-store")
	reply(w, r, http.StatusCreated, map[string]any{"endpoint": endpoint, "secret": secret}, err)
}
func (h *Handler) DeleteEndpoint(w http.ResponseWriter, r *http.Request) {
	err := h.service.DeleteEndpoint(r.Context(), h.actor(r.Context()).ID, r.PathValue("endpointID"))
	reply(w, r, http.StatusNoContent, nil, err)
}

func (h *Handler) TestBinding(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Payload json.RawMessage `json:"payload"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result, err := h.service.TestBinding(r.Context(), h.actor(r.Context()).ID, r.PathValue("bindingID"), body.Payload)
	reply(w, r, http.StatusAccepted, map[string]Run{"run": result}, err)
}

func (h *Handler) ListRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	result, err := h.service.ListRuns(r.Context(), h.actor(r.Context()).ID, q.Get("query"), httpx.IntQuery(q.Get("page"), 1), httpx.IntQuery(q.Get("pageSize"), 30))
	reply(w, r, http.StatusOK, result, err)
}

func (h *Handler) GetRun(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.GetRun(r.Context(), h.actor(r.Context()).ID, r.PathValue("runID"))
	reply(w, r, http.StatusOK, map[string]Run{"run": result}, err)
}

func (h *Handler) RetryRun(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.RetryRun(r.Context(), h.actor(r.Context()).ID, r.PathValue("runID"))
	reply(w, r, http.StatusAccepted, map[string]Run{"run": result}, err)
}

func (h *Handler) RetryDelivery(w http.ResponseWriter, r *http.Request) {
	retry, err := h.service.RetryDelivery(r.Context(), h.actor(r.Context()).ID, r.PathValue("runID"), r.PathValue("toolID"))
	reply(w, r, http.StatusOK, map[string]DeliveryRetry{"delivery": retry}, err)
}

func (h *Handler) ReceiveWebhook(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		httpx.Fail(w, r, httpx.NewError(http.StatusUnsupportedMediaType, "invalid_content_type", "Send the event as application/json."))
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128*1024))
	if err != nil {
		var oversized *http.MaxBytesError
		if errors.As(err, &oversized) {
			err = httpx.NewError(http.StatusRequestEntityTooLarge, "payload_too_large", "The event body exceeds 128 KiB.")
		}
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	result, err := h.service.AcceptWebhook(r.Context(), r.PathValue("endpointID"), r.Header.Get("X-Event-Timestamp"), r.Header.Get("X-Event-Signature"), data)
	reply(w, r, http.StatusAccepted, result, err)
}

func (h *Handler) PreviewSchedule(w http.ResponseWriter, r *http.Request) {
	var spec schedule.Spec
	if err := httpx.DecodeJSON(r, &spec); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	plan, err := schedule.Compile(spec)
	if err != nil {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"schedule": err.Error()}))
		return
	}
	reply(w, r, http.StatusOK, map[string][]time.Time{"nextRuns": plan.Next(time.Now(), 3)}, nil)
}
