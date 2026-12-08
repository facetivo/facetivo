package conversations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// InboundTurnInput comes from an authenticated adapter. The caller supplies the resolved actor
// and any turn-specific outbound tools. None of the routing identifiers can be chosen by a model.
type InboundTurnInput struct {
	ConnectorID, ConnectorName, ChannelKind string
	ChatType, ChatID, SenderID, EventID     string
	AgentID, Content, Locale                string
	BindingID, ConversationID, CheckpointID string
	Context, Instructions                   string
	// SourcePeerKey identifies the admitted peer. ConversationKey selects a continuing thread.
	// The channel adapter scopes both keys before it calls the inbound runner.
	SourcePeerKey, ConversationKey string
	ChannelPrivate                 bool
	Test                           bool
	ReplyWithAssistant             bool
	OnAccepted                     func()
	OnAnswerDelta                  func(string)
	OnTurn                         func(string, func(context.Context) (bool, error))
	BindConversation               func(context.Context, *domain.Turn) error
}

type ChannelTurnResult struct {
	*TurnSubmission
	AssistantReply string `json:"-"`
}

func externalKey(fields ...string) string {
	data, _ := json.Marshal(fields)
	key := sha256.Sum256(data)
	return hex.EncodeToString(key[:])
}

func (s *Service) externalConversation(ctx context.Context, actor *domain.User, agentID, title, locale, key string, channelPrivate bool) (*domain.Conversation, error) {
	thread, err := s.repo.ExternalConversation(ctx, actor.ID, key)
	if errors.Is(err, platformdb.ErrNotFound) {
		return s.create(ctx, actor, CreateConversationInput{AgentID: agentID, Title: title}, locale, key, "", channelPrivate)
	}
	return thread, err
}

func (s *Service) RunInbound(ctx context.Context, actor *domain.User, in InboundTurnInput, tools ...tooling.Tool) error {
	_, err := s.RunChannelInbound(ctx, actor, in, tools...)
	return err
}

