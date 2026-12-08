package conversations

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/google/uuid"
)

// ErrIntegrationBusy leaves a fixed-context event pending while its conversation has work in flight.
var ErrIntegrationBusy = httpx.NewError(http.StatusConflict, "integration_busy", "The target conversation already has an active turn.")

type IntegrationTurnInput struct {
	TargetType, TargetID, Context, CheckpointID string
	EventID, Content, Instructions, Name, Kind  string
	BindingID, ConnectionID, Locale             string
	ThreadKey                                   string
	Test                                        bool
}

type IntegrationTurnDetail struct {
	Turn      *domain.Turn      `json:"turn"`
	Input     *domain.Message   `json:"input"`
	Output    []domain.Message  `json:"output"`
	ToolCalls []domain.ToolCall `json:"toolCalls"`
}

// IntegrationRun reads a consistent turn, transcript and tool-call view for the owner.
func (s *Service) IntegrationRun(ctx context.Context, actorID, turnID string) (*IntegrationTurnDetail, error) {
	actor, err := s.integrationActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	detail := &IntegrationTurnDetail{Output: []domain.Message{}, ToolCalls: []domain.ToolCall{}}
	err = s.repo.ReadSnapshot(ctx, func(read *store.Repo) error {
		turn, err := read.GetTurn(ctx, turnID)
		if err != nil {
			return err
		}
		thread, err := read.GetConversation(ctx, turn.ConversationID)
		if err != nil {
			return err
		}
		if thread.CreatedBy != actor.ID || thread.ChannelPrivate {
			return httpx.ErrNotFound
		}
		if thread.GroupID != workspace.Group(ctx) {
			return httpx.ErrNotFound
		}
		if err := s.integrationScope(ctx, actor, thread.GroupID); err != nil {
			return err
		}
		detail.Turn = turn
		detail.Input, err = read.GetMessage(ctx, turn.UserMessageID)
		if err != nil {
			return err
		}
		outputs, err := read.TurnMessages(ctx, turnID)
		if err != nil {
			return err
		}
		calls, err := read.TurnTools(ctx, turnID)
		if err != nil {
			return err
		}
		results := map[string]string{}
		for _, message := range outputs {
			switch message.Role {
			case domain.RoleAssistant:
				if message.Content != "" {
					detail.Output = append(detail.Output, message)
				}
			case domain.RoleToolResult:
				results[message.ToolCallID] = message.Content
			}
		}
		for _, call := range calls {
			if call.Result == "" {
				call.Result = results[call.ID]
			}
			detail.ToolCalls = append(detail.ToolCalls, call)
		}
		return nil
	})
	if err != nil {
		return nil, turnError(err)
	}
	return detail, nil
}

type integrationTarget struct {
	agent        *domain.Agent
	conversation *domain.Conversation
	checkpoint   *store.Checkpoint
}

