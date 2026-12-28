package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// runTool records a call before running it, runs it, and puts its answer back into the
// transcript. A tool that fails produces a result the model can read, not a failed turn.
// A tool that returns an Await suspends the turn instead.
func (s *Service) runTool(ctx context.Context, rt ToolRuntime, conversationID string,
	step int, call domain.ToolCall) error {
	recorded, err := s.repo.RecordToolCall(ctx, conversationID, call.Name, call.Arguments)
	if err != nil {
		return err
	}

	actor, err := s.users.Get(ctx, rt.Actor.ID)
	if err != nil {
		return err
	}
	if actor.Status != domain.StatusActive {
		return httpx.ErrForbidden
	}
	rt.Actor = actor
	if _, err := s.ownedConversation(ctx, actor, conversationID); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	stopped, err := s.repo.CancelConversation(ctx, conversationID)
	if err != nil {
		return err
	}
	if stopped {
		return ErrCancelled
	}
	tool, ok := rt.Tools.Get(call.Name)
	if !ok {
		return s.finishTool(ctx, conversationID, recorded.ID, `{"error":"unknown tool"}`,
			domain.ToolFailed, "unknown_tool")
	}

	// A tool whose arguments were never read is not callable. The model should not be able to
	// get here — it is only offered what is visible — but a name it made up is answered rather
	// than run, and this answer is the whole of what teaches it: the request's tools are the
	// statement of what is callable, and the refusal says how to change that.
	if !rt.Tools.Visible(call.Name, rt.Disclosed) {
		refusal, _ := json.Marshal(map[string]string{
			"error": fmt.Sprintf("arguments not read: %q is not in this request yet. Read them once "+
				"with tool_schema (name %q) and call again — it stays callable for several turns "+
				"after the last read or call.", call.Name, call.Name),
		})
		return s.finishTool(ctx, conversationID, recorded.ID, string(refusal),
			domain.ToolFailed, "tool_not_disclosed")
	}

	// A call refreshes residency: a tool in use stays, a tool left behind falls out. The run's own
	// map moves with the row, because both are read back in the same step — the prompt's callable
	// line from one and the request's tools from the other — and two states that disagree produce
	// a prompt and a request that disagree.
	rt.touchTool(ctx, call.Name)

	return s.invokeRecordedTool(ctx, rt, recorded, tool)
}

func (rt ToolRuntime) touchTool(ctx context.Context, name string) {
	seat := rt.Disclosed[name]
	if seat.First == 0 {
		seat.First = rt.Turn
	}
	seat.Last = rt.Turn
	rt.Disclosed[name] = seat
	if rt.Touch != nil {
		if err := rt.Touch(ctx, name); err != nil {
			slog.Warn("tool residency not refreshed", "tool", name, "error", err)
		}
	}
}

func (s *Service) invokeRecordedTool(ctx context.Context, rt ToolRuntime, call *domain.ToolCall, tool tooling.Tool) error {
	rt.ToolCallID = call.ID
	var view store.ResultContext
	if call.Name == "dataset_ask" {
		rt.BindResult = func(binding string) { view.Binding = binding }
	}
	value, err := tool.Invoke(tooling.WithRuntime(ctx, rt.Runtime), json.RawMessage(call.Arguments))
	if err != nil {
		// The model asked for something the tool does not do; it gets to read that and retry.
		content, _ := toolFailure(err)
		code := "tool_error"
		var apiErr *httpx.Error
		if errors.As(err, &apiErr) && (apiErr.Code == domain.ToolErrorDeliveryUnconfirmed || apiErr.Code == domain.ToolErrorDeliveryRejected) {
			code = apiErr.Code
		}
		return s.finishTool(ctx, call.ConversationID, call.ID, string(content), domain.ToolFailed, code)
	}

	if await, ok := value.(tooling.Await); ok {
		payload, err := json.Marshal(await)
		if err != nil {
			return err
		}
		if err := s.repo.FinishToolCall(ctx, call.ID, string(payload), domain.ToolAwaiting, ""); err != nil {
			return err
		}
		return ErrAwaitingInput
	}

	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	payload = s.putIfAsked(ctx, rt, call.Name, call.ID, call.Arguments, payload)
	if ref, ok := artifactResult(call.Name, payload); ok {
		view.Artifact = asJSON(ref)
		view.Arguments, view.Preview = projectWrite(call.Name, call.Arguments, string(payload))
	}
	if view.Binding != "" {
		view.Preview = datasetPreview(payload, view.MessageID(), rt.modelID, rt.contextWindow)
	} else if call.Name == "prometheus_query" {
		// Reuse an exact encoding on subsequent steps instead of reading
		// the full time series from PostgreSQL each time.
		if encoded := compactSeries(string(payload)); len(encoded) < len(payload) {
			view.Preview = encoded
		}
	}
	if err := s.repo.FinishToolResult(ctx, call.ID, string(payload), domain.ToolOK, "", view); err != nil {
		return err
	}
	if view.Binding != "" && view.Preview != "" && rt.Tools != nil && rt.Disclosed != nil {
		if _, ok := rt.Tools.Get(harness.ContextReadMessage); ok {
			rt.touchTool(ctx, harness.ContextReadMessage)
		}
	}
	return nil
}

