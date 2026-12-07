package conversations

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/google/uuid"
)

type mcpChannelMessage struct {
	ChannelID string `json:"channelId" desc:"The channel ID returned when this tool is called without a message."`
	Content   string `json:"content" desc:"The complete message to send."`
}

type mcpChannelInput struct {
	ChannelID string `json:"channelId,omitempty" desc:"An available channel ID. Omit all message fields to list destinations."`
	Content   string `json:"content,omitempty" desc:"The complete message to send."`
	RequestID string `json:"requestId,omitempty" desc:"A new UUID for a message. Reuse it when retrying the same send."`
}

func mcpChannelSend(s *Service, resolved tooling.Tool) tooling.Tool {
	return tooling.Define("channel_send", "List outbound channels configured for the selected conversation, or send a message to one of them. "+
		"Call without message fields to discover destinations and their instructions. To send, provide channelId, content, and a requestId UUID. "+
		"An unconfirmed delivery may already have reached its recipient. Repeat a request only with its original requestId.",
		func(ctx context.Context, in mcpChannelInput) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok || rt.Actor == nil || rt.ConversationID == "" || s == nil {
				return nil, httpx.ErrForbidden
			}
			destinations := map[string]string{}
			instructions := ""
			if channel, ok := resolved.(interface{ DestinationNames() map[string]string }); ok {
				destinations = channel.DestinationNames()
				instructions = resolved.Description()
			}
			if in.ChannelID == "" && in.Content == "" && in.RequestID == "" {
				return map[string]any{"destinations": destinations, "instructions": instructions}, nil
			}
			id, err := uuid.Parse(in.RequestID)
			if err != nil || strings.TrimSpace(in.Content) == "" || len(in.Content) > 20480 {
				return nil, httpx.NewError(http.StatusBadRequest, "invalid_arguments", "Provide a message and a requestId UUID.")
			}
			if _, ok := destinations[in.ChannelID]; !ok {
				return nil, httpx.ErrForbidden
			}
			arguments, err := json.Marshal(mcpChannelMessage{ChannelID: in.ChannelID, Content: in.Content})
			if err != nil {
				return nil, err
			}
			return s.sendMCPChannel(ctx, rt, id.String(), resolved, arguments)
		})
}

func (s *Service) sendMCPChannel(ctx context.Context, rt tooling.Runtime, requestID string, tool tooling.Tool, args json.RawMessage) (any, error) {
	hash := sha256.Sum256(args)
	status, reserved, err := s.repo.ReserveMCPChannelDelivery(ctx, rt.ConversationID, rt.Actor.ID, requestID, hash[:])
	if err != nil {
		return nil, err
	}
	if !reserved {
		return mcpChannelReceipt(status)
	}
	// Once reserved, finish the receipt even if the transport drops the response.
	send, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	result, sendErr := tool.Invoke(send, args)
	status = "sent"
	if sendErr != nil {
		status = "failed"
		var failure *httpx.Error
		if errors.As(sendErr, &failure) {
			switch failure.Code {
			case domain.ToolErrorDeliveryUnconfirmed:
				status = "unknown"
			case domain.ToolErrorDeliveryRejected:
				status = "rejected"
			}
		}
		if errors.Is(sendErr, context.DeadlineExceeded) {
			status = "unknown"
		}
	}
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if err := s.repo.FinishMCPChannelDelivery(finish, rt.ConversationID, rt.Actor.ID, requestID, status); err != nil {
		slog.WarnContext(finish, "could not record MCP channel delivery", "request_id", requestID, "error", err)
		return mcpChannelReceipt("unknown")
	}
	if status == "unknown" {
		return mcpChannelReceipt(status)
	}
	return result, sendErr
}

func mcpChannelReceipt(status string) (any, error) {
	switch status {
	case "sent":
		return map[string]bool{"delivered": true}, nil
	case "rejected":
		return nil, httpx.NewError(http.StatusConflict, domain.ToolErrorDeliveryRejected, "The original delivery was rejected.")
	case "failed":
		return nil, httpx.NewError(http.StatusConflict, "delivery_failed", "The original delivery failed.")
	default:
		return nil, httpx.NewError(http.StatusConflict, domain.ToolErrorDeliveryUnconfirmed, "The original delivery is pending or unconfirmed. It may already have reached the recipient.")
	}
}
