package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/integrations"
	"github.com/facetivo/facetivo/server/internal/business/reminders"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
)

func wireIntegrations(threads *conversations.Service, conns *connectors.ConnectorService,
	channels *integrations.Service, reminderService *reminders.Service, users *accounts.UserService) {
	resolveTools := func(ctx context.Context, actor *domain.User, thread *domain.Conversation, source *domain.TurnSource) ([]tooling.Tool, error) {
		if source != nil && source.Test {
			return nil, nil
		}
		ctx = workspace.WithGroup(ctx, thread.GroupID)
		agentID := thread.AgentID
		targetConversationID := thread.ID
		if thread.ChannelPrivate {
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
			EventID: message.MsgID,
		}
		actor, err := users.Get(ctx, binding.CreatedBy)
		if err != nil {
			return err
		}
		in.BindingID, in.Context, in.AgentID = binding.ID, binding.Context, binding.OwnerID
		in.ChannelPrivate = true
		in.SourcePeerKey = domain.WeComPeerKey(message.ChatType, message.ChatID)
		in.ConversationKey = domain.WeComThreadKey(actor.ID, in.AgentID, message.GroupID,
			message.ConnectorID, in.BindingID, message.ChatType, message.ChatID)
		in.Instructions = binding.Instructions
		in.OnTurn = func(turnID string, cancel func(context.Context) (bool, error)) {
			message.RegisterTurn(ctx, turnID, cancel)
		}
		mode := binding.WeComReplyMode()
		connectors.DebugWeComEvent(ctx, connectors.WeComDebugEvent{Stage: "reply_mode", Outcome: string(mode)})
		checkReply := func(ctx context.Context) error {
			ctx = workspace.WithGroup(ctx, message.GroupID)
			current, err := channels.ActiveWeComBinding(ctx, message.OwnerID, message.ConnectorID)
			if err != nil {
				return err
			}
			if current == nil || current.ID != binding.ID || current.CreatedBy != actor.ID || current.OwnerID != binding.OwnerID || current.WeComReplyMode() != mode ||
				(mode == integrations.WeComReplyTool && current.OutboundInstructions != binding.OutboundInstructions) {
				return errors.New("reply permission revoked")
			}
			return threads.CheckIntegrationTarget(ctx, actor.ID, "agent", current.OwnerID, "")
		}
		peer := connectors.WeComConversationPeer{
			ActorID: actor.ID, AgentID: binding.OwnerID, GroupID: message.GroupID, BindingID: binding.ID,
			ConnectorID: message.ConnectorID, BotID: message.BotID, ChatType: message.ChatType, ChatID: message.ChatID, SenderID: message.UserID,
		}
		if cmd, recognized := parseWeComRoutineCommand(message.Content); recognized && reminderService != nil && message.ChatType == "group" {
			if mode == integrations.WeComReplyOff {
				return nil
			}
			if err := checkReply(ctx); err != nil {
				return err
			}
			return replyWeComRoutineCommand(ctx, reminderService, conns, peer, cmd, reply)
		}
		content, matched, err := integrations.PrepareWeComInput(binding, message.Content, message.ChatType, message.QuotedContent)
		if err != nil {
			connectors.DebugWeComEvent(ctx, connectors.WeComDebugEvent{Stage: "trigger", Outcome: "invalid_input"})
			return err
		}
		if !matched {
			connectors.DebugWeComEvent(ctx, connectors.WeComDebugEvent{Stage: "trigger", Outcome: "filtered"})
			return nil
		}
		in.Content = content
		in.BindConversation = func(ctx context.Context, turn *domain.Turn) error {
			return conns.BindWeComConversation(ctx, message, peer, turn)
		}
		var turnTools []tooling.Tool
		if reminderService != nil && mode != integrations.WeComReplyOff && strings.TrimSpace(message.Content) != "" {
			in.Instructions += "\n\nThe platform can schedule a future response to this conversation. When the current message explicitly requests a one-time future reminder or reply, call schedule_reminder before starting the final answer. The saved task runs at the requested time and the system sends the response here without another user message."
			if mode == integrations.WeComReplyTool {
				in.Instructions += "\n\nFollow the conditions for channel_reply when scheduling a reminder or proposing a routine. Use channel_reply to send the saved reminder's confirmation or the routine proposal to this chat."
			}
			if message.ChatType == "group" {
				in.Instructions += "\n\nUse schedule_routine only for an explicitly requested new routine. Use the requested five-field cron, or 0 * * * * for a report every hour on the hour. " +
					"For changes to an existing routine, first use list_routines. If the requester has identified a single active or paused routine, call propose_routine_edit with its ID and the revised task content. If the target is unclear, ask the requester to choose. " +
					"This edit keeps the existing schedule. If asked to change timing, explain that timing edits are unavailable. If a proposal returns a confirmation command, tell the requester to mention the bot in this group and send that command."
			}
			turnTools = weComConversationTools(reminderService, conns, peer, func(ctx context.Context) error {
				if err := conns.AuthorizeInbound(ctx, message); err != nil {
					return err
				}
				if err := checkReply(ctx); err != nil {
					return httpx.ErrForbidden
				}
				return nil
			})
		}
		runInbound := func(tools ...tooling.Tool) (*conversations.ChannelTurnResult, error) {
			// A due reminder and a live message share one turn slot in a continuing chat.
			// Retry only before acceptance and release the global executor slot between attempts.
			deadline := time.Now().Add(time.Minute)
			for {
				result, err := threads.RunChannelInbound(ctx, actor, in, tools...)
				if !errors.Is(err, conversations.ErrIntegrationBusy) || in.Context != "external" || time.Now().After(deadline) {
					return result, err
				}
				timer := time.NewTimer(500 * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					return nil, ctx.Err()
				case <-timer.C:
				}
				if err := conns.AuthorizeInbound(ctx, message); err != nil {
					return nil, err
				}
				if err := checkReply(ctx); err != nil {
					return nil, err
				}
			}
		}
		switch mode {
		case integrations.WeComReplyTool:
			tool := conns.BoundReplyTool(message, binding.OutboundInstructions, checkReply, reply)
			_, err = runInbound(append(turnTools, tool)...)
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
				result, err := runInbound(turnTools...)
				if err != nil {
					return "", "", err
				}
				if result.Turn.Status == domain.TurnCancelled {
					return "", "已停止处理这条消息。", nil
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
			_, err = runInbound()
		}
		return err
	})
}