func (s *Service) integrationActor(ctx context.Context, actorID string) (*domain.User, error) {
	actor, err := s.users.Get(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if actor.Status != domain.StatusActive {
		return nil, httpx.ErrForbidden
	}
	return actor, nil
}

func (s *Service) integrationScope(ctx context.Context, actor *domain.User, groupID string) error {
	if groupID == "" {
		return nil
	}
	if s.spaces == nil {
		return httpx.ErrForbidden
	}
	allowed, err := s.spaces.CanSee(ctx, groupID, actor.ID)
	if err != nil {
		return err
	}
	if !allowed {
		return httpx.ErrForbidden
	}
	return nil
}

func (s *Service) integrationTarget(ctx context.Context, actor *domain.User,
	targetType, targetID, checkpointID string) (integrationTarget, error) {
	var target integrationTarget
	if _, err := uuid.Parse(targetID); err != nil {
		return target, httpx.ErrNotFound
	}
	var err error
	var groupID string
	switch targetType {
	case "agent":
		target.agent, err = s.agentFor(ctx, actor, targetID)
		if err == nil {
			groupID = target.agent.GroupID
			if groupID == "" && target.agent.OwnerID != actor.ID {
				return target, httpx.ErrNotFound
			}
		}
	case "conversation":
		target.conversation, err = s.Get(ctx, actor, targetID)
		if err == nil {
			groupID = target.conversation.GroupID
		}
	default:
		return target, httpx.ValidationError(map[string]string{"targetType": "Choose an Agent or conversation."})
	}
	if err != nil {
		return target, err
	}
	if groupID != workspace.Group(ctx) {
		return target, httpx.ErrNotFound
	}
	if err := s.integrationScope(ctx, actor, groupID); err != nil {
		return target, err
	}
	if checkpointID == "" {
		return target, nil
	}
	if _, err := uuid.Parse(checkpointID); err != nil {
		return target, httpx.ErrNotFound
	}
	target.checkpoint, err = s.repo.FindCheckpoint(ctx, actor.ID, checkpointID)
	if err != nil {
		return target, turnError(err)
	}
	if target.checkpoint.Settings.GroupID != groupID ||
		target.agent != nil && target.checkpoint.AgentID != target.agent.ID ||
		target.conversation != nil && target.checkpoint.ConversationID != target.conversation.ID {
		return target, httpx.ErrNotFound
	}
	// Deleting the source Agent revokes its frozen tool and data scope. A conversation created
	// directly with a model has no Agent references, so it remains usable as a checkpoint source.
	if settings := target.checkpoint.Settings; settings.AgentID != "" && target.checkpoint.AgentID == "" {
		return target, httpx.ErrNotFound
	}
	return target, nil
}

func (s *Service) CheckIntegrationTarget(ctx context.Context, actorID, targetType, targetID, checkpointID string) error {
	actor, err := s.integrationActor(ctx, actorID)
	if err != nil {
		return err
	}
	_, err = s.integrationTarget(ctx, actor, targetType, targetID, checkpointID)
	return err
}

func (s *Service) CreateCheckpoint(ctx context.Context, actor *domain.User, conversationID, name string) (*domain.ConversationCheckpoint, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return nil, httpx.ValidationError(map[string]string{"name": "Enter a checkpoint name of at most 120 characters."})
	}
	if _, err := s.integrationTarget(ctx, actor, "conversation", conversationID, ""); err != nil {
		return nil, err
	}
	point, err := s.repo.SaveCheckpoint(ctx, actor.ID, conversationID, name)
	if errors.Is(err, platformdb.ErrConflict) {
		return nil, httpx.NewError(http.StatusConflict, "checkpoint_needs_completed_turn", "Wait for a completed answer before taking a checkpoint.")
	}
	return point, turnError(err)
}

func (s *Service) ListCheckpoints(ctx context.Context, actor *domain.User, conversationID string) ([]domain.ConversationCheckpoint, error) {
	if conversationID != "" {
		if _, err := s.integrationTarget(ctx, actor, "conversation", conversationID, ""); err != nil {
			return nil, err
		}
	}
	return s.repo.ListCheckpoints(ctx, actor.ID, conversationID, workspace.Group(ctx))
}

func validateIntegrationContent(content string) error {
	if strings.TrimSpace(content) == "" || len(content) > 1024*1024 || len(pictureRefs(content)) > 0 {
		return httpx.ValidationError(map[string]string{"content": "Provide a valid plain text message."})
	}
	return nil
}

func (s *Service) triggeredConversation(ctx context.Context, actor *domain.User, target integrationTarget,
	mode, title, locale, runKey string) (*domain.Conversation, error) {
	switch mode {
	case "fixed":
		if target.conversation == nil || target.checkpoint != nil {
			break
		}
		return target.conversation, nil
	case "fresh":
		if target.agent == nil || target.checkpoint != nil {
			break
		}
		return s.create(ctx, actor, CreateConversationInput{AgentID: target.agent.ID, Title: title}, locale, "", runKey, false)
	case "checkpoint":
		if target.checkpoint == nil {
			break
		}
		write := target.checkpoint.Settings
		if write.AgentID != "" {
			if _, err := s.agentFor(ctx, actor, write.AgentID); err != nil {
				return nil, err
			}
		}
		if title != "" {
			write.Title = title
		}
		write.IntegrationRunKey = runKey
		return s.repo.CreateTriggeredConversation(ctx, actor.ID, write, target.checkpoint.Transcript)
	}
	return nil, httpx.ValidationError(map[string]string{"context": "Choose a valid execution context for this target."})
}

