package connectors

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/facetivo/facetivo/server/internal/business/connectors/webhook"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
)

const (
	maxWebhookMessageBytes     = 4000
	maxWecomSocketMessageBytes = 20480
)

type wecomCommandRejected int

func (code wecomCommandRejected) Error() string {
	return fmt.Sprintf("WeCom rejected the request (error %d).", int(code))
}

// AuthorizeInbound checks current configuration before starting a turn or using its reply.
func (s *ConnectorService) AuthorizeInbound(ctx context.Context, in Inbound) error {
	connector, err := s.store.Connector(workspace.WithGroup(ctx, in.GroupID), in.ConnectorID, in.OwnerID)
	if err != nil {
		return err
	}
	if !connector.Enabled || connector.Status == "replaced" || connector.Status == "invalid_credentials" ||
		connector.Kind != "wecom" || connector.IM == nil ||
		!connector.UpdatedAt.Equal(in.revision) || strings.TrimSpace(in.UserID) == "" {
		return httpx.ErrForbidden
	}
	switch in.ChatType {
	case "single":
		if in.ChatID == in.UserID {
			return nil
		}
	case "group":
		if containsIMID(connector.IM.AllowedChats, in.ChatID) {
			return nil
		}
	}
	return httpx.ErrForbidden
}

type channelReplyInput struct {
	Content string `json:"content" desc:"The reply text to deliver to the current WeCom chat, up to 20480 UTF-8 bytes."`
}

// BoundReplyTool keeps the transport callback private and can enforce the binding
// that made the reply available, including revocation after model disclosure.
func (s *ConnectorService) BoundReplyTool(in Inbound, instructions string, check func(context.Context) error, reply Reply) tooling.Tool {
	return newReplyTool(in.ConnectorName, func(ctx context.Context) error {
		if check != nil {
			if err := check(ctx); err != nil {
				return err
			}
		}
		return s.AuthorizeInbound(ctx, in)
	}, reply, instructions)
}

func newReplyTool(name string, authorize func(context.Context) error, reply Reply, instructions ...string) tooling.Tool {
	var mu sync.Mutex
	attempted := false
	description := "Send a message to the WeCom chat that delivered the current request through " + fmt.Sprintf("%q", name) +
		". Call this when you intend to reply to the sender, with the complete reply you want them to receive. Your final conversation message stays in Facetivo."
	if len(instructions) != 0 && instructions[0] != "" {
		description += " Use this reply channel when: " + instructions[0]
	}
	return tooling.Define("channel_reply", description,
		func(ctx context.Context, args channelReplyInput) (any, error) {
			if err := validateChannelText(args.Content, maxWecomSocketMessageBytes); err != nil {
				return nil, err
			}
			mu.Lock()
			defer mu.Unlock()
			if attempted {
				return nil, errors.New("the reply for this inbound message was already attempted")
			}
			if err := authorize(ctx); err != nil {
				return nil, errors.New("the current WeCom chat is no longer authorized")
			}
			// A lost acknowledgement does not tell us whether WeCom delivered the reply.
			attempted = true
			if err := reply(ctx, args.Content, true); err != nil {
				slog.Warn("WeCom channel reply failed", "error", err)
				var rejected wecomCommandRejected
				if errors.As(err, &rejected) {
					return nil, rejected
				}
				if errors.Is(err, errSocketDeliveryRejected) {
					return nil, err
				}
				return nil, httpx.NewError(http.StatusConflict, domain.ToolErrorDeliveryUnconfirmed, ErrSocketDeliveryUnconfirmed.Error())
			}
			return map[string]bool{"delivered": true}, nil
		}, tooling.Appearance{Icon: "send", Summary: []string{"content"}})
}

type channelSendInput struct {
	ChannelID string `json:"channelId" desc:"An authorized channel ID from the tool's destinations."`
	Content   string `json:"content" desc:"The message text to send, within the selected destination's UTF-8 byte limit."`
}

type channelSendTool struct {
	tooling.Tool
	destinations []string
	names        map[string]string
}

func (t channelSendTool) DestinationNames() map[string]string { return t.names }

func (t channelSendTool) Schema() map[string]any {
	schema := t.Tool.Schema()
	schema["properties"].(map[string]any)["channelId"].(map[string]any)["enum"] = t.destinations
	return schema
}

func (t channelSendTool) Appearance() tooling.Appearance {
	return tooling.ToolAppearance(t.Tool)
}

// OutboundBinding is a destination authorized by the turn's Agent or conversation.
// Only ID, Name and Instructions are exposed to the model.
type OutboundBinding struct {
	ID, ConnectorID, GroupID, Name, Instructions string
	CredentialFingerprint                        string
	ChatType, ChatID                             string
}