// RunChannelInbound accepts a fenced turn and runs it on the process holding the live reply
// handle. After acceptance, execution errors belong to the persisted turn.
func (s *Service) RunChannelInbound(ctx context.Context, actor *domain.User, in InboundTurnInput, tools ...tooling.Tool) (*ChannelTurnResult, error) {
	if actor == nil || actor.Status != domain.StatusActive {
		return nil, httpx.ErrForbidden
	}
	if in.ConnectorID == "" || in.ChannelKind == "" || in.ChatType == "" || in.ChatID == "" ||
		in.SenderID == "" || in.EventID == "" || len(in.EventID) > 512 || (in.AgentID == "") == (in.ConversationID == "") {
		return nil, httpx.ValidationError(map[string]string{"source": "Provide a valid inbound channel and event."})
	}
	if in.ChannelPrivate {
		if in.Context == "" {
			in.Context = "fresh"
		}
		if in.AgentID == "" || in.CheckpointID != "" || (in.Context != "fresh" && in.Context != "external") ||
			(in.Context == "external" && in.ConversationKey == "") {
			return nil, httpx.ValidationError(map[string]string{"context": "Choose a new or continuing private channel conversation with an Agent."})
		}
	}
	if err := validateIntegrationContent(in.Content); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case s.executorSlots <- struct{}{}:
		defer func() { <-s.executorSlots }()
	}
	targetType, targetID := "agent", in.AgentID
	if in.ConversationID != "" {
		targetType, targetID = "conversation", in.ConversationID
	}
	target, err := s.integrationTarget(ctx, actor, targetType, targetID, in.CheckpointID)
	if err != nil {
		return nil, err
	}
	if in.Locale == "" && target.agent != nil {
		in.Locale = target.agent.DefaultLocale
	}
	if in.Context == "" {
		switch {
		case in.CheckpointID != "":
			in.Context = "checkpoint"
		case in.ConversationID != "":
			in.Context = "fixed"
		default:
			in.Context = "external"
		}
	}
	eventKey := externalKey(actor.ID, in.BindingID, in.ConnectorID, in.EventID)
	clientKey := "inbound:" + eventKey
	if in.BindingID == "" {
		clientKey = "inbound:" + externalKey(in.EventID)
	}
	var conversation *domain.Conversation
	private := in.ChannelPrivate && !in.Test
	switch {
	case in.Context == "external" && target.agent != nil && target.checkpoint == nil:
		key := in.ConversationKey
		if key == "" {
			// By default each sender has their own thread, even in a shared chat.
			key = externalKey(actor.ID, target.agent.ID, target.agent.GroupID, in.ChannelKind, in.ConnectorID, in.ChatType, in.ChatID, in.SenderID)
			if in.BindingID != "" {
				key = externalKey(key, in.BindingID)
			}
		}
		conversation, err = s.externalConversation(ctx, actor, in.AgentID, in.ConnectorName, in.Locale, key, private)
	case in.Context == "fresh" && in.ChannelPrivate:
		conversation, err = s.create(ctx, actor, CreateConversationInput{AgentID: in.AgentID, Title: in.ConnectorName}, in.Locale, "", eventKey, private)
	default:
		conversation, err = s.triggeredConversation(ctx, actor, target, in.Context, in.ConnectorName, in.Locale, eventKey)
	}
	if err != nil {
		return nil, err
	}
	source := domain.TurnSource{Kind: in.ChannelKind, ConnectorID: in.ConnectorID, ChannelName: in.ConnectorName, ChatType: in.ChatType,
		BindingID: in.BindingID, EventID: in.EventID, CheckpointID: in.CheckpointID, Test: in.Test, TargetConversationID: in.ConversationID}
	if !in.Test {
		source.PeerKey = in.SourcePeerKey
	}
	var fixedPeerKey string
	if in.Context == "fixed" {
		fixedPeerKey = externalKey(in.ChannelKind, in.ConnectorID, in.ChatType, in.ChatID, in.SenderID)
	}
	turn, message, err := s.repo.SubmitChannelInbound(ctx, conversation.ID, actor.ID, clientKey, in.Content, in.Locale, in.Instructions, source, fixedPeerKey)
	if errors.Is(err, store.ErrTurnBusy) {
		return nil, ErrIntegrationBusy
	}
	if err != nil {
		return nil, turnError(err)
	}
	var assistantReply string
	if turn.LeaseToken != "" {
		if in.BindConversation != nil && !in.Test {
			if err := in.BindConversation(store.WithTurnLease(ctx, turn), turn); err != nil {
				finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				defer cancel()
				if finishErr := s.repo.FinishTurn(finish, turn, domain.TurnFailed, "channel_binding_failed", ""); finishErr != nil {
					return nil, errors.Join(err, finishErr)
				}
				return nil, err
			}
		}
		runCtx := ctx
		if in.Test {
			tools = nil
		} else if in.OnTurn != nil {
			accepted := turn
			in.OnTurn(accepted.ID, func(ctx context.Context) (bool, error) {
				current, err := s.repo.CancelTurn(ctx, accepted)
				if err != nil {
					return false, turnError(err)
				}
				return current.CancelRequestedAt != nil, nil
			})
		}
		if !in.Test && in.ReplyWithAssistant {
			if in.OnAccepted != nil {
				in.OnAccepted()
			}
			if in.OnAnswerDelta != nil {
				runCtx = context.WithValue(ctx, answerDeltaKey{}, in.OnAnswerDelta)
			}
		}
		s.executeTurn(runCtx, turn, tools...)
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if current, err := s.repo.GetTurn(readCtx, turn.ID); err == nil {
			turn = current
		}
		if in.ReplyWithAssistant && !in.Test && turn.Status == domain.TurnCompleted {
			// An earlier model step may have written text before calling a tool.
			assistantReply, err = s.repo.FinalAssistantReply(readCtx, turn.ID, turn.StepIndex)
			if err != nil {
				slog.WarnContext(ctx, "could not read final assistant reply", "turn_id", turn.ID, "error", err)
			}
			if strings.TrimSpace(assistantReply) == "" {
				assistantReply = ""
			}
		}
	}
	return &ChannelTurnResult{TurnSubmission: &TurnSubmission{Turn: turn, Message: message}, AssistantReply: assistantReply}, nil
}

// WithChannelTools resolves configured destinations for the current conversation and event.
func (s *Service) WithChannelTools(resolve func(context.Context, *domain.User, *domain.Conversation, *domain.TurnSource) ([]tooling.Tool, error)) *Service {
	s.channelTools = resolve
	return s
}