// StartIntegration submits an ordinary queued turn. Retries reuse the original conversation
// and turn, and different events on a fixed conversation serialize through the turn fence.
func (s *Service) StartIntegration(ctx context.Context, actorID string, in IntegrationTurnInput) (*TurnSubmission, error) {
	if in.BindingID == "" || in.EventID == "" || len(in.EventID) > 512 || in.Kind == "" {
		return nil, httpx.ValidationError(map[string]string{"source": "Provide a valid integration event."})
	}
	if err := validateIntegrationContent(in.Content); err != nil {
		return nil, err
	}
	actor, err := s.integrationActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	target, err := s.integrationTarget(ctx, actor, in.TargetType, in.TargetID, in.CheckpointID)
	if err != nil {
		return nil, err
	}
	if in.Context == "" {
		switch {
		case in.CheckpointID != "":
			in.Context = "checkpoint"
		case target.conversation != nil:
			in.Context = "fixed"
		default:
			in.Context = "fresh"
		}
	}
	if in.Locale == "" && target.agent != nil {
		in.Locale = target.agent.DefaultLocale
	}
	key := externalKey(actor.ID, in.BindingID, in.EventID)
	var conversation *domain.Conversation
	switch {
	case in.Context == "continuous" && in.Kind == "schedule" && target.agent != nil && target.checkpoint == nil:
		routeKey := externalKey(actor.ID, target.agent.ID, target.agent.GroupID, "schedule", in.BindingID)
		if !in.Test {
			conversation, err = s.externalConversation(ctx, actor, target.agent.ID, in.Name, in.Locale, routeKey, false)
			break
		}
		thread, lookupErr := s.repo.ExternalConversation(ctx, actor.ID, routeKey)
		if errors.Is(lookupErr, platformdb.ErrNotFound) {
			conversation, err = s.triggeredConversation(ctx, actor, target, "fresh", in.Name, in.Locale, key)
		} else if lookupErr != nil {
			err = lookupErr
		} else {
			conversation, err = s.copyIntegrationConversation(ctx, actor, thread, in.Name, key)
		}
	case in.Context == "external" && in.Kind == "webhook" && target.agent != nil && target.checkpoint == nil:
		if in.Test {
			conversation, err = s.triggeredConversation(ctx, actor, target, "fresh", in.Name, in.Locale, key)
			break
		}
		threadKey := strings.TrimSpace(in.ThreadKey)
		if threadKey == "" || len(threadKey) > 200 {
			return nil, httpx.ValidationError(map[string]string{"threadKey": "Provide a stable external conversation key of at most 200 bytes."})
		}
		routeKey := externalKey(actor.ID, target.agent.ID, target.agent.GroupID, in.Kind, in.ConnectionID, in.BindingID, threadKey)
		conversation, err = s.externalConversation(ctx, actor, target.agent.ID, in.Name, in.Locale, routeKey, false)
	case in.Test && in.Context == "fixed" && target.conversation != nil && target.checkpoint == nil:
		conversation, err = s.copyIntegrationConversation(ctx, actor, target.conversation, in.Name, key)
	default:
		conversation, err = s.triggeredConversation(ctx, actor, target, in.Context, in.Name, in.Locale, key)
	}
	if err != nil {
		return nil, err
	}
	source := domain.TurnSource{Kind: in.Kind, ConnectorID: in.ConnectionID, ChannelName: in.Name,
		BindingID: in.BindingID, EventID: in.EventID, CheckpointID: in.CheckpointID, Test: in.Test}
	if target.conversation != nil {
		source.TargetConversationID = target.conversation.ID
	}
	turn, message, err := s.repo.SubmitTriggeredTurn(ctx, conversation.ID, actor.ID, "event:"+key, in.Content, in.Locale, in.Instructions, source)
	if errors.Is(err, store.ErrTurnBusy) {
		return nil, ErrIntegrationBusy
	}
	if err != nil {
		return nil, turnError(err)
	}
	return &TurnSubmission{Turn: turn, Message: message}, nil
}

func (s *Service) copyIntegrationConversation(ctx context.Context, actor *domain.User, source *domain.Conversation, title, key string) (*domain.Conversation, error) {
	snapshot, err := s.repo.DryRunCheckpoint(ctx, source)
	if err != nil {
		return nil, turnError(err)
	}
	write := snapshot.Settings
	write.IntegrationRunKey = key
	if title != "" {
		write.Title = title
	}
	conversation, err := s.repo.CreateTriggeredConversation(ctx, actor.ID, write, snapshot.Transcript)
	return conversation, turnError(err)
}
