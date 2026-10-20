package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/agent"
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
	tools     *ToolRegistry
}

func NewConversationService(s *store.Store, providers *ProviderService) *ConversationService {
	// Asking and reading a schema are the two tools a run needs before it can do anything
	// else, so they are offered from the start; everything else waits to be read. Right now
	// nothing is deferred — the first tool that is will find the mechanism ready.
	always := []string{"ask_user", "tool_schema"}
	return &ConversationService{
		store:     s,
		providers: providers,
		tools:     NewToolRegistry(always, agent.NewAskTool(), NewToolSchemaTool()),
	}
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

// A page of the history, and where the next one starts. The cursor is the last id on this
// page: asking for "after this" cannot skip or repeat a row when something is touched
// underneath the reader.
const (
	defaultPageSize = 30
	maxPageSize     = 100
)

func (s *ConversationService) List(ctx context.Context, actor *domain.User, cursor string,
	limit int) ([]domain.Conversation, string, error) {
	if limit <= 0 {
		limit = defaultPageSize
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	items, err := s.store.ListConversations(ctx, actor.ID, cursor, limit)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) == limit {
		next = items[len(items)-1].ID
	}
	return items, next, nil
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
	id = current.ID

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
	id = current.ID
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
	conversation, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	id = conversation.ID
	items, err := s.store.Messages(ctx, id)
	if err != nil {
		return nil, err
	}
	// The transcript carries its own opinions: reading them separately would let the page
	// render a reply before knowing whether it had already been rated.
	ratings, err := s.store.Feedback(ctx, id, actor.ID)
	if err != nil {
		return nil, err
	}
	for index := range items {
		items[index].Feedback = ratings[items[index].ID]
	}
	return items, nil
}

// RateMessage records what the reader thinks of a reply: 1 up, -1 down, 0 withdrawn.
//
// It is the reader's opinion rather than a property of the message, so it is stored against
// both — a shared thread could hold two, and today the owner is whoever can read it.
func (s *ConversationService) RateMessage(ctx context.Context, actor *domain.User, messageID string, rating int) error {
	if rating < -1 || rating > 1 {
		return httpx.ValidationError(map[string]string{"rating": "Rate a reply up, down, or not at all."})
	}
	conversationID, err := s.store.MessageConversation(ctx, messageID)
	if errors.Is(err, store.ErrNotFound) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := s.Get(ctx, actor, conversationID); err != nil {
		return err
	}
	return s.store.SetFeedback(ctx, messageID, actor.ID, rating)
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
	// How many model calls one turn may make before it stops with what it has.
	callBudget = 8
)

// ErrCancelled means the reader asked for the turn to stop. Nothing went wrong.
var ErrCancelled = errors.New("stopped by the reader")

// ErrAwaitingInput means the run stopped on a question. The turn is resumable: the next
// message is the answer.
var ErrAwaitingInput = errors.New("awaiting input")

// ErrorCode maps a failure onto the protocol's stable codes (docs/chat-stream.md §8).
func ErrorCode(err error) string {
	if errors.Is(err, ErrCancelled) {
		return "user_cancelled"
	}
	return upstreamCode(err)
}

// PendingQuestion is the question a conversation is waiting on, in the shape the tool
// returned. The client renders it; the answer arrives as the next message.
func (s *ConversationService) PendingQuestion(ctx context.Context, actor *domain.User,
	id string) (*agent.Await, error) {
	conversation, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	pending, err := s.store.PendingQuestion(ctx, conversation.ID)
	if err != nil {
		return nil, err
	}
	if pending == nil {
		return nil, nil
	}
	var await agent.Await
	if err := json.Unmarshal([]byte(pending.Arguments), &await); err != nil {
		return nil, nil
	}
	await.ID = pending.ID
	return &await, nil
}

// Cancel records a stop against whatever is being written in a conversation. The
// writer can live in another process — or, once reads become polling, there may be no
// connection at all — so the request travels through the row rather than this handler.
func (s *ConversationService) Cancel(ctx context.Context, actor *domain.User, conversationID string) error {
	conversation, err := s.Get(ctx, actor, conversationID)
	if err != nil {
		return err
	}
	return s.store.RequestCancel(ctx, conversation.ID)
}

// Send runs one turn. Each step reserves its own reply row and streams into it; whatever
// tools the model asks for run between steps, and their results re-enter the transcript as
// `tool` messages. The turn ends when the model answers, the step budget runs out, or the
// reader stops it.
//
// What the user typed is stored before the upstream call, so a failed provider still leaves
// their question in the transcript.
func (s *ConversationService) Send(ctx context.Context, actor *domain.User, id, text string,
	emit func(provider.Delta) error) (*domain.Message, error) {
	conversation, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	id = conversation.ID

	content := strings.TrimSpace(text)
	if content == "" {
		return nil, httpx.ValidationError(map[string]string{"content": "Say something first."})
	}

	// A conversation with a question outstanding is waiting for an answer, not for a new
	// turn: the message becomes the tool's result and the run continues where it stopped.
	pending, err := s.store.PendingQuestion(ctx, id)
	if err != nil {
		return nil, err
	}

	var assistant *domain.Message
	if pending != nil {
		if err := s.finishTool(ctx, id, pending.ID, content, domain.ToolOK, ""); err != nil {
			return nil, err
		}
		assistant, err = s.store.ReserveReply(ctx, id)
	} else {
		_, assistant, err = s.store.BeginTurn(ctx, domain.Message{
			ConversationID:  id,
			Role:            domain.RoleUser,
			Content:         content,
			ModelID:         conversation.ModelID,
			ReasoningEffort: conversation.ReasoningEffort,
			ContextWindow:   conversation.ContextWindow,
		})
	}
	if err != nil {
		return nil, err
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

	options := provider.ChatOptions{
		MaxTokens:       maxOutputFor(providerItem, conversation.ModelID),
		ReasoningEffort: string(conversation.ReasoningEffort),
	}

	return s.runSteps(ctx, conversation, client, options, s.newRuntime(id), assistant, emit)
}

// newRuntime is one run's own state: what it has read the arguments of, and where to read
// them. Disclosure lives for the run rather than the conversation — a turn starts with the
// prompt's catalogue and reads what it needs.
func (s *ConversationService) newRuntime(conversationID string) ToolRuntime {
	return ToolRuntime{
		Store:          s.store,
		ConversationID: conversationID,
		Disclosed:      map[string]bool{},
		Schemas:        s.tools.Schemas(),
	}
}

// runSteps drives the model calls of one turn. It is shared by the paths that start a turn
// and the ones that resume a parked one: from here on they are the same thing.
func (s *ConversationService) runSteps(ctx context.Context, conversation *domain.Conversation,
	client provider.Client, options provider.ChatOptions, rt ToolRuntime,
	assistant *domain.Message, emit func(provider.Delta) error) (*domain.Message, error) {
	id := conversation.ID
	var (
		err  error
		last *domain.Message
	)
	for step := 0; step < callBudget; step++ {
		if step > 0 {
			assistant, err = s.store.ReserveReply(ctx, id)
			if err != nil {
				return last, err
			}
		}

		history, err := s.store.Messages(ctx, id)
		if err != nil {
			return last, err
		}

		// Both the prompt and the request are rebuilt every step, because disclosure changes
		// what is in them: a schema read on step one is a schema sent from step two.
		options.Tools = s.tools.Specs(rt.Disclosed)
		system := agent.Prompt(conversation.SystemPrompt, s.tools.Catalogue(rt.Disclosed))

		compacted, result, streamErr := s.streamStep(ctx, client, conversation, system, history, assistant, options, emit)
		if compacted != nil {
			last = compacted
		}
		if streamErr != nil {
			return last, streamErr
		}

		// No calls means the model is done talking; its text is already stored.
		if len(result.ToolCalls) == 0 {
			return last, nil
		}

		for _, call := range result.ToolCalls {
			if err := s.runTool(ctx, rt, id, assistant.ID, step, call); err != nil {
				return last, err
			}
		}
	}

	return last, nil
}

// Skip answers a parked question with nothing. The model resumes and has to carry on
// without the answer, which is different from handing it the decision.
func (s *ConversationService) Skip(ctx context.Context, actor *domain.User, id string,
	emit func(provider.Delta) error) (*domain.Message, error) {
	conversation, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	id = conversation.ID
	pending, err := s.store.PendingQuestion(ctx, id)
	if err != nil {
		return nil, err
	}
	if pending == nil {
		return nil, httpx.NewError(http.StatusConflict, "nothing_pending",
			"There is no question to skip.")
	}
	if err := s.finishTool(ctx, id, pending.ID, `{"skipped":true}`, domain.ToolOK, ""); err != nil {
		return nil, err
	}

	providerItem, err := s.providers.Get(ctx, conversation.Provider)
	if err != nil {
		return nil, err
	}
	client, err := s.providers.client(ctx, providerItem)
	if err != nil {
		return nil, err
	}
	options := provider.ChatOptions{
		MaxTokens:       maxOutputFor(providerItem, conversation.ModelID),
		ReasoningEffort: string(conversation.ReasoningEffort),
	}
	assistant, err := s.store.ReserveReply(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.runSteps(ctx, conversation, client, options, s.newRuntime(id), assistant, emit)
}

// streamStep streams one model step into the reply row it was given and compacts it. The
// caller decides what to do with the tool calls that came back, and writes the instruction:
// it is the one place that knows what this run has disclosed so far.
func (s *ConversationService) streamStep(ctx context.Context, client provider.Client,
	conversation *domain.Conversation, system string, history []domain.Message,
	assistant *domain.Message, options provider.ChatOptions,
	emit func(provider.Delta) error) (*domain.Message, provider.StreamResult, error) {
	messages := make([]provider.ChatMessage, 0, len(history)+1)
	messages = append(messages, provider.ChatMessage{Role: "system", Content: system})
	// The calls an earlier step asked for travel on the assistant turn that asked for them.
	// Without them the transcript is a tool result answering a call that is not there, which
	// providers refuse — and an assistant turn with no text is refused on its own.
	calls, err := s.store.ToolCallsByMessage(ctx, conversation.ID)
	if err != nil {
		return nil, provider.StreamResult{}, err
	}
	for _, message := range history {
		// The endpoint has three roles; this platform has five. A thought is not something a
		// provider can be told apart from speech, and a call and its answer are one exchange — so
		// reasoning is dropped on the way out (it is for the reader), a call becomes the assistant
		// turn that asked for it, and its answer is the tool turn.
		switch message.Role {
		case domain.RoleReasoning:
			continue
		case domain.RoleToolCall:
			continue
		}
		entry := provider.ChatMessage{Role: string(message.Role), Content: message.Content}
		if message.Role == domain.RoleToolResult {
			entry.Role = "tool"
			entry.ToolCallID = message.ToolCallID
		}
		if message.Role == domain.RoleAssistant {
			entry.ToolCalls = calls[message.ID]
			// A thinking model will not continue a tool loop unless its own working-out
			// comes back with the turn that made the call.
			entry.Reasoning = message.Reasoning
		}
		messages = append(messages, entry)
	}

	var (
		pending   strings.Builder
		chunkSeq  int
		lastFlush = time.Now()
		chunkErr  error
	)
	// The request context is cancelled the moment the client walks away — which is exactly
	// when the text that already arrived still has to be written down.
	//
	// One detached context per write rather than one for the step: a budget that starts when
	// the step does is spent by the step. A twenty-second answer used to run out of it just
	// before the compaction, which lost the tail and left the row `streaming` with nobody
	// writing to it.
	writeCtx := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	}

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
				pollCtx, cancelPoll := writeCtx()
				requested, err := s.store.CancelRequested(pollCtx, assistant.ID)
				cancelPoll()
				if err == nil && requested {
					stopStream()
					return
				}
			}
		}
	}()

	// persist writes the text received since the last flush and hands back exactly what it
	// wrote, so the wire only ever carries what the database already holds.
	persist := func() (string, error) {
		if pending.Len() == 0 {
			return "", nil
		}
		text := pending.String()
		chunkSeq++
		ctx, cancel := writeCtx()
		defer cancel()
		if err := s.store.AppendChunk(ctx, assistant.ID, chunkSeq, text); err != nil {
			return "", err
		}
		pending.Reset()
		lastFlush = time.Now()
		return text, nil
	}

	result, streamErr := client.Stream(streamCtx, conversation.ModelID, messages, options,
		func(delta provider.Delta) error {
			// The working-out is not stored per piece: it lands on the row in one go when the
			// step compacts, so there is nothing to flush here and nothing to lose on a
			// disconnect beyond what the reader already saw.
			if delta.Reasoning != "" {
				return emit(delta)
			}
			pending.WriteString(delta.Text)
			if pending.Len() < chunkFlushBytes && time.Since(lastFlush) < chunkFlushInterval {
				return nil
			}
			stored, err := persist()
			if err != nil {
				return err
			}
			return emit(provider.Delta{Text: stored})
		})

	// The tail is stored before the compaction that needs it; telling the client is best
	// effort, because the stream is already over.
	if tail, err := persist(); err != nil {
		chunkErr = err
	} else if tail != "" {
		_ = emit(provider.Delta{Text: tail})
	}

	stopCtx, cancelStop := writeCtx()
	stopped, _ := s.store.CancelRequested(stopCtx, assistant.ID)
	cancelStop()
	status := domain.MessageComplete
	errorCode := ""
	switch {
	case stopped:
		status, errorCode = domain.MessagePartial, "user_cancelled"
	case streamErr != nil:
		status, errorCode = domain.MessagePartial, upstreamCode(streamErr)
	}

	if result.Text == "" && (streamErr != nil || stopped) {
		s.discard(ctx, assistant)
		if stopped {
			return nil, result, ErrCancelled
		}
		return nil, result, streamErr
	}
	if chunkErr != nil {
		s.discard(ctx, assistant)
		return nil, result, chunkErr
	}

	compactCtx, cancelCompact := writeCtx()
	defer cancelCompact()
	// What the model worked out is a message of its own, placed before the reply it led to.
	if thinking := strings.TrimSpace(result.Reasoning); thinking != "" {
		if _, err := s.store.PlaceReasoning(compactCtx, assistant, thinking, ""); err != nil {
			return nil, result, err
		}
	}
	compacted, err := s.store.CompactMessage(compactCtx, assistant.ID, store.Compact{
		Content:   result.Text,
		Usage:     result.Usage,
		ErrorCode: errorCode,
		Status:    status,
	}, assistant.Version)
	if errors.Is(err, store.ErrConflict) {
		compacted, err = s.store.GetMessage(compactCtx, assistant.ID)
	}
	if err != nil {
		return nil, result, err
	}
	_ = s.store.TouchConversation(compactCtx, conversation.ID)
	if stopped {
		return compacted, result, nil
	}
	return compacted, result, streamErr
}

