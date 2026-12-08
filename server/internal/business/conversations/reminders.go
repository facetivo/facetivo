package conversations

import (
	"context"
	"errors"
	"slices"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
)

const reminderInstructions = `This turn is a reminder the user requested earlier in this conversation. The latest user message is the saved task. If it calls for data, read it using fresh queries and leave the data unchanged. Use prior conversation only to understand references and compare results. State any inability to get new data. Address the user in your final answer and leave delivery to the system. Do not schedule another reminder.`

type ReminderTurn struct {
	ID, ConversationID, Task, Locale string
}

func (s *Service) WithReminderAuthorization(authorize func(context.Context, string, string) error) {
	s.reminderAccess = authorize
}

func (s *Service) SubmitReminder(ctx context.Context, in ReminderTurn) (string, error) {
	if err := validateIntegrationContent(in.Task); err != nil {
		return "", err
	}
	if s.reminderAccess == nil {
		return "", httpx.ErrForbidden
	}
	if err := s.reminderAccess(ctx, in.ID, in.ConversationID); err != nil {
		return "", err
	}
	thread, err := s.repo.GetConversation(ctx, in.ConversationID)
	if err != nil {
		return "", turnError(err)
	}
	actor, err := s.integrationActor(ctx, thread.CreatedBy)
	if err != nil {
		return "", err
	}
	if err := s.integrationScope(ctx, actor, thread.GroupID); err != nil {
		return "", err
	}
	source := domain.TurnSource{Kind: "reminder", ReminderID: in.ID}
	turn, _, err := s.repo.SubmitConversationReply(ctx, thread.ID, actor.ID, "reminder:"+in.ID, in.Task, in.Locale, reminderInstructions, source)
	if errors.Is(err, store.ErrTurnBusy) {
		return "", ErrIntegrationBusy
	}
	if err != nil {
		return "", turnError(err)
	}
	return turn.ID, nil
}

func (s *Service) ChannelFinalReply(ctx context.Context, turnID string, step int) (string, error) {
	return s.repo.FinalAssistantReply(ctx, turnID, step)
}

func (s *Service) ReminderFinished(ctx context.Context, reminderID, turnID string) (bool, error) {
	turn, err := s.repo.GetTurn(ctx, turnID)
	if err != nil {
		return false, turnError(err)
	}
	if reminderID == "" || turn.Source == nil || turn.Source.ReminderID != reminderID {
		return false, httpx.ErrNotFound
	}
	switch turn.Status {
	case domain.TurnQueued, domain.TurnRunning, domain.TurnWaiting:
		return false, nil
	case domain.TurnCompleted:
		return true, nil
	default:
		return true, errors.New("the reminder turn did not complete")
	}
}

func (s *Service) prepareReminderTurn(ctx context.Context, actor *domain.User, thread *domain.Conversation, source *domain.TurnSource) error {
	if s.reminderAccess == nil || source.Test {
		return httpx.ErrForbidden
	}
	if err := s.reminderAccess(ctx, source.ReminderID, thread.ID); err != nil {
		return err
	}
	if thread.AgentID == "" {
		return nil
	}
	target, err := s.integrationTarget(workspace.WithGroup(ctx, thread.GroupID), actor, "agent", thread.AgentID, "")
	if err != nil {
		return err
	}
	thread.Tools = reminderToolIntersection(thread.Tools, target.agent.Tools)
	thread.ExternalTools = slices.DeleteFunc(slices.Clone(thread.ExternalTools), func(name string) bool {
		return !slices.Contains(target.agent.ExternalTools, name)
	})
	return nil
}

func reminderToolIntersection(stored, current []string) []string {
	if current == nil {
		return stored
	}
	if stored == nil {
		return current
	}
	return slices.DeleteFunc(slices.Clone(stored), func(name string) bool { return !slices.Contains(current, name) })
}