// BoundOutboundTools exposes only the declarations resolved for the current turn.
func (s *ConnectorService) BoundOutboundTools(actorID string, bindings []OutboundBinding,
	check func(context.Context, OutboundBinding) error) []tooling.Tool {
	if len(bindings) == 0 {
		return nil
	}
	bound := make(map[string]OutboundBinding, len(bindings))
	for _, binding := range bindings {
		bound[binding.ID] = binding
	}
	return []tooling.Tool{newChannelSendTool(bindings, func(ctx context.Context, id, content string) error {
		binding := bound[id]
		runtime, ok := tooling.RuntimeFrom(ctx)
		if !ok || runtime.Actor == nil || runtime.Actor.ID != actorID || runtime.GroupID != binding.GroupID {
			return errors.New("the channel is unavailable for this actor")
		}
		ctx = workspace.WithGroup(ctx, binding.GroupID)
		if err := check(ctx, binding); err != nil {
			return errors.New("the channel binding is no longer available")
		}
		if binding.ChatID != "" {
			err := s.deliverSocket(ctx, actorID, binding, content)
			if errors.Is(err, ErrSocketDeliveryUnconfirmed) {
				return httpx.NewError(http.StatusConflict, domain.ToolErrorDeliveryUnconfirmed, err.Error())
			}
			if errors.Is(err, errSocketDeliveryRejected) {
				return httpx.NewError(http.StatusConflict, domain.ToolErrorDeliveryRejected, err.Error())
			}
			return err
		}
		kind, sealed, err := s.store.outboundCredential(ctx, binding.ConnectorID, actorID, binding.CredentialFingerprint)
		if err != nil {
			return errors.New("The channel destination changed or is no longer available.")
		}
		return s.deliverBound(ctx, kind, sealed, content)
	})}
}

func (s *ConnectorService) deliverBound(ctx context.Context, kind string, sealed []byte, content string) error {
	if err := s.send(ctx, kind, sealed, content); err != nil {
		slog.Warn("outbound channel delivery failed", "error", err)
		if errors.Is(err, webhook.ErrUnconfirmed) {
			return httpx.NewError(http.StatusConflict, domain.ToolErrorDeliveryUnconfirmed, webhook.ErrUnconfirmed.Error())
		}
		var rejection webhook.Rejection
		if errors.As(err, &rejection) {
			return httpx.NewError(http.StatusConflict, domain.ToolErrorDeliveryRejected, rejection.Error())
		}
		return errors.New("The webhook credentials could not be used.")
	}
	return nil
}

func newChannelSendTool(targets []OutboundBinding, send func(context.Context, string, string) error) tooling.Tool {
	var description strings.Builder
	description.WriteString("Send a message to a configured external channel when its conditions apply. Decide whether to send and write the complete message for that destination. An unconfirmed delivery may already have reached its recipient. Do not send it again. Authorized destinations:")
	limits := make(map[string]int, len(targets))
	destinations := make([]string, 0, len(targets))
	names := make(map[string]string, len(targets))
	for _, target := range targets {
		limit := maxWebhookMessageBytes
		if target.ChatID != "" {
			limit = maxWecomSocketMessageBytes
		}
		limits[target.ID] = limit
		destinations = append(destinations, target.ID)
		names[target.ID] = target.Name
		fmt.Fprintf(&description, "\n- %q (channelId %q, up to %d UTF-8 bytes)", target.Name, target.ID, limit)
		if target.Instructions != "" {
			fmt.Fprintf(&description, " — %q", target.Instructions)
		}
	}
	// Preserve uncertain receipts across the model's tool calls in this turn.
	var mu sync.Mutex
	unsettled := make(map[channelSendInput]bool)
	tool := tooling.Define("channel_send", description.String(),
		func(ctx context.Context, args channelSendInput) (any, error) {
			limit, ok := limits[args.ChannelID]
			if !ok {
				return nil, errors.New("choose a channel from the authorized destinations")
			}
			if err := validateChannelText(args.Content, limit); err != nil {
				return nil, err
			}
			mu.Lock()
			if unsettled[args] {
				mu.Unlock()
				return nil, httpx.NewError(http.StatusConflict, domain.ToolErrorDeliveryUnconfirmed, "This message is awaiting confirmation or has an unknown receipt. Do not send it again.")
			}
			unsettled[args] = true
			mu.Unlock()
			err := send(ctx, args.ChannelID, args.Content)
			var receipt *httpx.Error
			if !errors.As(err, &receipt) || receipt.Code != domain.ToolErrorDeliveryUnconfirmed {
				mu.Lock()
				delete(unsettled, args)
				mu.Unlock()
			}
			if err != nil {
				return nil, err
			}
			return map[string]bool{"delivered": true}, nil
		}, tooling.Appearance{Icon: "send", Summary: []string{"content"}})
	return channelSendTool{Tool: tool, destinations: destinations, names: names}
}

func validateChannelText(content string, limit int) error {
	if strings.TrimSpace(content) == "" {
		return errors.New("write a message to send")
	}
	if len(content) > limit {
		return fmt.Errorf("the message exceeds %d UTF-8 bytes", limit)
	}
	return nil
}
