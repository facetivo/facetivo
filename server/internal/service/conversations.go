package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	// titles names a thread from its first message. Optional: a build without it keeps the name
	// the thread was opened with.
	titles    *TitleService
	store     *store.Store
	providers *ProviderService
	tools     *ToolRegistry
	// presets is what a conversation may install into its own prompt. Optional: a build without them
	// runs every conversation on the agent's instructions alone.
	presets *PresetService
}

func NewConversationService(s *store.Store, providers *ProviderService,
	tools *ToolRegistry) *ConversationService {
	// The catalogue arrives rather than being assembled here: a run knows what a tool is for and
	// how to offer it, and nothing about which domains exist. Adding a domain is a provider
	// registered at the composition root, not an edit to this constructor.
	return &ConversationService{store: s, providers: providers, tools: tools}
}

// WithTitles is how the composition root says this build names threads.
func (s *ConversationService) WithTitles(titles *TitleService) *ConversationService {
	s.titles = titles
	return s
}

// WithPresets is how the composition root says this build has presets. Separate from the constructor
// because every existing caller — tests included — is a build where a conversation has none.
func (s *ConversationService) WithPresets(presets *PresetService) *ConversationService {
	s.presets = presets
	return s
}

type CreateConversationInput struct {
	// GroupID is the scope the thread works in; empty is the caller's own.
	GroupID         string                 `json:"groupId"`
	Title           string                 `json:"title"`
	ProviderID      string                 `json:"providerId"`
	ModelID         string                 `json:"modelId"`
	ContextWindow   int                    `json:"contextWindow"`
	ReasoningEffort domain.ReasoningEffort `json:"reasoningEffort"`
	SystemPrompt    string                 `json:"systemPrompt"`
	// AgentID starts the thread from a saved agent. When it is set the configuration above is
	// ignored and copied from the agent: one body cannot say both what the agent is and what the
	// thread should be instead.
	AgentID string `json:"agentId"`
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

// `groupID` is the space the page is looking at: empty for the person's own, a group for a
// conversation started inside one.
func (s *ConversationService) List(ctx context.Context, actor *domain.User, cursor, groupID string,
	limit int) ([]domain.Conversation, string, error) {
	if limit <= 0 {
		limit = defaultPageSize
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	items, err := s.store.ListConversations(ctx, actor.ID, cursor, groupID, limit)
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

func (s *ConversationService) Create(ctx context.Context, actor *domain.User, in CreateConversationInput,
	locale string) (*domain.Conversation, error) {
	title := strings.TrimSpace(in.Title)
	write := store.ConversationWrite{Asks: true}
	// A scope has to be a group the author is in: it decides what the run may read.
	if scope := strings.TrimSpace(in.GroupID); scope != "" {
		inGroup, err := s.store.IsGroupMember(ctx, scope, actor.ID)
		if err != nil {
			return nil, err
		}
		if !inGroup {
			return nil, httpx.ValidationError(map[string]string{
				"groupId": "A conversation works in a group you are in.",
			})
		}
		write.GroupID = scope
	}
	if agentID := strings.TrimSpace(in.AgentID); agentID != "" {
		// A thread from an agent is a copy, not a pointer: the run reads the conversation, and the
		// conversation says which agent it was made from. Editing the agent tomorrow changes the
		// next thread, never this one.
		agent, err := s.agentFor(ctx, actor, agentID)
		if err != nil {
			return nil, err
		}
		agentName := localizedText(agent.Name, agent.DefaultLocale, locale)
		if title == "" {
			title = agentName
		}
		write = store.ConversationWrite{
			GroupID:            write.GroupID,
			Title:              title,
			ProviderID:         agent.Provider,
			ModelID:            agent.ModelID,
			ContextWindow:      agent.ContextWindow,
			ReasoningEffort:    agent.ReasoningEffort,
			SystemPrompt:       agent.SystemPrompt,
			AgentID:            agent.ID,
			AgentName:          agentName,
			AgentVersion:       agent.Version,
			AgentDefaultLocale: agent.DefaultLocale,
			Tools:              agent.Tools,
			Asks:               agent.Asks,
			Starters:           agent.Starters,
		}
	} else {
		fields := map[string]string{}
		providerID := strings.TrimSpace(in.ProviderID)
		modelID := strings.TrimSpace(in.ModelID)
		if providerID == "" {
			fields["providerId"] = "Pick a provider."
		}
		if modelID == "" {
			fields["modelId"] = "Pick a model."
		}
		if title == "" {
			title = defaultConversationTitle
		}
		if !in.ReasoningEffort.Valid() {
			fields["reasoningEffort"] = "Unknown reasoning effort."
		}
		if len(fields) > 0 {
			return nil, httpx.ValidationError(fields)
		}
		write = store.ConversationWrite{
			GroupID: write.GroupID,
			Title:   title, ProviderID: providerID, ModelID: modelID,
			ContextWindow: in.ContextWindow, ReasoningEffort: in.ReasoningEffort,
			SystemPrompt: strings.TrimSpace(in.SystemPrompt),
			Asks:         true,
		}
	}

	item, err := s.store.CreateConversation(ctx, actor.ID, write)
	if errors.Is(err, store.ErrNotFound) {
		return nil, httpx.ValidationError(map[string]string{"providerId": "That provider no longer exists."})
	}
	return item, err
}

// agentFor is the ownership check a thread from an agent makes: an agent is somebody's, and a
// person cannot start a thread from one they cannot see. It will read a grant as well when agents
// are shared; today the only owner is the author.
func (s *ConversationService) agentFor(ctx context.Context, actor *domain.User,
	id string) (*domain.Agent, error) {
	// A thread may be started from an agent somebody else wrote: a grant, or the platform, is
	// permission to use it. The run is still authorized as the person starting it, never as the
	// author; `docs/agent.md` has the difference between "may reach for it" and "may do it".
	access, err := s.store.AgentAccess(ctx, id, actor.ID)
	if err != nil {
		return nil, err
	}
	if access == "" {
		return nil, httpx.ErrNotFound
	}
	agent, err := s.store.GetAgent(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	agent.Access = access
	return agent, nil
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
	// How many model calls one turn may make. This is the guard against a model that loops, and it
	// has to sit where no real question reaches it: an analysis is dozens of calls and a report is
	// more, so a number that stops work is a number that turns business away. What protects the
	// budget is that a runaway is obvious long before this, not that work is rationed.
	callBudget = 1000
)

// ErrBudget means the turn used its model calls before the work was done. Not a failure of
// anything: it is the guard, and saying "go on" starts a turn with a fresh one.
var ErrBudget = errors.New("this turn used its whole budget")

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
	if errors.Is(err, ErrBudget) {
		return "tool_budget"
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
	payload := pending.Result
	if payload == "" {
		payload = pending.Arguments
	}
	if err := json.Unmarshal([]byte(payload), &await); err != nil {
		return nil, nil
	}
	await.ID = pending.ID
	await.Version = pending.Version
	await.TurnID = pending.TurnID
	return &await, nil
}

// defaultConversationTitle is what a thread with no agent and no title is called until somebody
// names it.
const defaultConversationTitle = "New conversation"

// nameConversation writes what the person called this thread: the first line of what they typed,
// trimmed and cut to something a sidebar can hold. A failure is a warn — the turn is what matters,
// and a thread is usable under the name it was opened with.
// namingTimeout is how long the first turn waits for the name. A title is one short call; a model
// that cannot answer in this long is one whose answer would arrive after the reader has given up.
const namingTimeout = 8 * time.Second

func (s *ConversationService) nameConversation(ctx context.Context,
	conversation *domain.Conversation, said string) {
	if s.titles == nil || !untitled(conversation) || strings.TrimSpace(said) == "" {
		return
	}
	// One call, bounded: a title model still thinking after this long is one whose answer would
	// have held the turn up for longer than the turn is worth.
	naming, done := context.WithTimeout(ctx, namingTimeout)
	defer done()
	title := s.titles.Name(naming, said)
	if title == "" {
		// Silent was the wrong default: a thread left named "New conversation" is either a title
		// model nobody configured or a model that said nothing, and both are worth a line.
		httpx.Logger(ctx).Warn("conversation left unnamed: no title model, or it said nothing",
			"conversation_id", conversation.ID)
		return
	}
	if err := s.store.SetConversationTitle(naming, conversation.ID, title); err != nil {
		httpx.Logger(ctx).Warn("could not name the conversation",
			"conversation_id", conversation.ID, "error", err)
	}
}

// untitled reports whether the title is still the one the thread was created with: the placeholder,
// or the agent's own name for a thread that came from an agent.
func untitled(conversation *domain.Conversation) bool {
	switch conversation.Title {
	case "", defaultConversationTitle:
		return true
	}
	return conversation.AgentName != "" && conversation.Title == conversation.AgentName
}

// newRuntime is one run's own state: what it has read the arguments of, and where to read
// them. Disclosure lives for the run rather than the conversation — a turn starts with the
// prompt's catalogue and reads what it needs.
//
// The registry is narrowed here, once, to the conversation's own allowlist and to whether it may
// ask. Everything downstream — the prompt, the request's tools, the two checks a call goes
// through — reads that one registry, so there is no second place for the answer to differ.
func (s *ConversationService) newRuntime(ctx context.Context, conversation *domain.Conversation,
	actor *domain.User, locale string) (ToolRuntime, error) {
	// What this conversation may still call, and which turn the clock is on. Residency is the
	// trade between two costs: a schema sent every step for a tool nobody calls, and a schema
	// bought again every turn for one that is in use.
	resident, turn, err := s.store.ResidentTools(ctx, conversation.ID, toolResidencyTurns)
	if err != nil {
		return ToolRuntime{}, err
	}
	tools := s.tools.For(conversation.Tools, conversation.Asks)
	return ToolRuntime{
		Store:          s.store,
		ConversationID: conversation.ID,
		GroupID:        conversation.GroupID,
		Actor:          actor,
		Disclosed:      resident,
		Turn:           turn,
		Tools:          tools,
		Schemas:        tools.Schemas(),
		Locale:         locale,
	}, nil
}

// runSteps drives the model calls of one turn. It is shared by the paths that start a turn
// and the ones that resume a parked one: from here on they are the same thing.
func (s *ConversationService) runSteps(ctx context.Context, conversation *domain.Conversation,
	client provider.Client, options provider.ChatOptions, rt ToolRuntime,
	assistant *domain.Message) (*domain.Message, error) {
	id := conversation.ID
	var last *domain.Message

	for step := store.TurnStep(ctx); step < callBudget; step++ {
		if err := ctx.Err(); err != nil {
			return last, err
		}
		requested, err := s.store.CancelConversation(ctx, id)
		if err != nil {
			return last, err
		}
		if requested {
			return last, ErrCancelled
		}
		if err := s.store.AdvanceTurn(ctx, step+1); err != nil {
			return last, err
		}
		actor, err := s.store.GetByID(ctx, rt.Actor.ID)
		if err != nil {
			return last, err
		}
		if actor.Status != domain.StatusActive {
			return last, httpx.ErrForbidden
		}
		rt.Actor = actor
		if step > 0 {
			assistant = nil
		}

		// Before every step, not only the first: a run grows between steps, and a step with
		// three tool results can be the one that no longer fits. What gets summarised is still
		// everything before the last thing the person said, so the work in hand stays whole.
		//
		// Best effort on purpose. A summary that could not be written leaves the conversation
		// as long as it was — the request that follows may fail on its own terms, which is a
		// failure the reader can see and retry. Losing the turn to housekeeping is worse.
		_ = s.compact(ctx, conversation, client)

		history, err := s.store.MessageHistory(ctx, id)
		if err != nil {
			return last, err
		}

		// Both are rebuilt every step, and only one of them can change: the request's tools follow
		// what this run has read, while the prompt is the same text on every step — which is what
		// makes it a prefix a provider can keep.
		options.Tools = rt.Tools.Specs(rt.Disclosed)
		// Installed presets read as part of what the person configured: the flow says how to work,
		// the constraints say what the answer must look like, and the agent's own instructions come
		// first because they are the reason the conversation exists.
		system := agent.Prompt(s.withInstalled(ctx, conversation),
			rt.Tools.Catalogue(), rt.Tools.Instructions(), conversation.Asks)

		compacted, result, streamErr := s.streamStep(ctx, client, conversation, system, history, options)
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
			toolErr := s.runTool(ctx, rt, id, step, call)
			contextErr := s.emitContext(ctx, id)
			if toolErr != nil {
				return last, toolErr
			}
			if contextErr != nil {
				return last, contextErr
			}
		}
	}

	// Out of steps with work still on the table. Saying so is the difference between a run that
	// stopped and a run that looks like it vanished: the transcript ends with its tool calls and
	// no answer, which reads as a bug rather than as a limit.
	return last, fmt.Errorf("%w (%d model calls)", ErrBudget, callBudget)
}

// streamStep persists and compacts model output using the execution context.
func (s *ConversationService) streamStep(ctx context.Context, client provider.Client,
	conversation *domain.Conversation, system string, history []domain.Message,
	options provider.ChatOptions) (*domain.Message, provider.StreamResult, error) {
	calls, err := s.store.ToolCallsByMessage(ctx, conversation.ID)
	if err != nil {
		return nil, provider.StreamResult{}, err
	}
	messages := requestMessages(system, history, calls)

	var chunkErr error
	// Each write has its own timeout to preserve received content after cancellation.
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
				requested, err := s.store.CancelConversation(pollCtx, conversation.ID)
				cancelPoll()
				if err == nil && requested {
					stopStream()
					return
				}
			}
		}
	}()

	rows := newSegments(s.store, conversation.ID, writeCtx)
	result, streamErr := client.Stream(streamCtx, conversation.ModelID, messages, options,
		func(delta provider.Delta) error {
			// The working-out follows the answer's rule exactly: buffered, written down, and only
			// then sent. A reader who watched it arrive must not be the only one who has it —
			// before this, a step that died kept its answer and lost its thinking.
			if delta.Reasoning != "" {
				if err := rows.open(domain.RoleReasoning); err != nil {
					return err
				}
				rows.reasoning.WriteString(delta.Reasoning)
				if rows.reasoning.Len() >= chunkFlushBytes || time.Since(rows.reasoningAt) >= chunkFlushInterval {
					if _, err := rows.write(&rows.reasoning); err != nil {
						return err
					}
					rows.reasoningAt = time.Now()
				}
			}
			if delta.Text == "" {
				return nil
			}
			if err := rows.open(domain.RoleAssistant); err != nil {
				return err
			}
			rows.pending.WriteString(delta.Text)
			if rows.pending.Len() < chunkFlushBytes && time.Since(rows.lastFlush) < chunkFlushInterval {
				return nil
			}
			_, err := rows.persist()
			return err
		})

	// Whatever was still held when the stream ended goes out before the row does, or the last
	// quarter-second of thinking would simply be missing from what the reader saw.
	if err := rows.flushHeld(); err != nil {
		chunkErr = err
	}
	if result.ReasoningSignature != "" && rows.lastReasoning != nil {
		signing, cancel := writeCtx()
		err := s.store.SetReasoningSignature(signing, rows.lastReasoning.ID, result.ReasoningSignature)
		cancel()
		if err != nil {
			chunkErr = err
		}
	}

	// The tail is stored before the compaction that needs it; telling the client is best
	// effort, because the stream is already over.
	if _, err := rows.persist(); err != nil {
		chunkErr = err
	}

	stopCtx, cancelStop := writeCtx()
	stopped, _ := s.store.CancelConversation(stopCtx, conversation.ID)
	cancelStop()
	status := domain.MessageComplete
	errorCode := ""
	switch {
	case stopped:
		status, errorCode = domain.MessagePartial, "user_cancelled"
	case streamErr != nil:
		status, errorCode = domain.MessagePartial, upstreamCode(streamErr)
	}

	// Keep an empty assistant row for step usage when only tool calls were emitted.
	if rows.current == nil && len(result.ToolCalls) > 0 && !stopped && streamErr == nil {
		if err := rows.open(domain.RoleAssistant); err != nil {
			return nil, result, err
		}
	}

	if chunkErr != nil {
		return rows.lastAssistant, result, chunkErr
	}

	compactCtx, cancelCompact := writeCtx()
	defer cancelCompact()
	if rows.current != nil {
		text, err := s.store.Chunks(compactCtx, rows.current.ID)
		if err != nil {
			return nil, result, err
		}
		compacted, err := s.store.CompactMessage(compactCtx, rows.current.ID, store.Compact{
			Content:   text,
			Usage:     result.Usage,
			ErrorCode: errorCode,
			Status:    status,
		}, rows.current.Version)
		if errors.Is(err, store.ErrConflict) {
			compacted, err = s.store.GetMessage(compactCtx, rows.current.ID)
		}
		if err != nil {
			return nil, result, err
		}
		if compacted.Role == domain.RoleAssistant {
			rows.lastAssistant = compacted
		}
	}
	if err := s.store.TouchConversation(compactCtx, conversation.ID); err != nil {
		return rows.lastAssistant, result, err
	}
	if err := s.emitContext(compactCtx, conversation.ID); err != nil {
		return rows.lastAssistant, result, err
	}
	if stopped {
		return rows.lastAssistant, result, ErrCancelled
	}
	return rows.lastAssistant, result, streamErr
}