// putIfAsked puts an answer away when the call said to, and puts the id where the model will read
// it.
//
// Read from the arguments rather than from a field on every tool's input: what a tool does with what
// it was given is its own business, and this is not. A call that says `put` is saying that
// something else is going to refer to this answer; the id is how, and the answer itself does not
// change shape.
//
// The call it came from goes with it. That reference is what tells a sweep months later whether
// anybody still has a reason to hold these bytes — see objects.Sweep.
func (s *Service) putIfAsked(ctx context.Context, rt ToolRuntime, name, callID, arguments string,
	payload []byte) []byte {
	asked := askedToPut(arguments)
	if s.putter == nil || asked.Put == nil {
		return payload
	}
	// A body that is not an object has nowhere to put an id, and an answer that cannot name what it
	// was stored as is worse than one that was not. `null` reads as a nil map rather than a refusal,
	// which is why this asks for a map and not only for a successful read.
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(payload, &envelope); err != nil || envelope == nil {
		return payload
	}
	id, err := s.putter.PutObject(ctx, rt.Actor, tooling.StoredObject{
		GroupID: rt.GroupID,
		Kind:    name,
		Origin:  callID,
		Prefix:  asked.Put.Prefix,
		Meta:    asked.Put.Meta,
		Body:    payload,
	})
	if err != nil {
		// The answer is what was asked for. Failing to store it is not failing to answer.
		slog.Warn("storing a tool result failed", "tool", name, "error", err)
		return payload
	}
	envelope["objectId"], _ = json.Marshal(id)
	written, err := json.Marshal(envelope)
	if err != nil {
		return payload
	}
	return written
}

// putAsk is what a call asked its answer to be stored as, and where.
//
// One object, so that a prefix with nothing to store is not a shape the arguments can take: where it
// belongs lives inside the decision, which is the only place it means anything.
type putAsk struct {
	Put *struct {
		Prefix string            `json:"prefix"`
		Meta   map[string]string `json:"meta"`
	} `json:"put"`
}

// askedToPut is what the call said, empty for a call that asks for nothing.
func askedToPut(arguments string) putAsk {
	var asked putAsk
	if json.Unmarshal([]byte(arguments), &asked) != nil || asked.Put == nil {
		return putAsk{}
	}
	asked.Put.Prefix = strings.TrimSpace(asked.Put.Prefix)
	return asked
}

func (s *Service) finishTool(ctx context.Context, conversationID, callID,
	content string, status domain.ToolStatus, code string) error {
	return s.repo.FinishToolCall(ctx, callID, content, status, code)
}

// toolFailure is what a failed call hands back, in the shape the model can act on.
//
// The sentence alone answers "what is wrong" and loses "where": a question refused in three places
// comes back as the same sentence three times, and the paths — `where[2]` — are the half that says
// which clause to fix. They travel as `fields`, the same map a form gets, because a model repairing
// a tree needs the position and not only the rule.
func toolFailure(err error) ([]byte, error) {
	err = httpx.PublicError(err)
	if errors.Is(err, platformdb.ErrConflict) || errors.Is(err, platformdb.ErrLeaseLost) {
		err = httpx.ErrConflict
	}
	var apiErr *httpx.Error
	if errors.As(err, &apiErr) && len(apiErr.Fields) > 0 {
		return json.Marshal(struct {
			Error  string            `json:"error"`
			Fields map[string]string `json:"fields"`
		}{Error: err.Error(), Fields: apiErr.Fields})
	}
	return json.Marshal(map[string]string{"error": err.Error()})
}

// upstreamCode maps a provider failure onto the protocol's stable code, so a client
// can decide about retrying without reading English.
func upstreamCode(err error) string {
	// A refusal of our own is decided before any provider is called: it has a code
	// already, and calling it an upstream failure would invite the client to retry.
	var apiErr *httpx.Error
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	var upstream *provider.UpstreamError
	if errors.As(err, &upstream) {
		switch {
		case upstream.Status == http.StatusUnauthorized || upstream.Status == http.StatusForbidden:
			return "upstream_auth"
		case upstream.Status == http.StatusTooManyRequests:
			return "upstream_rate_limited"
		default:
			return "upstream_rejected"
		}
	}
	if errors.Is(err, provider.ErrUpstreamIdle) {
		return "upstream_stalled"
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "stream_aborted"
	}
	return "upstream_unavailable"
}

// maxOutputFor reads the ceiling off the provider's own model entry rather than
// guessing a constant.
func maxOutputFor(item *domain.Provider, modelID string) int {
	for _, model := range item.Models {
		if model.ID == modelID {
			return model.MaxOutputTokens
		}
	}
	return 0
}
