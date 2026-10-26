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
	// A tool result without its call is a block of JSON with no subject, and the call is the only
	// place that knows which tool ran and what it was asked. Read here rather than in the page:
	// which argument is worth a glance is the tool's own answer, not the page's guess.
	if err := s.attachCalls(ctx, id, items); err != nil {
		return nil, err
	}
	return items, nil
}

// attachCalls puts the invocation behind each tool result beside it.
func (s *ConversationService) attachCalls(ctx context.Context, conversationID string,
	items []domain.Message) error {
	calls, err := s.store.ToolCallsByMessage(ctx, conversationID)
	if err != nil {
		return err
	}
	// Keyed by the call rather than by the message that made it: a result row carries the call's
	// id and nothing else, and the assistant row it belongs to may be several rows up.
	byID := map[string]domain.ToolCall{}
	for _, made := range calls {
		for _, call := range made {
			byID[call.ID] = call
		}
	}
	for index := range items {
		if items[index].Role != domain.RoleToolResult && items[index].Role != domain.RoleToolCall {
			continue
		}
		call, ok := byID[items[index].ToolCallID]
		if !ok {
			continue
		}
		view := s.tools.Describe(call.Name, call.Arguments)
		items[index].Call = &view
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

// TurnState says whether this conversation is between turns, producing, or parked on a question.
//
// It travels with the transcript because the transcript cannot answer it: a step that finished
// leaves a `complete` row, so a turn in its fifth step and a turn that is over look the same from
// the rows a reader is shown. A client that guesses from what it can see puts a rating row under a
// step that turned out not to be the reply — which is what a resumed turn looks like.
func (s *ConversationService) TurnState(ctx context.Context, actor *domain.User, id string) (string, error) {
	conversation, err := s.Get(ctx, actor, id)
	if err != nil {
		return "", err
	}
	return s.store.TurnState(ctx, conversation.ID)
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
func (s *ConversationService) Send(ctx context.Context, actor *domain.User, id, text,
	locale string, emit func(Event) error) (*domain.Message, error) {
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
		assistant = nil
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
	// Beside the request, not after it: the title model reads the same first message while the
	// answer is being written, so the list is named by the time anybody looks at it — and, when it
	// has not finished by the end of the turn, the turn waits for it below. A name that arrives
	// after the stream has closed is a name nobody is told about.
	named := s.nameConversation(ctx, conversation, content, emit)
	defer func() {
		if named == nil {
			return
		}
		select {
		case <-named:
		case <-time.After(namingGrace):
		}
	}()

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

	runtime, err := s.newRuntime(ctx, conversation, actor, locale)
	if err != nil {
		return nil, err
	}
	reply, err := s.runSteps(ctx, conversation, client, options, runtime, assistant, emit)
	if err != nil {
		return nil, err
	}
	return reply, nil
}

// defaultConversationTitle is what a thread with no agent and no title is called until somebody
// names it.
const defaultConversationTitle = "New conversation"

// nameConversation writes what the person called this thread: the first line of what they typed,
// trimmed and cut to something a sidebar can hold. A failure is a warn — the turn is what matters,
// and a thread is usable under the name it was opened with.
// namingGrace is how long a turn waits for the name it asked for. A title model that has said
// nothing by then is one whose answer was never going to arrive inside a conversation.
const namingGrace = 4 * time.Second

func (s *ConversationService) nameConversation(ctx context.Context,
	conversation *domain.Conversation, said string, emit func(Event) error) <-chan struct{} {
	if s.titles == nil || !untitled(conversation) || strings.TrimSpace(said) == "" {
		return nil
	}
	// Its own life: the client walking away from the answer is no reason to lose the name, and the
	// turn is not held up by a model that is only writing one line.
	naming, done := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	settled := make(chan struct{})
	go func() {
		defer done()
		defer close(settled)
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
			return
		}
		// Said out loud so the list is renamed now rather than at the next refetch. A client that
		// has already gone is not an error: nobody is listening, and the name is written.
		if emit != nil {
			_ = emit(Event{Title: title})
		}
	}()
	return settled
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

// Event is one thing a running turn reports to whoever is watching it.
//
// Text and reasoning are what the model said. A compaction is neither: it is a model call of
// its own, made before the step it makes room for, and it is reported at both ends because
// otherwise the pause it costs has nothing on screen to explain it and the summary appears
// already written. The end is reported even when there is nothing to hand over — a failed
// summary must still stop whatever the client put on screen for it.
type Event struct {
	Delta      provider.Delta
	Compaction CompactionPhase
	// Step is the index of the step that is starting, or 0 for a step that is already running.
	// A turn is several model calls, and each has its own working-out: a client that is not told
	// where one ends cannot help but glue them into one block.
	Step int
	// Summary is the row, once one exists. Nil on a compaction that produced nothing.
	Summary *domain.Message
	// Title is the thread's name, once the title model has written one. It arrives while the
	// answer is still being written, which is the point: the list is named before anybody looks.
	Title string
}

type CompactionPhase int

const (
	CompactionNone CompactionPhase = iota
	CompactionStarted
	CompactionEnded
)

// runSteps drives the model calls of one turn. It is shared by the paths that start a turn
// and the ones that resume a parked one: from here on they are the same thing.
func (s *ConversationService) runSteps(ctx context.Context, conversation *domain.Conversation,
	client provider.Client, options provider.ChatOptions, rt ToolRuntime,
	assistant *domain.Message, emit func(Event) error) (*domain.Message, error) {
	id := conversation.ID
	var (
		err  error
		last *domain.Message
	)

	for step := 0; step < callBudget; step++ {
		if step > 0 {
			// A new model call is a new working-out: whatever the last step thought is already
			// stored on its own row, and the reader is about to watch a second one start.
			if err := emit(Event{Step: step}); err != nil {
				return last, err
			}
			assistant = nil
			if err != nil {
				return last, err
			}
		}

		// Before every step, not only the first: a run grows between steps, and a step with
		// three tool results can be the one that no longer fits. What gets summarised is still
		// everything before the last thing the person said, so the work in hand stays whole.
		//
		// Best effort on purpose. A summary that could not be written leaves the conversation
		// as long as it was — the request that follows may fail on its own terms, which is a
		// failure the reader can see and retry. Losing the turn to housekeeping is worse.
		_ = s.compact(ctx, conversation, client, emit)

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

		compacted, result, streamErr := s.streamStep(ctx, client, conversation, system, history, options, emit)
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
			if err := s.runTool(ctx, rt, id, step, call); err != nil {
				return last, err
			}
		}
	}

	// Out of steps with work still on the table. Saying so is the difference between a run that
	// stopped and a run that looks like it vanished: the transcript ends with its tool calls and
	// no answer, which reads as a bug rather than as a limit.
	return last, fmt.Errorf("%w (%d model calls)", ErrBudget, callBudget)
}

// Skip answers a parked question with nothing. The model resumes and has to carry on
// without the answer, which is different from handing it the decision.
func (s *ConversationService) Skip(ctx context.Context, actor *domain.User, id,
	locale string, emit func(Event) error) (*domain.Message, error) {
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
	var assistant *domain.Message
	runtime, err := s.newRuntime(ctx, conversation, actor, locale)
	if err != nil {
		return nil, err
	}
	return s.runSteps(ctx, conversation, client, options, runtime, assistant, emit)
}

// streamStep streams one model step into the reply row it was given and compacts it. The
// caller decides what to do with the tool calls that came back, and writes the instruction:
// it is the one place that knows what this run has disclosed so far.
func (s *ConversationService) streamStep(ctx context.Context, client provider.Client,
	conversation *domain.Conversation, system string, history []domain.Message,
	options provider.ChatOptions,
	emit func(Event) error) (*domain.Message, provider.StreamResult, error) {
	calls, err := s.store.ToolCallsByMessage(ctx, conversation.ID)
	if err != nil {
		return nil, provider.StreamResult{}, err
	}
	messages := requestMessages(system, history, calls)

	var (
		pending   strings.Builder
		chunkSeq  int
		lastFlush = time.Now()
		chunkErr  error
		// The working-out is buffered like the answer and written down like the answer, so what a
		// reader has seen is in the database; the buffer is what keeps one frame per token off the
		// wire in the first place.
		reasoning         strings.Builder
		lastReasoningPush = time.Now()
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
				requested, err := s.store.CancelConversation(pollCtx, conversation.ID)
				cancelPoll()
				if err == nil && requested {
					stopStream()
					return
				}
			}
		}
	}()

	// persist writes the text received since the last flush and hands back exactly what it
	// wrote, so the wire only ever carries what the database already holds. The working-out
	// follows the same rule: a reader who watched it arrive must not be the only one who has it.
	// A segment is opened the moment it has something in it, never before: what the model thought,
	// then what it said. Nothing is reserved, so nothing has to move out of the way later, and a
	// step that only thought and called a tool leaves no empty reply behind.
	var (
		current       *domain.Message
		lastAssistant *domain.Message
	)
	closeSegment := func(segment *domain.Message) error {
		if segment == nil {
			return nil
		}
		ctx, cancel := writeCtx()
		defer cancel()
		text, err := s.store.Chunks(ctx, segment.ID)
		if err != nil {
			return err
		}
		if _, err := s.store.CompactMessage(ctx, segment.ID, store.Compact{
			Content: text,
			Status:  domain.MessageComplete,
		}, segment.Version); err != nil && !errors.Is(err, store.ErrConflict) {
			return err
		}
		return nil
	}
	open := func(role domain.MessageRole) error {
		if current != nil && current.Role == role {
			return nil
		}
		if err := closeSegment(current); err != nil {
			return err
		}
		opened, err := s.store.OpenSegment(context.WithoutCancel(ctx), conversation.ID, role)
		if err != nil {
			return err
		}
		current, chunkSeq = opened, 0
		if role == domain.RoleAssistant {
			lastAssistant = opened
		}
		return nil
	}
	write := func(held *strings.Builder) (string, error) {
		if held.Len() == 0 || current == nil {
			return "", nil
		}
		text := held.String()
		chunkSeq++
		ctx, cancel := writeCtx()
		defer cancel()
		if err := s.store.AppendChunk(ctx, current.ID, chunkSeq, text); err != nil {
			return "", err
		}
		held.Reset()
		return text, nil
	}
	persist := func() (string, error) {
		text, err := write(&pending)
		if err != nil {
			return "", err
		}
		if text != "" {
			lastFlush = time.Now()
		}
		return text, nil
	}

	result, streamErr := client.Stream(streamCtx, conversation.ModelID, messages, options,
		func(delta provider.Delta) error {
			// The working-out follows the answer's rule exactly: buffered, written down, and only
			// then sent. A reader who watched it arrive must not be the only one who has it —
			// before this, a step that died kept its answer and lost its thinking.
			if delta.Reasoning != "" {
				if err := open(domain.RoleReasoning); err != nil {
					return err
				}
				reasoning.WriteString(delta.Reasoning)
				if reasoning.Len() < chunkFlushBytes &&
					time.Since(lastReasoningPush) < chunkFlushInterval {
					return nil
				}
				held, err := write(&reasoning)
				if err != nil {
					return err
				}
				lastReasoningPush = time.Now()
				return emit(Event{Delta: provider.Delta{Reasoning: held}})
			}
			if err := open(domain.RoleAssistant); err != nil {
				return err
			}
			pending.WriteString(delta.Text)
			if pending.Len() < chunkFlushBytes && time.Since(lastFlush) < chunkFlushInterval {
				return nil
			}
			stored, err := persist()
			if err != nil {
				return err
			}
			return emit(Event{Delta: provider.Delta{Text: stored}})
		})

	// Whatever was still held when the stream ended goes out before the row does, or the last
	// quarter-second of thinking would simply be missing from what the reader saw.
	if tail := reasoning.String(); tail != "" {
		reasoning.Reset()
		_ = emit(Event{Delta: provider.Delta{Reasoning: tail}})
	}

	// The tail is stored before the compaction that needs it; telling the client is best
	// effort, because the stream is already over.
	if tail, err := persist(); err != nil {
		chunkErr = err
	} else if tail != "" {
		_ = emit(Event{Delta: provider.Delta{Text: tail}})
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

	// A step that only asked for tools said nothing, so no assistant row was opened for it — and
	// the calls it made are rows that need one: a call hangs on the turn that asked for it, and a
	// transcript with a call and no turn is a request no endpoint accepts. The row is opened here,
	// empty, so the calls have somewhere to belong.
	if current == nil && len(result.ToolCalls) > 0 && !stopped && streamErr == nil {
		if err := open(domain.RoleAssistant); err != nil {
			return nil, result, err
		}
	}

	if result.Text == "" && (streamErr != nil || stopped) {
		s.discard(ctx, current)
		if stopped {
			return nil, result, ErrCancelled
		}
		return nil, result, streamErr
	}
	if chunkErr != nil {
		s.discard(ctx, current)
		return nil, result, chunkErr
	}

	compactCtx, cancelCompact := writeCtx()
	defer cancelCompact()
	if current != nil {
		text, err := s.store.Chunks(compactCtx, current.ID)
		if err != nil {
			return nil, result, err
		}
		compacted, err := s.store.CompactMessage(compactCtx, current.ID, store.Compact{
			Content:   text,
			Usage:     result.Usage,
			ErrorCode: errorCode,
			Status:    status,
		}, current.Version)
		if errors.Is(err, store.ErrConflict) {
			compacted, err = s.store.GetMessage(compactCtx, current.ID)
		}
		if err != nil {
			return nil, result, err
		}
		if compacted.Role == domain.RoleAssistant {
			lastAssistant = compacted
		}
	}
	_ = s.store.TouchConversation(compactCtx, conversation.ID)
	return lastAssistant, result, streamErr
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
		// interruption rather than guessing at a provider error. Both halves come back from the
		// chunks, so a reply that died mid-thought keeps what the reader already saw.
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
	messages := make([]provider.ChatMessage, 0, len(history)+1)
	messages = append(messages, provider.ChatMessage{Role: "system", Content: system})
	// Where the turn in hand starts: what a person last said, and everything after it.
	at := turnInHand(history)
	// Five kinds of message here, three at an endpoint. What was thought rides with the turn that
	// used it; a call is not something to say, so it hangs on the assistant turn that asked for it.
	working, asking := "", -1
	for index, message := range history {
		switch message.Role {
		case domain.RoleReasoning:
			if index >= at {
				working += message.Content
			}
			continue
		case domain.RoleToolCall:
			var body struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			}
			_ = json.Unmarshal([]byte(message.Content), &body)
			if asking >= 0 && asking < len(messages) {
				messages[asking].ToolCalls = append(messages[asking].ToolCalls,
					domain.ToolCall{ID: message.ID, Name: body.Name, Arguments: body.Arguments})
			}
			continue
		}
		entry := provider.ChatMessage{Role: string(message.Role), Content: message.Content}
		if message.Role == domain.RoleToolResult {
			entry.Role = "tool"
			entry.ToolCallID = message.ToolCallID
		}
		if message.Role == domain.RoleAssistant {
			entry.ToolCalls = calls[message.ID]
			entry.Reasoning = working
			working = ""
			asking = len(messages)
		}
		messages = append(messages, entry)
	}
	return messages
}
