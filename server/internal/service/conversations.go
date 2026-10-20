package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/provider"
	"github.com/facetivo/facetivo/server/internal/store"
)

// ConversationService owns workbench threads. Access is by ownership, not by
// capability: a thread belongs to the person who started it.
type ConversationService struct {
	store     *store.Store
	providers *ProviderService
}

func NewConversationService(s *store.Store, providers *ProviderService) *ConversationService {
	return &ConversationService{store: s, providers: providers}
}

type CreateConversationInput struct {
	Title           string                 `json:"title"`
	ProviderID      string                 `json:"providerId"`
	ModelID         string                 `json:"modelId"`
	ContextWindow   int                    `json:"contextWindow"`
	ReasoningEffort domain.ReasoningEffort `json:"reasoningEffort"`
	SystemPrompt    string                 `json:"systemPrompt"`
}

type UpdateConversationInput struct {
	Title           *string                 `json:"title"`
	ProviderID      *string                 `json:"providerId"`
	ModelID         *string                 `json:"modelId"`
	ContextWindow   *int                    `json:"contextWindow"`
	ReasoningEffort *domain.ReasoningEffort `json:"reasoningEffort"`
	SystemPrompt    *string                 `json:"systemPrompt"`
	ExpectedVersion int64                   `json:"expectedVersion"`
}

func (s *ConversationService) List(ctx context.Context, actor *domain.User) ([]domain.Conversation, error) {
	return s.store.ListConversations(ctx, actor.ID)
}

func (s *ConversationService) Get(ctx context.Context, actor *domain.User, id string) (*domain.Conversation, error) {
	item, err := s.store.GetConversation(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if item.CreatedBy != actor.ID {
		return nil, httpx.ErrNotFound
	}
	return item, nil
}

func (s *ConversationService) Create(ctx context.Context, actor *domain.User, in CreateConversationInput) (*domain.Conversation, error) {
	if err := requireCapability(ctx, s.store, actor, domain.PermConversationsCreate); err != nil {
		return nil, err
	}

	fields := map[string]string{}
	providerID := strings.TrimSpace(in.ProviderID)
	modelID := strings.TrimSpace(in.ModelID)
	title := strings.TrimSpace(in.Title)
	if providerID == "" {
		fields["providerId"] = "Pick a provider."
	}
	if modelID == "" {
		fields["modelId"] = "Pick a model."
	}
	if title == "" {
		title = "New conversation"
	}
	if !in.ReasoningEffort.Valid() {
		fields["reasoningEffort"] = "Unknown reasoning effort."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	item, err := s.store.CreateConversation(ctx, actor.ID, store.ConversationWrite{
		Title: title, ProviderID: providerID, ModelID: modelID,
		ContextWindow: in.ContextWindow, ReasoningEffort: in.ReasoningEffort,
		SystemPrompt: strings.TrimSpace(in.SystemPrompt),
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil, httpx.ValidationError(map[string]string{"providerId": "That provider no longer exists."})
	}
	return item, err
}

func (s *ConversationService) Update(ctx context.Context, actor *domain.User, id string, in UpdateConversationInput) (*domain.Conversation, error) {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}

	next := store.ConversationWrite{
		Title: current.Title, ProviderID: current.Provider,
		ModelID: current.ModelID, ContextWindow: current.ContextWindow,
		ReasoningEffort: current.ReasoningEffort, SystemPrompt: current.SystemPrompt,
	}
	if in.Title != nil {
		if title := strings.TrimSpace(*in.Title); title != "" {
			next.Title = title
		}
	}
	if in.ProviderID != nil {
		next.ProviderID = strings.TrimSpace(*in.ProviderID)
	}
	if in.ModelID != nil {
		next.ModelID = strings.TrimSpace(*in.ModelID)
	}
	if in.ContextWindow != nil {
		next.ContextWindow = *in.ContextWindow
	}
	if in.ReasoningEffort != nil {
		if !in.ReasoningEffort.Valid() {
			return nil, httpx.ValidationError(map[string]string{
				"reasoningEffort": "Unknown reasoning effort.",
			})
		}
		next.ReasoningEffort = *in.ReasoningEffort
	}
	if in.SystemPrompt != nil {
		next.SystemPrompt = strings.TrimSpace(*in.SystemPrompt)
	}

	version := in.ExpectedVersion
	if version == 0 {
		version = current.Version
	}
	item, err := s.store.UpdateConversation(ctx, id, next, version)
	switch {
	case errors.Is(err, store.ErrConflict):
		return nil, httpx.ErrConflict
	case errors.Is(err, store.ErrNotFound):
		return nil, httpx.ErrNotFound
	case err != nil:
		return nil, err
	}
	return item, nil
}

func (s *ConversationService) Delete(ctx context.Context, actor *domain.User, id string, expectedVersion int64) error {
	if err := requireCapability(ctx, s.store, actor, domain.PermConversationsDelete); err != nil {
		return err
	}
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return err
	}
	if expectedVersion == 0 {
		expectedVersion = current.Version
	}
	err = s.store.DeleteConversation(ctx, id, expectedVersion)
	switch {
	case errors.Is(err, store.ErrConflict):
		return httpx.ErrConflict
	case errors.Is(err, store.ErrNotFound):
		return httpx.ErrNotFound
	case err != nil:
		return err
	}
	return nil
}

func (s *ConversationService) Messages(ctx context.Context, actor *domain.User, id string) ([]domain.Message, error) {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return nil, err
	}
	return s.store.Messages(ctx, id)
}

