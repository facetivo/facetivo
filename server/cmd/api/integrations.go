package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/integrations"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
)

func wireIntegrations(threads *conversations.Service, conns *connectors.ConnectorService,
	channels *integrations.Service, users *accounts.UserService) {
	resolveTools := func(ctx context.Context, actor *domain.User, thread *domain.Conversation, source *domain.TurnSource) ([]tooling.Tool, error) {
		if source != nil && source.Test {
			return nil, nil
		}
		ctx = workspace.WithGroup(ctx, thread.GroupID)
		agentID := thread.AgentID
		targetConversationID := thread.ID
		if thread.WeComPrivate {
			targetConversationID = ""
		}
		if source != nil && source.TargetConversationID != "" {
			targetConversationID = source.TargetConversationID
		}
		list, err := channels.OutboundBindings(ctx, actor.ID, agentID, targetConversationID)
		if err != nil {
			return nil, err
		}
		targets := make([]connectors.OutboundBinding, 0, len(list))
		for _, binding := range list {
			target := connectors.OutboundBinding{
				GroupID: thread.GroupID, ID: binding.ToolChannelID(), CredentialFingerprint: binding.CredentialFingerprint, ConnectorID: binding.ConnectionID, Name: binding.Name, Instructions: binding.OutboundInstructions,
			}
			if binding.Recipient != nil {
				target.ChatType, target.ChatID = binding.Recipient.ChatType, binding.Recipient.ChatID
			}
			targets = append(targets, target)
		}
		return conns.BoundOutboundTools(actor.ID, targets, func(ctx context.Context, selected connectors.OutboundBinding) error {
			current, err := channels.OutboundBindings(workspace.WithGroup(ctx, thread.GroupID), actor.ID, agentID, targetConversationID)
			if err != nil {
				return err
			}
			for _, binding := range current {
				if binding.ToolChannelID() != selected.ID || binding.ConnectionID != selected.ConnectorID || binding.OutboundInstructions != selected.Instructions {
					continue
				}
				if binding.Recipient == nil && selected.ChatID == "" || binding.Recipient != nil &&
					binding.Recipient.ChatID == selected.ChatID && binding.Recipient.ChatType == selected.ChatType {
					return nil
				}
			}
			return errors.New("outbound channel binding revoked")
		}), nil
	}
	threads.WithChannelTools(resolveTools)
	channels.WithDeliverySender(func(ctx context.Context, actorID, conversationID string, source *domain.TurnSource, args json.RawMessage) error {
		actor, err := users.Get(ctx, actorID)
		if err != nil || actor.Status != domain.StatusActive {
			return errors.New("the delivery actor is no longer available")
		}
		thread, err := threads.Get(ctx, actor, conversationID)
		if err != nil {
			return errors.New("the original conversation is no longer available")
		}
		runtime := tooling.WithRuntime(workspace.WithGroup(ctx, thread.GroupID), tooling.Runtime{Actor: actor, GroupID: thread.GroupID, ConversationID: conversationID})
		tools, err := resolveTools(ctx, actor, thread, source)
		if err == nil {
			for _, tool := range tools {
				if tool.Name() != "channel_send" {
					continue
				}
				_, err = tool.Invoke(runtime, args)
				return err
			}
		}
		return errors.New("the outbound channel is no longer available for this conversation")
	})

	conns.OnMessage(func(ctx context.Context, message connectors.Inbound, reply connectors.Reply) error {
		ctx = workspace.WithGroup(ctx, message.GroupID)
		if err := conns.AuthorizeInbound(ctx, message); err != nil {
			connectors.DebugWeComEvent(ctx, connectors.WeComDebugEvent{Stage: "admission", Outcome: "denied"})
			return err
		}
		rule, err := channels.ActiveWeComBinding(ctx, message.OwnerID, message.ConnectorID)
		if err != nil {
			return err
		}
		if rule == nil {
			connectors.DebugWeComEvent(ctx, connectors.WeComDebugEvent{Stage: "trigger", Outcome: "no_trigger"})
			slog.DebugContext(ctx, "WeCom callback has no active trigger", "connector_id", message.ConnectorID)
			return nil
		}
		binding := *rule
		in := conversations.InboundTurnInput{
			ConnectorID: message.ConnectorID, ConnectorName: message.ConnectorName,
			ChannelKind: "wecom", ChatType: message.ChatType, ChatID: message.ChatID, SenderID: message.UserID,
			EventID: message.MsgID, Content: message.Content,
		}
		payload := map[string]any{"text": message.Content, "chatType": message.ChatType}
		content, matched, err := integrations.PrepareInput(binding, payload)
		if err != nil {
			connectors.DebugWeComEvent(ctx, connectors.WeComDebugEvent{Stage: "trigger", Outcome: "invalid_input"})
			return err
		}
		if !matched {
			connectors.DebugWeComEvent(ctx, connectors.WeComDebugEvent{Stage: "trigger", Outcome: "filtered"})
			return nil
		}
		actor, err := users.Get(ctx, binding.CreatedBy)
		if err != nil {
			return err
		}
		in.BindingID, in.Context, in.AgentID = binding.ID, binding.Context, binding.OwnerID
		in.Content, in.Instructions = content, binding.Instructions
		in.OnTurn = func(turnID string) { connectors.DebugWeComTurn(ctx, turnID) }
		mode := binding.WeComReplyMode()
		connectors.DebugWeComEvent(ctx, connectors.WeComDebugEvent{Stage: "reply_mode", Outcome: string(mode)})
		checkReply := func(ctx context.Context) error {
			ctx = workspace.WithGroup(ctx, message.GroupID)
			current, err := channels.ActiveWeComBinding(ctx, message.OwnerID, message.ConnectorID)
			if err != nil {
				return err
			}
			if current == nil || current.ID != binding.ID || current.CreatedBy != actor.ID || current.WeComReplyMode() != mode ||
				(mode == integrations.WeComReplyTool && current.OutboundInstructions != binding.OutboundInstructions) {
				return errors.New("reply permission revoked")
			}
			return threads.CheckIntegrationTarget(ctx, actor.ID, "agent", current.OwnerID, "")
		}
		switch mode {
		case integrations.WeComReplyTool:
			tool := conns.BoundReplyTool(message, binding.OutboundInstructions, checkReply, reply)
			_, err = threads.RunChannelInbound(ctx, actor, in, tool)
		case integrations.WeComReplyAssistant:
			in.ReplyWithAssistant = true
			in.Instructions += "\n\nYour final assistant message will be sent as the reply to the originating WeCom chat. Address its participants directly. Use begin_final_answer when ready so the response can appear as you write it."
			send := func(ctx context.Context, content string, finish bool) error {
				if err := conns.AuthorizeInbound(ctx, message); err != nil {
					connectors.DebugWeComEvent(ctx, connectors.WeComDebugEvent{Stage: "stream_authorization", Outcome: "denied"})
					return err
				}
				if err := checkReply(ctx); err != nil {
					connectors.DebugWeComEvent(ctx, connectors.WeComDebugEvent{Stage: "stream_authorization", Outcome: "denied"})
					return err
				}
				return reply(ctx, content, finish)
			}
			var deliveryErr error
			err, deliveryErr = connectors.StreamWeComReply(ctx, send, func(start func(), appendText func(string)) (string, string, error) {
				in.OnAccepted, in.OnAnswerDelta = start, appendText
				result, err := threads.RunChannelInbound(ctx, actor, in)
				if err != nil {
					return "", "", err
				}
				if result.Turn.Status != domain.TurnCompleted {
					return "", "回复未完成，请重试。", nil
				}
				if result.AssistantReply == "" {
					connectors.DebugWeComEvent(ctx, connectors.WeComDebugEvent{Stage: "answer", Outcome: "empty"})
				}
				return result.AssistantReply, "本次没有生成回复。", nil
			})
			if deliveryErr != nil {
				// A failed or unconfirmed reply must not replay the accepted turn.
				slog.WarnContext(ctx, "WeCom assistant reply stream failed", "connector_id", message.ConnectorID, "error", deliveryErr)
			}
		default:
			_, err = threads.RunChannelInbound(ctx, actor, in)
		}
		return err
	})
}