// runTool records a call before running it, runs it, and puts its answer back into the
// transcript. A tool that fails produces a result the model can read, not a failed turn.
// A tool that returns an Await suspends the turn instead.
func (s *ConversationService) runTool(ctx context.Context, rt ToolRuntime, conversationID string,
	step int, call domain.ToolCall) error {
	recorded, err := s.store.RecordToolCall(ctx, conversationID, call.Name, call.Arguments)
	if err != nil {
		return err
	}

	actor, err := s.store.GetByID(ctx, rt.Actor.ID)
	if err != nil {
		return err
	}
	if actor.Status != domain.StatusActive {
		return httpx.ErrForbidden
	}
	rt.Actor = actor
	if _, err := s.Get(ctx, actor, conversationID); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	stopped, err := s.store.CancelConversation(ctx, conversationID)
	if err != nil {
		return err
	}
	if stopped {
		return ErrCancelled
	}
	tool, ok := rt.Tools.Get(call.Name)
	if !ok {
		return s.finishTool(ctx, conversationID, recorded.ID, `{"error":"unknown tool"}`,
			domain.ToolFailed, "unknown_tool")
	}

	// A tool whose arguments were never read is not callable. The model should not be able to
	// get here — it is only offered what is visible — but a name it made up is answered rather
	// than run, and this answer is the whole of what teaches it: the request's tools are the
	// statement of what is callable, and the refusal says how to change that.
	if !rt.Tools.Visible(call.Name, rt.Disclosed) {
		refusal, _ := json.Marshal(map[string]string{
			"error": fmt.Sprintf("arguments not read: %q is not in this request yet. Read them once "+
				"with tool_schema (name %q) and call again — it stays callable for several turns "+
				"after the last read or call.", call.Name, call.Name),
		})
		return s.finishTool(ctx, conversationID, recorded.ID, string(refusal),
			domain.ToolFailed, "tool_not_disclosed")
	}

	// A call refreshes residency: a tool in use stays, a tool left behind falls out. The run's own
	// map moves with the row, because both are read back in the same step — the prompt's callable
	// line from one and the request's tools from the other — and two states that disagree produce
	// a prompt and a request that disagree.
	seat := rt.Disclosed[call.Name]
	if seat.First == 0 {
		seat.First = rt.Turn
	}
	seat.Last = rt.Turn
	rt.Disclosed[call.Name] = seat
	if err := rt.Store.TouchTool(ctx, conversationID, call.Name, rt.Turn, toolResidencyTurns); err != nil {
		slog.Warn("tool residency not refreshed", "tool", call.Name, "error", err)
	}

	value, err := tool.Invoke(withRuntime(ctx, rt), json.RawMessage(call.Arguments))
	if err != nil {
		// The model asked for something the tool does not do; it gets to read that and retry.
		content, _ := toolFailure(err)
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
	return s.store.FinishToolCall(ctx, callID, content, status, code)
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
	// A reply that never began has no row: an upstream that failed before its first token leaves
	// nothing to delete, and the caller cannot know that in advance.
	if assistant == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = s.store.DeleteStreamingMessage(ctx, assistant.ID, assistant.Version)
}

// toolFailure is what a failed call hands back, in the shape the model can act on.
//
// The sentence alone answers "what is wrong" and loses "where": a question refused in three places
// comes back as the same sentence three times, and the paths — `where[2]` — are the half that says
// which clause to fix. They travel as `fields`, the same map a form gets, because a model repairing
// a tree needs the position and not only the rule.
func toolFailure(err error) ([]byte, error) {
	err = httpx.PublicError(err)
	if errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrLeaseLost) {
		err = httpx.ErrConflict
	}
	var apiErr *httpx.Error
	if errors.As(err, &apiErr) && len(apiErr.Fields) > 0 {
		return json.Marshal(struct {
			Error  string            `json:"error"`
			Fields map[string]string `json:"fields"`
		}{Error: err.Error(), Fields: apiErr.Fields})
	}
	return json.Marshal(map[string]string{"error": err.Error()})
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
	if errors.Is(err, provider.ErrUpstreamIdle) {
		return "upstream_stalled"
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "stream_aborted"
	}
	return "upstream_unavailable"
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

// withInstalled is the agent's instructions with whatever this conversation has installed appended.
//
// A preset that fails to read contributes nothing rather than failing the turn: a prompt is not the
// place to discover that somebody tidied up their space.
func (s *ConversationService) withInstalled(ctx context.Context,
	conversation *domain.Conversation) string {
	if s.presets == nil {
		return conversation.SystemPrompt
	}
	installed, err := s.presets.Installed(ctx, conversation.ID)
	if err != nil || strings.TrimSpace(installed) == "" {
		return conversation.SystemPrompt
	}
	if strings.TrimSpace(conversation.SystemPrompt) == "" {
		return installed
	}
	return strings.TrimSpace(conversation.SystemPrompt) + "\n\n" + installed
}

// requestMessages is one stored conversation as a request carries it. Shared with compaction,
// because a summary written from a differently-shaped transcript is a summary of something
// else: the calls an earlier step asked for travel on the assistant turn that asked for them,
// and a tool result answering a call that is not there is refused by every provider.
func requestMessages(system string, history []domain.Message,
	calls map[string][]domain.ToolCall) []provider.ChatMessage {
	messages := []provider.ChatMessage{{Role: "system", Content: system}}
	at := turnInHand(history)
	working, signature, asking := "", "", -1
	var askingTurn string
	var askingStep *int
	sameStep := func(m domain.Message) bool {
		if asking < 0 {
			return false
		}
		if m.TurnID == "" {
			return true
		}
		return askingTurn == m.TurnID && askingStep != nil && m.StepIndex != nil && *askingStep == *m.StepIndex
	}
	for index, m := range history {
		switch m.Role {
		case domain.RoleReasoning:
			if index >= at {
				working += m.Content
				if m.ReasoningSignature != "" {
					signature = m.ReasoningSignature
				}
			}
			if !sameStep(m) {
				asking = -1
			}
			continue
		case domain.RoleToolCall:
			made := calls[m.ID]
			if len(made) == 0 {
				var body struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				}
				_ = json.Unmarshal([]byte(m.Content), &body)
				if body.Name != "" {
					made = []domain.ToolCall{{ID: m.ID, Name: body.Name, Arguments: body.Arguments}}
				}
			}
			if len(made) == 0 {
				continue
			}
			if !sameStep(m) {
				asking = len(messages)
				messages = append(messages, provider.ChatMessage{Role: "assistant", Reasoning: working, ReasoningSignature: signature})
				working, signature = "", ""
				askingTurn, askingStep = m.TurnID, m.StepIndex
			}
			messages[asking].ToolCalls = append(messages[asking].ToolCalls, made...)
			continue
		}
		entry := provider.ChatMessage{Role: string(m.Role), Content: m.Content}
		if m.Role == domain.RoleToolResult {
			entry.Role = "tool"
			entry.ToolCallID = m.ToolCallID
			asking = -1
		}
		if m.Role == domain.RoleUser {
			asking = -1
		}
		if m.Role == domain.RoleAssistant {
			entry.ToolCalls = calls[m.ID]
			entry.Reasoning, entry.ReasoningSignature = working, signature
			if index >= at && m.Reasoning != "" {
				entry.Reasoning += m.Reasoning
				entry.ReasoningSignature = m.ReasoningSignature
			}
			working, signature = "", ""
			asking = len(messages)
			askingTurn, askingStep = m.TurnID, m.StepIndex
		}
		messages = append(messages, entry)
	}
	return messages
}