// A reply is flushed to the database in bursts rather than per delta: a provider
// emits a piece every few dozen milliseconds, and one INSERT each would spend more
// time in PostgreSQL than in the model.
const (
	chunkFlushInterval = 250 * time.Millisecond
	chunkFlushBytes    = 2048
	// How often a writing turn asks whether somebody pressed stop. The client gets a
	// "stopped" answer within half a second, even while the model is still thinking.
	cancelPollInterval = 500 * time.Millisecond
)

// ErrCancelled means the reader asked for the turn to stop. Nothing went wrong.
var ErrCancelled = errors.New("stopped by the reader")

// ErrorCode maps a failure onto the protocol's stable codes (docs/chat-stream.md §8).
func ErrorCode(err error) string {
	if errors.Is(err, ErrCancelled) {
		return "user_cancelled"
	}
	return upstreamCode(err)
}

// Cancel records a stop against whatever is being written in a conversation. The
// writer can live in another process — or, once reads become polling, there may be no
// connection at all — so the request travels through the row rather than this handler.
func (s *ConversationService) Cancel(ctx context.Context, actor *domain.User, conversationID string) error {
	if _, err := s.Get(ctx, actor, conversationID); err != nil {
		return err
	}
	return s.store.RequestCancel(ctx, conversationID)
}