// runTool records a call before running it, runs it, and puts its answer back into the
// transcript. A tool that fails produces a result the model can read, not a failed turn.
// A tool that returns an Await suspends the turn instead.
func (s *ConversationService) runTool(ctx context.Context, rt ToolRuntime, conversationID,
	messageID string, step int, call domain.ToolCall) error {
	recorded, err := s.store.RecordToolCall(ctx, conversationID, call.Name, call.Arguments)
	if err != nil {
		return err
	}

	tool, ok := s.tools.Get(call.Name)
	if !ok {
		return s.finishTool(ctx, conversationID, recorded.ID, `{"error":"unknown tool"}`,
			domain.ToolFailed, "unknown_tool")
	}

	// A tool whose arguments were never read is not callable. The model should not be able to
	// get here — it is only offered what is visible — but a name it made up is answered
	// rather than run, which is also the moment to tell it how to proceed.
	if !s.tools.Visible(call.Name, rt.Disclosed) {
		return s.finishTool(ctx, conversationID, recorded.ID,
			`{"error":"arguments not read: call tool_schema with this name first"}`,
			domain.ToolFailed, "tool_not_disclosed")
	}

	value, err := tool.Invoke(withRuntime(ctx, rt), json.RawMessage(call.Arguments))
	if err != nil {
		// The model asked for something the tool does not do; it gets to read that and retry.
		content, _ := json.Marshal(map[string]string{"error": err.Error()})
		return s.finishTool(ctx, conversationID, recorded.ID, string(content),
			domain.ToolFailed, "tool_error")
	}

	if await, ok := value.(agent.Await); ok {
		payload, err := json.Marshal(await)
		if err != nil {
			return err
		}
		if err := s.store.FinishToolCall(ctx, recorded.ID, string(payload), domain.ToolAwaiting, ""); err != nil {
			return err
		}
		return ErrAwaitingInput
	}

	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.finishTool(ctx, conversationID, recorded.ID, string(payload), domain.ToolOK, "")
}

