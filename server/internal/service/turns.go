package service

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/facetivo/facetivo/server/internal/agent"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/provider"
	"github.com/facetivo/facetivo/server/internal/store"
)

type SubmitTurnInput struct {
	ClientMessageID string `json:"clientMessageId"`
	Content         string `json:"content"`
}
type TurnSubmission struct {
	Turn    *domain.Turn    `json:"turn"`
	Message *domain.Message `json:"message"`
}
type ConversationSnapshot struct {
	Conversation *domain.Conversation `json:"conversation"`
	Items        []domain.Message     `json:"items"`
	Tools        []domain.ToolCall    `json:"tools"`
	Turn         *domain.Turn         `json:"turn"`
	Pending      *agent.Await         `json:"pending"`
	Context      *ContextUsage        `json:"context"`
	Cursor       int64                `json:"cursor"`
}

func turnError(err error) error {
	switch {
	case errors.Is(err, store.ErrConflict), errors.Is(err, store.ErrLeaseLost):
		return httpx.NewError(http.StatusConflict, "turn_conflict", "The turn or interaction conflicts with current state.")
	case errors.Is(err, store.ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, store.ErrResync):
		return httpx.NewError(http.StatusConflict, "resync_required", "Reload the conversation snapshot and reconnect using its cursor.")
	default:
		return httpx.PublicError(err)
	}
}
func (s *ConversationService) SubmitTurn(ctx context.Context, actor *domain.User, cid string, in SubmitTurnInput, locale string) (*TurnSubmission, error) {
	if _, err := s.Get(ctx, actor, cid); err != nil {
		return nil, err
	}
	fields := map[string]string{}
	if strings.TrimSpace(in.ClientMessageID) == "" || len(in.ClientMessageID) > 200 {
		fields["clientMessageId"] = "Provide a stable identifier of at most 200 bytes."
	}
	if strings.TrimSpace(in.Content) == "" {
		fields["content"] = "Say something first."
	}
	if len(in.Content) > 1024*1024 {
		fields["content"] = "Message is too large."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	t, m, err := s.store.SubmitTurn(ctx, cid, actor.ID, in.ClientMessageID, in.Content, locale)
	if err != nil {
		return nil, turnError(err)
	}
	return &TurnSubmission{t, m}, nil
}
func (s *ConversationService) Snapshot(ctx context.Context, actor *domain.User, cid string) (*ConversationSnapshot, error) {
	var snapshot ConversationSnapshot
	err := s.store.ReadSnapshot(ctx, func(read *store.Store) error {
		local := *s
		local.store = read
		if s.presets != nil {
			local.presets = NewPresetService(read)
		}
		var err error
		snapshot.Conversation, err = local.Get(ctx, actor, cid)
		if err != nil {
			return err
		}
		snapshot.Items, err = read.SnapshotMessages(ctx, cid)
		if err != nil {
			return err
		}
		snapshot.Tools, err = read.ConversationTools(ctx, cid)
		if err != nil {
			return err
		}
		for index := range snapshot.Tools {
			if snapshot.Tools[index].Status != domain.ToolAwaiting {
				snapshot.Tools[index].Result = ""
			}
		}
		snapshot.Turn, err = read.LatestTurn(ctx, cid)
		if err != nil {
			return err
		}
		snapshot.Pending, err = local.PendingQuestion(ctx, actor, cid)
		if err != nil {
			return err
		}
		snapshot.Context, err = local.ContextUsage(ctx, actor, cid)
		if err != nil {
			return err
		}
		snapshot.Cursor, err = read.ConversationCursor(ctx, cid)
		return err
	})
	if err != nil {
		return nil, turnError(err)
	}
	return &snapshot, nil
}
func (s *ConversationService) Events(ctx context.Context, actor *domain.User, cid string, after int64) ([]domain.StoredEvent, error) {
	if _, err := s.Get(ctx, actor, cid); err != nil {
		return nil, err
	}
	events, err := s.store.ConversationEvents(ctx, cid, after)
	return events, turnError(err)
}
func (s *ConversationService) CancelTurn(ctx context.Context, actor *domain.User, id string) (*domain.Turn, error) {
	t, err := s.store.GetTurn(ctx, id)
	if err != nil {
		return nil, turnError(err)
	}
	if _, err := s.Get(ctx, actor, t.ConversationID); err != nil {
		return nil, err
	}
	t, err = s.store.CancelTurn(ctx, t)
	return t, turnError(err)
}
func (s *ConversationService) RespondInteraction(ctx context.Context, actor *domain.User, id string, in store.RespondInput) (*domain.Turn, error) {
	call, err := s.store.GetToolCall(ctx, id)
	if err != nil {
		return nil, turnError(err)
	}
	if _, err := s.Get(ctx, actor, call.ConversationID); err != nil {
		return nil, err
	}
	fields := map[string]string{}
	if strings.TrimSpace(in.RequestID) == "" || len(in.RequestID) > 200 {
		fields["requestId"] = "Provide a stable request identifier."
	}
	if in.ExpectedVersion < 1 {
		fields["expectedVersion"] = "Provide the interaction version."
	}
	if in.Action != "answer" && in.Action != "skip" {
		fields["action"] = "Choose answer or skip."
	}
	if in.Action == "answer" && (in.Content == nil || strings.TrimSpace(*in.Content) == "") {
		fields["content"] = "Provide an answer."
	}
	if in.Content != nil && len(*in.Content) > 1024*1024 {
		fields["content"] = "Answer is too large."
	}
	if in.Action == "skip" && in.Content != nil {
		fields["content"] = "Skip does not accept content."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	if call.Name != "ask_user" {
		return nil, httpx.NewError(http.StatusConflict, "turn_conflict", "This tool is not an interaction.")
	}
	t, err := s.store.RespondInteraction(ctx, call, in)
	return t, turnError(err)
}

func (s *ConversationService) RunExecutor(ctx context.Context) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	slots := make(chan struct{}, 4)
	var workers sync.WaitGroup
	defer workers.Wait()
	for {
		if err := s.store.InterruptExpiredTurns(ctx); err != nil && ctx.Err() == nil {
			slog.Error("could not interrupt expired turns", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case slots <- struct{}{}:
			turn, err := s.store.ClaimTurn(ctx)
			if err != nil || turn == nil {
				<-slots
				if err != nil && ctx.Err() == nil {
					slog.Error("could not claim turn", "error", err)
				}
			} else {
				workers.Add(1)
				go func() { defer workers.Done(); defer func() { <-slots }(); s.executeTurn(ctx, turn) }()
			}
		default:
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (s *ConversationService) executeTurn(parent context.Context, turn *domain.Turn) {
	ctx, cancel := context.WithCancel(store.WithTurnLease(parent, turn))
	defer cancel()
	done := make(chan struct{})
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(cancelPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				beat, finish := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				stopped, err := s.store.HeartbeatTurn(beat, turn)
				finish()
				if stopped || err != nil {
					cancel()
					return
				}
			}
		}
	}()
	err := s.executeSteps(ctx, turn)
	close(done)
	<-heartbeatDone
	status := domain.TurnCompleted
	code, message := "", ""
	switch {
	case errors.Is(err, ErrAwaitingInput):
		status = domain.TurnWaiting
	case errors.Is(err, ErrCancelled):
		status = domain.TurnCancelled
		code = "user_cancelled"
	case err != nil:
		status = domain.TurnFailed
		public := httpx.PublicError(err)
		code = ErrorCode(public)
		message = public.Error()
	}
	if parent.Err() != nil {
		status = domain.TurnInterrupted
		code = "process_stopped"
		message = ""
	}
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	if err := s.store.FinishTurn(finish, turn, status, code, message); err != nil {
		slog.Warn("could not settle turn; awaiting lease cleanup", "turnId", turn.ID, "error", err)
	}
}
func (s *ConversationService) emitContext(ctx context.Context, cid string) error {
	conversation, err := s.store.GetConversation(ctx, cid)
	if err != nil {
		return err
	}
	actor, err := s.store.GetByID(ctx, conversation.CreatedBy)
	if err != nil {
		return err
	}
	usage, err := s.ContextUsage(ctx, actor, cid)
	if err != nil {
		return err
	}
	return s.store.EmitContext(ctx, cid, usage)
}

func (s *ConversationService) executeSteps(ctx context.Context, turn *domain.Turn) error {
	actor, err := s.store.GetByID(ctx, turn.ActorID)
	if err != nil {
		return err
	}
	if actor.Status != domain.StatusActive {
		return httpx.ErrForbidden
	}
	conversation, err := s.Get(ctx, actor, turn.ConversationID)
	if err != nil {
		return err
	}
	message, err := s.store.GetMessage(ctx, turn.UserMessageID)
	if err != nil {
		return err
	}
	if turn.StepIndex == 0 {
		s.nameConversation(ctx, conversation, message.Content)
	}
	item, err := s.providers.Get(ctx, conversation.Provider)
	if err != nil {
		return err
	}
	client, err := s.providers.client(ctx, item)
	if err != nil {
		return err
	}
	rt, err := s.newRuntime(ctx, conversation, actor, turn.Locale)
	if err != nil {
		return err
	}
	_, err = s.runSteps(ctx, conversation, client, provider.ChatOptions{
		MaxTokens: maxOutputFor(item, conversation.ModelID), ReasoningEffort: string(conversation.ReasoningEffort),
	}, rt, nil)
	return err
}