// Send opens a turn, streams the reply into it, and compacts the turn when the
// stream ends.
//
// What the user typed is stored before the upstream call, so a failed provider still
// leaves their question in the transcript. The reply is written while it arrives —
// as chunks — so a dropped connection loses at most one flush instead of the whole
// answer, and the row it lands in was reserved up front, which is what gives the
// stream an id to name itself by.
func (s *ConversationService) Send(ctx context.Context, actor *domain.User, id, text string, emit func(string) error) (*domain.Message, error) {
	conversation, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}

	content := strings.TrimSpace(text)
	if content == "" {
		return nil, httpx.ValidationError(map[string]string{"content": "Say something first."})
	}

	_, assistant, err := s.store.BeginTurn(ctx, domain.Message{
		ConversationID:  id,
		Role:            domain.RoleUser,
		Content:         content,
		ModelID:         conversation.ModelID,
		ReasoningEffort: conversation.ReasoningEffort,
		ContextWindow:   conversation.ContextWindow,
	})
	if err != nil {
		return nil, err
	}

	history, err := s.store.Messages(ctx, id)
	if err != nil {
		return nil, err
	}

	messages := make([]provider.ChatMessage, 0, len(history)+1)
	if conversation.SystemPrompt != "" {
		messages = append(messages, provider.ChatMessage{Role: "system", Content: conversation.SystemPrompt})
	}
	for _, message := range history {
		messages = append(messages, provider.ChatMessage{
			Role:    string(message.Role),
			Content: message.Content,
		})
	}

	providerItem, err := s.providers.Get(ctx, conversation.Provider)
	if err != nil {
		s.discard(ctx, assistant)
		return nil, err
	}
	client, err := s.providers.client(ctx, providerItem)
	if err != nil {
		s.discard(ctx, assistant)
		return nil, err
	}

	var (
		pending   strings.Builder
		chunkSeq  int
		lastFlush = time.Now()
		chunkErr  error
	)
	// The request context is cancelled the moment the client walks away — which is
	// exactly when the text that already arrived still has to be written down. The
	// writes that finish a turn therefore run on a context of their own.
	writeCtx, cancelWrite := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelWrite()

	// The upstream call runs on a context of its own so a stop can end it: a stop
	// arrives as a column, and this is what watches for it — including while the model
	// has not produced a token yet, when no flush would ever look.
	streamCtx, stopStream := context.WithCancel(ctx)
	defer stopStream()
	watchStop := make(chan struct{})
	defer close(watchStop)
	go func() {
		ticker := time.NewTicker(cancelPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-watchStop:
				return
			case <-streamCtx.Done():
				return
			case <-ticker.C:
				if requested, err := s.store.CancelRequested(writeCtx, assistant.ID); err == nil && requested {
					stopStream()
					return
				}
			}
		}
	}()

	// persist writes the text received since the last flush as the next chunk and
	// hands back exactly what it wrote, so the caller can forward the same bytes.
	persist := func() (string, error) {
		if pending.Len() == 0 {
			return "", nil
		}
		text := pending.String()
		chunkSeq++
		if err := s.store.AppendChunk(writeCtx, assistant.ID, chunkSeq, text); err != nil {
			// A duplicate offset means another writer owns this reply.
			return "", err
		}
		pending.Reset()
		lastFlush = time.Now()
		return text, nil
	}

	reply, streamErr := client.Stream(streamCtx, conversation.ModelID, messages, provider.ChatOptions{
		MaxTokens:       maxOutputFor(providerItem, conversation.ModelID),
		ReasoningEffort: string(conversation.ReasoningEffort),
	}, func(delta string) error {
		pending.WriteString(delta)
		if pending.Len() < chunkFlushBytes && time.Since(lastFlush) < chunkFlushInterval {
			return nil
		}
		// The database is the authority: forward the text only once it is stored, and
		// forward precisely what was stored. A reader that reaches the transcript
		// between two flushes therefore sees nothing the browser has not seen.
		stored, err := persist()
		if err != nil {
			return err
		}
		return emit(stored)
	})

	// The tail is stored before the compaction that needs it; telling the client is
	// best effort, because the stream is already over.
	if tail, err := persist(); err != nil {
		chunkErr = err
	} else if tail != "" {
		_ = emit(tail)
	}

	// A stop is not a failure, so it is classified before the stream error: whoever
	// asked for it knows why the stream ended.
	stopped, _ := s.store.CancelRequested(writeCtx, assistant.ID)
	status := domain.MessageComplete
	errorCode := ""
	switch {
	case stopped:
		status = domain.MessagePartial
		errorCode = "user_cancelled"
	case streamErr != nil:
		status = domain.MessagePartial
		errorCode = upstreamCode(streamErr)
	}

	if reply == "" && (streamErr != nil || stopped) {
		// Nothing arrived: drop the reserved row rather than leave an empty reply.
		s.discard(writeCtx, assistant)
		if stopped {
			return nil, ErrCancelled
		}
		return nil, streamErr
	}
	if chunkErr != nil {
		s.discard(writeCtx, assistant)
		return nil, chunkErr
	}

	compacted, err := s.store.CompactMessage(writeCtx, assistant.ID, reply, errorCode, status, assistant.Version)
	if errors.Is(err, store.ErrConflict) {
		// Another writer completed this reply first; its text is the one that counts.
		compacted, err = s.store.GetMessage(writeCtx, assistant.ID)
	}
	if err != nil {
		return nil, err
	}
	_ = s.store.TouchConversation(writeCtx, id)
	if stopped {
		// The text is stored and the client is about to be told so; the stop itself is
		// not an error.
		return compacted, nil
	}
	return compacted, streamErr
}

// discard removes a turn's reply when it never produced text: no assistant row is
// left behind, and the user's message keeps the question they asked.
func (s *ConversationService) discard(ctx context.Context, assistant *domain.Message) {
	_ = s.store.DeleteStreamingMessage(ctx, assistant.ID, assistant.Version)
}

// upstreamCode maps a provider failure onto the protocol's stable code, so a client
// can decide about retrying without reading English.
func upstreamCode(err error) string {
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
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "stream_aborted"
	}
	return "upstream_unavailable"
}

// SweepStaleReplies finishes turns whose writer is gone. It runs off the request path:
// a stream that died leaves a `streaming` row plus its chunks, and this is what turns
// that into a readable partial reply.
func (s *ConversationService) SweepStaleReplies(ctx context.Context, olderThan time.Duration) (int, error) {
	stale, err := s.store.StaleStreamingMessages(ctx, olderThan)
	if err != nil {
		return 0, err
	}

	finished := 0
	for _, message := range stale {
		text, err := s.store.Chunks(ctx, message.ID)
		if err != nil {
			return finished, err
		}
		if text == "" {
			// The writer died before its first flush: there is nothing to keep.
			if err := s.store.DeleteStreamingMessage(ctx, message.ID, message.Version); err != nil &&
				!errors.Is(err, store.ErrConflict) {
				return finished, err
			}
			continue
		}
		// The sweeper has no way to know why the writer stopped, so it records the
		// interruption rather than guessing at a provider error.
		if _, err := s.store.CompactMessage(ctx, message.ID, text, "stream_aborted",
			domain.MessagePartial, message.Version); err != nil {
			if errors.Is(err, store.ErrConflict) {
				continue // the writer came back, or another sweep got here first
			}
			return finished, err
		}
		finished++
	}
	return finished, nil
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