func (s *ConversationService) finishTool(ctx context.Context, conversationID, callID,
	content string, status domain.ToolStatus, code string) error {
	if err := s.store.FinishToolCall(ctx, callID, content, status, code); err != nil {
		return err
	}
	return s.appendToolResult(ctx, conversationID, callID, content)
}

func (s *ConversationService) appendToolResult(ctx context.Context, conversationID, callID,
	content string) error {
	_, err := s.store.AppendToolMessage(ctx, domain.Message{
		ConversationID: conversationID,
		Role:           domain.RoleToolResult,
		Content:        content,
		ToolCallID:     callID,
	})
	return err
}

// discard removes a turn's reply when it never produced text: no assistant row is
// left behind, and the user's message keeps the question they asked.
// discard drops a reply nobody wrote anything into. It gets a context of its own: the caller
// is usually reacting to a dead request, which is exactly when the request's context is gone.
func (s *ConversationService) discard(ctx context.Context, assistant *domain.Message) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = s.store.DeleteStreamingMessage(ctx, assistant.ID, assistant.Version)
}

// upstreamCode maps a provider failure onto the protocol's stable code, so a client
// can decide about retrying without reading English.
func upstreamCode(err error) string {
	// A refusal of our own is decided before any provider is called: it has a code
	// already, and calling it an upstream failure would invite the client to retry.
	var apiErr *httpx.Error
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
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
		// interruption rather than guessing at a provider error. Reasoning went with the
		// writer: chunks carry what was said, not what was thought.
		if _, err := s.store.CompactMessage(ctx, message.ID, store.Compact{
			Content:   text,
			ErrorCode: "stream_aborted",
			Status:    domain.MessagePartial,
		}, message.Version); err != nil {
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
