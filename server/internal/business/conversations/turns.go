package conversations

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type SubmitTurnInput struct {
	ClientMessageID string `json:"clientMessageId"`
	Content         string `json:"content"`
	// The pictures a turn carries are in the text, as `[img:<id>]` where each one sits. There is no
	// second list: the message says what it contains, and a copy beside it could only disagree.
	BriefIDs []string `json:"briefIds,omitempty"`
}

// maxPictures is what one turn may carry. Four is a paragraph with illustrations; more is a gallery
// the model was not asked to look at, and it costs the window either way.
const maxPictures = 4

type TurnSubmission struct {
	Turn    *domain.Turn    `json:"turn"`
	Message *domain.Message `json:"message"`
}
type ConversationSnapshot struct {
	Conversation *domain.Conversation `json:"conversation"`
	Items        []domain.Message     `json:"items"`
	Tools        []domain.ToolCall    `json:"tools"`
	Turn         *domain.Turn         `json:"turn"`
	Pending      *tooling.Await       `json:"pending"`
	Context      *ContextUsage        `json:"context"`
	Cursor       int64                `json:"cursor"`
}

func turnError(err error) error {
	switch {
	case errors.Is(err, platformdb.ErrConflict), errors.Is(err, platformdb.ErrLeaseLost):
		return httpx.NewError(http.StatusConflict, "turn_conflict", "The turn or interaction conflicts with current state.")
	case errors.Is(err, platformdb.ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, store.ErrResync):
		return httpx.NewError(http.StatusConflict, "resync_required", "Reload the conversation snapshot and reconnect using its cursor.")
	default:
		return httpx.PublicError(err)
	}
}
func (s *Service) SubmitTurn(ctx context.Context, actor *domain.User, cid string, in SubmitTurnInput, locale string) (*TurnSubmission, error) {
	conversation, err := s.Get(ctx, actor, cid)
	if err != nil {
		return nil, err
	}
	fields := map[string]string{}
	if strings.TrimSpace(in.ClientMessageID) == "" || len(in.ClientMessageID) > 200 {
		fields["clientMessageId"] = "Provide a stable identifier of at most 200 bytes."
	}
	// A turn is words, or a picture with a sentence about it — never neither.
	if strings.TrimSpace(withoutPictures(in.Content)) == "" && len(pictureRefs(in.Content)) == 0 {
		fields["content"] = "Say something first."
	}
	if len(in.Content) > 1024*1024 {
		fields["content"] = "Message is too large."
	}
	if len(pictureRefs(in.Content)) > maxPictures {
		fields["content"] = fmt.Sprintf("At most %d pictures in one message.", maxPictures)
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	briefIDs, err := normalizeBriefIDs(in.BriefIDs)
	if err != nil {
		return nil, err
	}
	if len(briefIDs) > 0 {
		// Replaying an accepted request returns the same turn even after the Brief was edited or
		// unpublished. Execution independently validates whether its evidence can still be used.
		turn, message, err := s.repo.SubmittedTurn(ctx, cid, in.ClientMessageID)
		if err == nil {
			if message.Content != in.Content || !sameBriefIDs(message.Briefs, briefIDs) {
				return nil, turnError(platformdb.ErrConflict)
			}
			return &TurnSubmission{turn, message}, nil
		}
		if !errors.Is(err, platformdb.ErrNotFound) {
			return nil, turnError(err)
		}
	}
	// The references are checked here and not kept: what a turn says is the row, and the pictures are
	// objects that were put away before it was written. A refusal now is an error somebody can act on;
	// a reference that turns out to be unreadable later is a missing picture in a reply.
	if err := s.readable(ctx, actor, conversation, in.Content); err != nil {
		return nil, err
	}
	evidence, err := s.resolveBriefs(ctx, actor, conversation, briefIDs)
	if err != nil {
		return nil, err
	}
	t, m, err := s.repo.SubmitTurn(ctx, cid, actor.ID, in.ClientMessageID, in.Content, locale, evidence)
	if err != nil {
		return nil, turnError(err)
	}
	return &TurnSubmission{t, m}, nil
}

// readable refuses a message that points at a picture this person cannot read.
//
// Nothing is stored from this: the ids are already in the text, and they are read again, with the
// same permission check, when the turn is sent to a model.
func (s *Service) readable(ctx context.Context, actor *domain.User,
	conversation *domain.Conversation, content string) error {
	refs := pictureRefs(content)
	if len(refs) == 0 {
		return nil
	}
	// The model that will read this decides first: a picture sent to a model that does not look at
	// pictures is a turn the endpoint rejects, and a message nobody can explain later.
	if !s.sees(ctx, conversation) {
		return httpx.NewError(http.StatusBadRequest, "invalid_input",
			"This model does not read pictures. Pick one that does.")
	}
	if s.pictures == nil {
		return httpx.NewError(http.StatusBadRequest, "invalid_input", "This deployment does not accept pictures.")
	}
	for _, id := range refs {
		item, err := s.pictures.Get(ctx, actor, id)
		if err != nil {
			return httpx.NewError(http.StatusBadRequest, "invalid_input", "One of the pictures could not be read.")
		}
		if !strings.HasPrefix(item.ContentType, "image/") {
			return httpx.NewError(http.StatusBadRequest, "invalid_input", "Only pictures can be attached to a message.")
		}
	}
	return nil
}

// sees reports whether the conversation's model takes pictures at all.
//
// A deployment with no providers service is one of the tests, and a test that asks about pictures is
// a test that already decided: it is let through.
func (s *Service) sees(ctx context.Context, conversation *domain.Conversation) bool {
	if s.providers == nil || conversation.Provider == "" {
		return true
	}
	provider, err := s.providers.Get(ctx, conversation.Provider)
	if err != nil {
		return true
	}
	for _, model := range provider.Models {
		if model.ID == conversation.ModelID {
			return model.Vision
		}
	}
	return true
}

func (s *Service) Snapshot(ctx context.Context, actor *domain.User, cid string) (*ConversationSnapshot, error) {
	var snapshot ConversationSnapshot
	err := s.repo.ReadSnapshot(ctx, func(read *store.Repo) error {
		// Only the conversation's own rows have to come from this one transaction: the assembly is a
		// column on the conversation, so it is read here, while the preset texts it names are the
		// library's and are read from the service as usual.
		local := *s
		local.repo = read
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
func (s *Service) Events(ctx context.Context, actor *domain.User, cid string, after int64) ([]domain.StoredEvent, error) {
	if _, err := s.Get(ctx, actor, cid); err != nil {
		return nil, err
	}
	events, err := s.repo.ConversationEvents(ctx, cid, after)
	return events, turnError(err)
}

// Follow is Events plus the one fact a stream needs to end itself: whether anything is still being
// written. One call, because the stream asks every quarter second and a conversation that has
// finished has no business holding a connection open.
func (s *Service) Follow(ctx context.Context, actor *domain.User, cid string, after int64) ([]domain.StoredEvent, bool, error) {
	if _, err := s.Get(ctx, actor, cid); err != nil {
		return nil, false, err
	}
	active, err := s.repo.HasActiveTurn(ctx, cid)
	if err != nil {
		return nil, false, turnError(err)
	}
	events, err := s.repo.ConversationEvents(ctx, cid, after)
	return events, active, turnError(err)
}

func (s *Service) CancelTurn(ctx context.Context, actor *domain.User, id string) (*domain.Turn, error) {
	t, err := s.repo.GetTurn(ctx, id)
	if err != nil {
		return nil, turnError(err)
	}
	if _, err := s.Get(ctx, actor, t.ConversationID); err != nil {
		return nil, err
	}
	t, err = s.repo.CancelTurn(ctx, t)
	return t, turnError(err)
}
func (s *Service) RespondInteraction(ctx context.Context, actor *domain.User, id string, in store.RespondInput) (*domain.Turn, error) {
	call, err := s.repo.GetToolCall(ctx, id)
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
		if in.Action != "skip" {
			return nil, httpx.NewError(http.StatusConflict, "turn_conflict", "The authorization can only be completed in the connected service or skipped.")
		}
		if _, _, err := s.oauthInteraction(ctx, actor, call.ID, in.ExpectedVersion); err != nil {
			return nil, err
		}
	}
	t, err := s.repo.RespondInteraction(ctx, call, in)
	return t, turnError(err)
}

func (s *Service) RunExecutor(ctx context.Context) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	var workers sync.WaitGroup
	defer workers.Wait()
	for {
		if err := s.repo.InterruptExpiredTurns(ctx); err != nil && ctx.Err() == nil {
			slog.Error("could not interrupt expired turns", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case s.executorSlots <- struct{}{}:
			turn, err := s.repo.ClaimTurn(ctx)
			if err != nil || turn == nil {
				<-s.executorSlots
				if err != nil && ctx.Err() == nil {
					slog.Error("could not claim turn", "error", err)
				}
			} else {
				workers.Add(1)
				go func() { defer workers.Done(); defer func() { <-s.executorSlots }(); s.executeTurn(ctx, turn) }()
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
func (s *Service) executeTurn(parent context.Context, turn *domain.Turn, turnTools ...tooling.Tool) {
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
				stopped, err := s.repo.HeartbeatTurn(beat, turn)
				finish()
				if stopped || err != nil {
					cancel()
					return
				}
			}
		}
	}()
	err := s.executeSteps(ctx, turn, turnTools...)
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
		slog.Warn("turn failed", "turnId", turn.ID, "error", err)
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
	if err := s.repo.FinishTurn(finish, turn, status, code, message); err != nil {
		slog.Warn("could not settle turn; awaiting lease cleanup", "turnId", turn.ID, "error", err)
	}
}
func (s *Service) emitContext(ctx context.Context, cid string) error {
	conversation, err := s.repo.GetConversation(ctx, cid)
	if err != nil {
		return err
	}
	if conversation.ChannelPrivate {
		return nil
	}
	actor, err := s.users.Get(ctx, conversation.CreatedBy)
	if err != nil {
		return err
	}
	usage, err := s.ContextUsage(ctx, actor, cid)
	if err != nil {
		return err
	}
	return s.repo.EmitContext(ctx, cid, usage)
}

func (s *Service) executeSteps(ctx context.Context, turn *domain.Turn, turnTools ...tooling.Tool) error {
	actor, err := s.users.Get(ctx, turn.ActorID)
	if err != nil {
		return err
	}
	if actor.Status != domain.StatusActive {
		return httpx.ErrForbidden
	}
	conversation, err := s.ownedConversation(ctx, actor, turn.ConversationID)
	if err != nil {
		return err
	}
	if turn.Source != nil {
		if err := s.integrationScope(ctx, actor, conversation.GroupID); err != nil {
			return err
		}
	}
	reminder := turn.Source != nil && turn.Source.ReminderID != ""
	if reminder {
		if err := s.prepareReminderTurn(ctx, actor, conversation, turn.Source); err != nil {
			return err
		}
	}
	message, err := s.repo.GetMessage(ctx, turn.UserMessageID)
	if err != nil {
		return err
	}
	if turn.StepIndex == 0 && !conversation.ChannelPrivate {
		s.nameInBackground(ctx, conversation, message.Content)
	}
	item, err := s.providers.Get(ctx, conversation.Provider)
	if err != nil {
		return err
	}
	client, err := s.providers.Client(ctx, item)
	if err != nil {
		return err
	}
	// The source may add a callback reply alongside ordinary declared destinations.
	if s.channelTools != nil && !reminder && (turn.Source == nil || !turn.Source.Test) {
		configured, err := s.channelTools(ctx, actor, conversation, turn.Source)
		if err != nil {
			return err
		}
		turnTools = append(turnTools, configured...)
	}
	rt, err := s.newRuntime(ctx, conversation, actor, turn, turnTools)
	if err != nil {
		return err
	}
	if turn.Source != nil || len(turnTools) > 0 {
		provided := make([]domain.ToolSpec, 0, len(turnTools))
		for _, tool := range turnTools {
			spec := rt.Schemas[tool.Name()]
			if channel, ok := tool.(interface{ DestinationNames() map[string]string }); ok {
				spec.DestinationNames = channel.DestinationNames()
			}
			provided = append(provided, spec)
		}
		if err := s.repo.SaveChannelTools(ctx, turn.ID, provided); err != nil {
			return err
		}
	}
	if turn.StepIndex > 0 && turn.Source == nil {
		if err := s.resumeOAuthCall(ctx, turn, rt); err != nil {
			return err
		}
	}
	_, err = s.runSteps(ctx, conversation, client, provider.ChatOptions{
		MaxTokens: maxOutputFor(item, conversation.ModelID), ReasoningEffort: string(conversation.ReasoningEffort),
	}, rt)
	return err
}
