package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/business/objects"
	"github.com/facetivo/facetivo/server/internal/business/presets"

	"github.com/facetivo/facetivo/server/internal/business/titles"

	"github.com/facetivo/facetivo/server/internal/business/providers"

	"github.com/facetivo/facetivo/server/internal/business/accounts"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// Service owns workbench threads. Access is by ownership, not by capability: a thread belongs to
// the person who started it.
type Service struct {
	// titles names a thread from its first message. Optional: a build without it keeps the name
	// the thread was opened with.
	titles    *titles.Service
	repo      *Repo
	providers *providers.Service
	tools     *ToolRegistry
	// presets is what a conversation may install into its own prompt. Optional: a build without them
	// runs every conversation on the agent's instructions alone.
	presets *presets.Service
	// users reloads the person a run is answering for, so a session suspended while they were
	// removed stops rather than finishing as somebody who is no longer there.
	users *accounts.UserService
	// spaces answers whether this person may open a thread in a group.
	spaces Spaces
	// objects is what a share needs from the object store: the pictures it points at, and a place to
	// put copies of them. Optional: a build without it publishes text only.
	objects Objects
	// agents answers what a thread started from an agent inherits, and who may use that agent.
	agents Agents
	// connectors answers what a channel binding may use. Optional: a build without channels has no
	// binding rows and no channel tool.
	connectors ConnectorLookup
	// putter stores a tool's answer when the call asked for it. Optional: a build without one answers
	// every question and stores none of the answers.
	putter   Putter
	pictures Pictures
}

// Putter is where an answer goes when a call says to put it away.
//
// The tool does not do this itself, and does not know it happens: `put` is read here, from the
// arguments every call already carries, and the id is put back into the result the model reads. A
// domain that had to store its own answer would be a domain that knows where answers live.
type Putter interface {
	PutObject(ctx context.Context, actor *domain.User, object tooling.StoredObject) (string, error)
}

// Pictures is where a turn's pictures are read back from: a message carries their ids, and a model
// needs the bytes.
type Pictures interface {
	Get(ctx context.Context, actor *domain.User, id string) (*domain.Object, error)
	Body(ctx context.Context, item *domain.Object) ([]byte, error)
}

// WithPictures is what a build has when a turn may carry pictures at all.
func (s *Service) WithPictures(pictures Pictures) *Service {
	s.pictures = pictures
	return s
}

// WithPutter is what a build has when a run may put away what it was given.
func (s *Service) WithPutter(putter Putter) *Service {
	s.putter = putter
	return s
}

// ConnectorLookup is the small part of channels a conversation needs: who owns one, and whether a
// destination is one the channel has actually heard from.
type ConnectorLookup interface {
	Connector(ctx context.Context, id, owner string) (*domain.Connector, error)
	KnownDestination(ctx context.Context, connectorID, chatType, chatID string) (bool, error)
}

func (s *Service) WithConnectors(connectors ConnectorLookup) *Service {
	s.connectors = connectors
	return s
}

func New(repo *Repo, providers *providers.Service,
	tools *ToolRegistry, users *accounts.UserService) *Service {
	// The catalogue arrives rather than being assembled here: a run knows what a tool is for and
	// how to offer it, and nothing about which domains exist. Adding a domain is a provider
	// registered at the composition root, not an edit to this constructor.
	return &Service{repo: repo, providers: providers, tools: tools, users: users}
}

// Spaces is the group question a thread asks before it is created in one, and the section of the
// prompt a space contributes to the threads answered inside it.
type Spaces interface {
	CanSee(ctx context.Context, groupID, userID string) (bool, error)
	InstructionsOf(ctx context.Context, groupID string) (string, error)
}

// Objects is the part of the object store a share uses: one picture it may read, the bytes of it,
// a copy written under the link's own prefix, and a read that trusts that prefix.
type Objects interface {
	Get(ctx context.Context, actor *domain.User, id string) (*domain.Object, error)
	Body(ctx context.Context, item *domain.Object) ([]byte, error)
	Put(ctx context.Context, actor *domain.User, in objects.PutInput) (*domain.Object, error)
	BodyForPrefix(ctx context.Context, prefix, id string) (*domain.Object, []byte, error)
	// List and Delete are how a revoked link takes its copies with it.
	List(ctx context.Context, actor *domain.User, prefix string,
		meta map[string]string, before time.Time, limit int) (objects.Page, error)
	Delete(ctx context.Context, actor *domain.User, id string) error
}

// Agents is what a thread started from an agent needs: the agent itself, and whether this person
// may use it.
type Agents interface {
	GetAgent(ctx context.Context, id string) (*domain.Agent, error)
	AgentAccess(ctx context.Context, agentID, userID string) (domain.AgentAccess, error)
}

// WithSpaces and WithAgents are how the composition root answers those two questions.
func (s *Service) WithSpaces(spaces Spaces) *Service {
	s.spaces = spaces
	return s
}

func (s *Service) WithAgents(agents Agents) *Service {
	s.agents = agents
	return s
}

// WithTitles is how the composition root says this build names threads.
func (s *Service) WithTitles(titles *titles.Service) *Service {
	s.titles = titles
	return s
}

// GetConversation is the thread as storage holds it, with no actor: callers that check ownership
// themselves — notes, which have no capability of their own — read it through this.
func (s *Service) GetConversation(ctx context.Context, id string) (*domain.Conversation, error) {
	return s.repo.GetConversation(ctx, id)
}

// WithTools is how the composition root hands the catalogue in after the fact: the catalogue holds
// the preset tools, and those install into a thread, so one of the two has to be built first.
func (s *Service) WithTools(tools *ToolRegistry) *Service {
	s.tools = tools
	return s
}

// WithObjects is how the composition root says this build has an object store. Without it a share
// publishes the text and leaves the pictures where they were, which is what a deployment without
// object storage can offer.
func (s *Service) WithObjects(objects Objects) *Service {
	s.objects = objects
	return s
}

// WithPresets is how the composition root says this build has presets. Separate from the constructor
// because every existing caller — tests included — is a build where a conversation has none.
func (s *Service) WithPresets(presets *presets.Service) *Service {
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
func (s *Service) List(ctx context.Context, actor *domain.User, cursor, groupID string,
	limit int) ([]domain.Conversation, string, error) {
	if limit <= 0 {
		limit = defaultPageSize
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	items, err := s.repo.ListConversations(ctx, actor.ID, cursor, groupID, limit)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) == limit {
		next = items[len(items)-1].ID
	}
	return items, next, nil
}

func (s *Service) Get(ctx context.Context, actor *domain.User, id string) (*domain.Conversation, error) {
	item, err := s.repo.GetConversation(ctx, id)
	if errors.Is(err, platformdb.ErrNotFound) {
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

// DisableAsks keeps unattended runs from stopping to wait for a browser
// interaction: a scheduler or a message channel has nobody to answer it.
func (s *Service) DisableAsks(ctx context.Context, actor *domain.User, id string) error {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return err
	}
	return s.repo.DisableConversationAsks(ctx, id, actor.ID)
}

func (s *Service) Create(ctx context.Context, actor *domain.User, in CreateConversationInput,
	locale string) (*domain.Conversation, error) {
	title := strings.TrimSpace(in.Title)
	write := ConversationWrite{Asks: true}
	// A scope has to be a group the author is in: it decides what the run may read.
	if scope := strings.TrimSpace(in.GroupID); scope != "" {
		inGroup, err := s.spaces.CanSee(ctx, scope, actor.ID)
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
		if scope := strings.TrimSpace(in.GroupID); scope != "" && scope != agent.GroupID {
			return nil, httpx.ValidationError(map[string]string{
				"groupId": "A thread with an agent works in the agent's own space.",
			})
		}
		agentName := domain.LocalizedText(agent.Name, agent.DefaultLocale, locale)
		if title == "" {
			title = agentName
		}
		write = ConversationWrite{
			// The agent's home is the scope; there is no other one this thread could have.
			GroupID:            agent.GroupID,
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
			title = titles.DefaultConversationTitle
		}
		if !in.ReasoningEffort.Valid() {
			fields["reasoningEffort"] = "Unknown reasoning effort."
		}
		if len(fields) > 0 {
			return nil, httpx.ValidationError(fields)
		}
		write = ConversationWrite{
			GroupID: write.GroupID,
			Title:   title, ProviderID: providerID, ModelID: modelID,
			ContextWindow: in.ContextWindow, ReasoningEffort: in.ReasoningEffort,
			SystemPrompt: strings.TrimSpace(in.SystemPrompt),
			Asks:         true,
		}
	}

	item, err := s.repo.CreateConversation(ctx, actor.ID, write)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ValidationError(map[string]string{"providerId": "That provider no longer exists."})
	}
	return item, err
}

// agentFor is the ownership check a thread from an agent makes: an agent is somebody's, and a
// person cannot start a thread from one they cannot see. It will read a grant as well when agents
// are shared; today the only owner is the author.
func (s *Service) agentFor(ctx context.Context, actor *domain.User,
	id string) (*domain.Agent, error) {
	// A thread may be started from an agent somebody else wrote: a grant, or the platform, is
	// permission to use it. The run is still authorized as the person starting it, never as the
	// author; `docs/agent.md` has the difference between "may reach for it" and "may do it".
	access, err := s.agents.AgentAccess(ctx, id, actor.ID)
	if err != nil {
		return nil, err
	}
	if access == "" {
		return nil, httpx.ErrNotFound
	}
	agent, err := s.agents.GetAgent(ctx, id)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	agent.Access = access
	return agent, nil
}

func (s *Service) Update(ctx context.Context, actor *domain.User, id string, in UpdateConversationInput) (*domain.Conversation, error) {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	id = current.ID

	next := ConversationWrite{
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
	item, err := s.repo.UpdateConversation(ctx, id, next, version)
	switch {
	case errors.Is(err, platformdb.ErrConflict):
		return nil, httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return nil, httpx.ErrNotFound
	case err != nil:
		return nil, err
	}
	return item, nil
}

func (s *Service) Delete(ctx context.Context, actor *domain.User, id string, expectedVersion int64) error {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return err
	}
	id = current.ID
	if expectedVersion == 0 {
		expectedVersion = current.Version
	}
	err = s.repo.DeleteConversation(ctx, id, expectedVersion)
	switch {
	case errors.Is(err, platformdb.ErrConflict):
		return httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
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
func (s *Service) RateMessage(ctx context.Context, actor *domain.User, messageID string, rating int) error {
	if rating < -1 || rating > 1 {
		return httpx.ValidationError(map[string]string{"rating": "Rate a reply up, down, or not at all."})
	}
	conversationID, err := s.repo.MessageConversation(ctx, messageID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := s.Get(ctx, actor, conversationID); err != nil {
		return err
	}
	return s.repo.SetFeedback(ctx, messageID, actor.ID, rating)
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
func (s *Service) PendingQuestion(ctx context.Context, actor *domain.User,
	id string) (*tooling.Await, error) {
	conversation, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	pending, err := s.repo.PendingQuestion(ctx, conversation.ID)
	if err != nil {
		return nil, err
	}
	if pending == nil {
		return nil, nil
	}
	var await tooling.Await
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

// A thread nobody named is called titles.DefaultConversationTitle.

// nameConversation writes what the person called this thread: the first line of what they typed,
// trimmed and cut to something a sidebar can hold. A failure is a warn — the turn is what matters,
// and a thread is usable under the name it was opened with.
// namingTimeout is how long one naming call may take. It is generous because a reasoning model
// thinks before it writes a title, and that thinking is charged to the same call.
const namingTimeout = 20 * time.Second

// nameInBackground puts the thread's own words in the title straight away, then lets a model
// replace them. A list of threads all called "New conversation" is worth nothing while the model
// thinks, and a model that never answers must not leave the thread nameless: the first line is
// already better than the placeholder, and it is what the reader wrote.
func (s *Service) nameInBackground(ctx context.Context, conversation *domain.Conversation, said string) {
	if !titles.Untitled(conversation) {
		return
	}
	// The turn's context ends when the turn does, and both writes outlive it. The lease goes with
	// it: by the time a title lands the turn may have released the very lease it would prove.
	detached := platformdb.WithoutLease(context.WithoutCancel(ctx))
	provisional := titles.Provisional(said)
	named := ""
	if provisional != "" {
		if err := s.repo.SetConversationTitle(detached, conversation.ID, provisional); err != nil {
			httpx.Logger(ctx).Warn("could not set the provisional title",
				"conversation_id", conversation.ID, "error", err)
			return
		}
		named = provisional
	}
	if s.titles == nil {
		return
	}
	go s.replaceTitle(detached, conversation.ID, named, said)
}

// replaceTitle asks the model for a summary and swaps it in only if the title still reads as what
// was written before it — a person renaming the thread while the model thinks keeps their own.
func (s *Service) replaceTitle(ctx context.Context, conversationID, provisional, said string) {
	naming, done := context.WithTimeout(ctx, namingTimeout)
	defer done()
	title := s.titles.Name(naming, said)
	if title == "" {
		httpx.Logger(ctx).Warn("conversation keeps its own words: no title model, or it said nothing",
			"conversation_id", conversationID)
		return
	}
	if title == provisional {
		return
	}
	if _, err := s.repo.SetConversationTitleIf(naming, conversationID, provisional, title); err != nil {
		httpx.Logger(ctx).Warn("could not name the conversation",
			"conversation_id", conversationID, "error", err)
	}
}

// newRuntime is one run's own state: what it has read the arguments of, and where to read
// them. Disclosure lives for the run rather than the conversation — a turn starts with the
// prompt's catalogue and reads what it needs.
//
// The registry is narrowed here, once, to the conversation's own allowlist and to whether it may
// ask. Everything downstream — the prompt, the request's tools, the two checks a call goes
// through — reads that one registry, so there is no second place for the answer to differ.
func (s *Service) newRuntime(ctx context.Context, conversation *domain.Conversation,
	actor *domain.User, locale string) (ToolRuntime, error) {
	// What this conversation may still call, and which turn the clock is on. Residency is the
	// trade between two costs: a schema sent every step for a tool nobody calls, and a schema
	// bought again every turn for one that is in use.
	resident, turn, err := s.repo.ResidentTools(ctx, conversation.ID, toolResidencyTurns)
	if err != nil {
		return ToolRuntime{}, err
	}
	tools := s.tools.For(conversation.Tools, conversation.Asks)
	return ToolRuntime{
		Runtime: tooling.Runtime{
			ConversationID: conversation.ID,
			GroupID:        conversation.GroupID,
			Actor:          actor,
			Disclosed:      resident,
			Turn:           turn,
			Schemas:        tools.Schemas(),
			Locale:         locale,
			Touch: func(ctx context.Context, name string) error {
				return s.repo.TouchTool(ctx, conversation.ID, name, turn, toolResidencyTurns)
			},
		},
		Tools: tools,
	}, nil
}

// runSteps drives the model calls of one turn. It is shared by the paths that start a turn
// and the ones that resume a parked one: from here on they are the same thing.
func (s *Service) runSteps(ctx context.Context, conversation *domain.Conversation,
	client provider.Client, options provider.ChatOptions, rt ToolRuntime,
	assistant *domain.Message) (*domain.Message, error) {
	id := conversation.ID
	var last *domain.Message

	for step := TurnStep(ctx); step < callBudget; step++ {
		if err := ctx.Err(); err != nil {
			return last, err
		}
		requested, err := s.repo.CancelConversation(ctx, id)
		if err != nil {
			return last, err
		}
		if requested {
			return last, ErrCancelled
		}
		if err := s.repo.AdvanceTurn(ctx, step+1); err != nil {
			return last, err
		}
		actor, err := s.users.Get(ctx, rt.Actor.ID)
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

		history, err := s.repo.MessageHistory(ctx, id)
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
		system := Prompt(s.withInstalled(ctx, conversation),
			rt.Tools.Catalogue(), rt.Tools.Instructions(), conversation.Asks)

		compacted, result, streamErr := s.streamStep(ctx, client, rt.Actor, conversation, system, history, options)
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

// partsFor is the newest message that carried pictures, as the pieces it was written in: the tags in
// its text give the order a model reads.
//
// Only the newest: the pictures in a conversation were looked at once, and the transcript keeps them
// where a person can still find them.
func (s *Service) partsFor(ctx context.Context, actor *domain.User,
	history []domain.Message) map[string][]provider.Part {
	if s.pictures == nil || actor == nil {
		return nil
	}
	for at := len(history) - 1; at >= 0; at-- {
		message := history[at]
		if message.Role != domain.RoleUser {
			continue
		}
		refs := pictureRefs(message.Content)
		if len(refs) == 0 {
			continue
		}
		images := make(map[string]provider.Image, len(refs))
		for _, id := range refs {
			item, err := s.pictures.Get(ctx, actor, id)
			if err != nil {
				// A picture that cannot be read is not a reason to lose the words beside it.
				slog.Warn("could not read a picture for the request", "object", id, "error", err)
				continue
			}
			body, err := s.pictures.Body(ctx, item)
			if err != nil {
				slog.Warn("could not read a picture's bytes", "object", id, "error", err)
				continue
			}
			images[id] = provider.Image{Bytes: body, Type: item.ContentType}
		}
		if len(images) == 0 {
			return nil
		}
		return map[string][]provider.Part{message.ID: interleave(message.Content, images)}
	}
	return nil
}

// A message points at a picture with an inline tag: `[[img:<id>]]`, where the id is the object that
// was put away before the message was written.
//
// There is no list of pictures beside the text. The text is what the message contains, and everything
// that needs the pictures — this file, the transcript, the model — reads them from there.
//
// The bracket pair is what leaves ordinary text alone: `[1]` in a paragraph is not a tag, and nobody
// has to escape anything to write about one.
var pictureRef = regexp.MustCompile(`\[\[img:([0-9a-fA-F-]{36})\]\]`)

// pictureRefs is the ids a message points at, in the order it points at them, each once.
func pictureRefs(content string) []string {
	seen := map[string]bool{}
	refs := make([]string, 0, 4)
	for _, found := range pictureRef.FindAllStringSubmatch(content, -1) {
		if !seen[found[1]] {
			seen[found[1]] = true
			refs = append(refs, found[1])
		}
	}
	return refs
}

// withoutPictures is the text with the references taken out: what a reader sees as words.
func withoutPictures(content string) string {
	return pictureRef.ReplaceAllString(content, "")
}

// interleave places each picture where its reference sits, and anything unreferenced after the words
// rather than dropping it: a picture somebody attached is a picture they meant to send.
func interleave(content string, images map[string]provider.Image) []provider.Part {
	parts := make([]provider.Part, 0, len(images)*2+1)
	used := make(map[string]bool, len(images))
	cursor := 0
	for _, found := range pictureRef.FindAllStringSubmatchIndex(content, -1) {
		image, found2 := images[content[found[2]:found[3]]]
		if !found2 || used[content[found[2]:found[3]]] {
			continue
		}
		if words := content[cursor:found[0]]; strings.TrimSpace(words) != "" {
			parts = append(parts, provider.Part{Text: words})
		}
		parts = append(parts, provider.Part{Image: &image})
		used[content[found[2]:found[3]]] = true
		cursor = found[1]
	}
	if words := content[cursor:]; strings.TrimSpace(words) != "" {
		parts = append(parts, provider.Part{Text: words})
	}
	for id, image := range images {
		if !used[id] {
			image := image
			parts = append(parts, provider.Part{Image: &image})
		}
	}
	return parts
}

// streamStep persists and compacts model output using the execution context.// streamStep persists and compacts model output using the execution context.
func (s *Service) streamStep(ctx context.Context, client provider.Client, actor *domain.User,
	conversation *domain.Conversation, system string, history []domain.Message,
	options provider.ChatOptions) (*domain.Message, provider.StreamResult, error) {
	calls, err := s.repo.ToolCallsByMessage(ctx, conversation.ID)
	if err != nil {
		return nil, provider.StreamResult{}, err
	}
	messages := requestMessages(system, history, calls, s.partsFor(ctx, actor, history))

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
				requested, err := s.repo.CancelConversation(pollCtx, conversation.ID)
				cancelPoll()
				if err == nil && requested {
					stopStream()
					return
				}
			}
		}
	}()

	rows := newSegments(s.repo, conversation.ID, writeCtx)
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
		err := s.repo.SetReasoningSignature(signing, rows.lastReasoning.ID, result.ReasoningSignature)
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
	stopped, _ := s.repo.CancelConversation(stopCtx, conversation.ID)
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
		text, err := s.repo.Chunks(compactCtx, rows.current.ID)
		if err != nil {
			return nil, result, err
		}
		compacted, err := s.repo.CompactMessage(compactCtx, rows.current.ID, Compact{
			Content:   text,
			Usage:     result.Usage,
			ErrorCode: errorCode,
			Status:    status,
		}, rows.current.Version)
		if errors.Is(err, platformdb.ErrConflict) {
			compacted, err = s.repo.GetMessage(compactCtx, rows.current.ID)
		}
		if err != nil {
			return nil, result, err
		}
		if compacted.Role == domain.RoleAssistant {
			rows.lastAssistant = compacted
		}
	}
	if err := s.repo.TouchConversation(compactCtx, conversation.ID); err != nil {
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
func (s *Service) runTool(ctx context.Context, rt ToolRuntime, conversationID string,
	step int, call domain.ToolCall) error {
	recorded, err := s.repo.RecordToolCall(ctx, conversationID, call.Name, call.Arguments)
	if err != nil {
		return err
	}

	actor, err := s.users.Get(ctx, rt.Actor.ID)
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
	stopped, err := s.repo.CancelConversation(ctx, conversationID)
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
	if rt.Touch != nil {
		if err := rt.Touch(ctx, call.Name); err != nil {
			slog.Warn("tool residency not refreshed", "tool", call.Name, "error", err)
		}
	}

	rt.CallID = recorded.ID
	value, err := tool.Invoke(withRuntime(ctx, rt), json.RawMessage(call.Arguments))
	if err != nil {
		// The model asked for something the tool does not do; it gets to read that and retry.
		content, _ := toolFailure(err)
		return s.finishTool(ctx, conversationID, recorded.ID, string(content),
			domain.ToolFailed, "tool_error")
	}

	if await, ok := value.(tooling.Await); ok {
		payload, err := json.Marshal(await)
		if err != nil {
			return err
		}
		if err := s.repo.FinishToolCall(ctx, recorded.ID, string(payload), domain.ToolAwaiting, ""); err != nil {
			return err
		}
		return ErrAwaitingInput
	}

	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	payload = s.putIfAsked(ctx, rt, call.Name, recorded.ID, call.Arguments, payload)
	return s.finishTool(ctx, conversationID, recorded.ID, string(payload), domain.ToolOK, "")
}

// putIfAsked puts an answer away when the call said to, and puts the id where the model will read
// it.
//
// Read from the arguments rather than from a field on every tool's input: what a tool does with what
// it was given is its own business, and this is not. A call that says `put` is saying that
// something else is going to refer to this answer; the id is how, and the answer itself does not
// change shape.
//
// The call it came from goes with it. That reference is what tells a sweep months later whether
// anybody still has a reason to hold these bytes — see objects.Sweep.
func (s *Service) putIfAsked(ctx context.Context, rt ToolRuntime, name, callID, arguments string,
	payload []byte) []byte {
	asked := askedToPut(arguments)
	if s.putter == nil || asked.Put == nil {
		return payload
	}
	// A body that is not an object has nowhere to put an id, and an answer that cannot name what it
	// was stored as is worse than one that was not. `null` reads as a nil map rather than a refusal,
	// which is why this asks for a map and not only for a successful read.
	var envelope map[string]any
	if err := json.Unmarshal(payload, &envelope); err != nil || envelope == nil {
		return payload
	}
	id, err := s.putter.PutObject(ctx, rt.Actor, tooling.StoredObject{
		GroupID: rt.GroupID,
		Kind:    name,
		Origin:  callID,
		Prefix:  asked.Put.Prefix,
		Meta:    asked.Put.Meta,
		Body:    payload,
	})
	if err != nil {
		// The answer is what was asked for. Failing to store it is not failing to answer.
		slog.Warn("storing a tool result failed", "tool", name, "error", err)
		return payload
	}
	envelope["objectId"] = id
	written, err := json.Marshal(envelope)
	if err != nil {
		return payload
	}
	return written
}

// putAsk is what a call asked its answer to be stored as, and where.
//
// One object, so that a prefix with nothing to store is not a shape the arguments can take: where it
// belongs lives inside the decision, which is the only place it means anything.
type putAsk struct {
	Put *struct {
		Prefix string            `json:"prefix"`
		Meta   map[string]string `json:"meta"`
	} `json:"put"`
}

// askedToPut is what the call said, empty for a call that asks for nothing.
func askedToPut(arguments string) putAsk {
	var asked putAsk
	if json.Unmarshal([]byte(arguments), &asked) != nil || asked.Put == nil {
		return putAsk{}
	}
	asked.Put.Prefix = strings.TrimSpace(asked.Put.Prefix)
	return asked
}

func (s *Service) finishTool(ctx context.Context, conversationID, callID,
	content string, status domain.ToolStatus, code string) error {
	return s.repo.FinishToolCall(ctx, callID, content, status, code)
}

func (s *Service) appendToolResult(ctx context.Context, conversationID, callID,
	content string) error {
	_, err := s.repo.AppendToolMessage(ctx, domain.Message{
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
func (s *Service) discard(ctx context.Context, assistant *domain.Message) {
	// A reply that never began has no row: an upstream that failed before its first token leaves
	// nothing to delete, and the caller cannot know that in advance.
	if assistant == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = s.repo.DeleteStreamingMessage(ctx, assistant.ID, assistant.Version)
}

// toolFailure is what a failed call hands back, in the shape the model can act on.
//
// The sentence alone answers "what is wrong" and loses "where": a question refused in three places
// comes back as the same sentence three times, and the paths — `where[2]` — are the half that says
// which clause to fix. They travel as `fields`, the same map a form gets, because a model repairing
// a tree needs the position and not only the rule.
func toolFailure(err error) ([]byte, error) {
	err = httpx.PublicError(err)
	if errors.Is(err, platformdb.ErrConflict) || errors.Is(err, ErrLeaseLost) {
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

// withInstalled is the system message: sections, appended in the order that decides which one wins.
//
//  1. the space — how this team works, said once for the space
//  2. the agent — who is answering, and how
//  3. the installed presets — what this thread is doing
//
// They are appended, not alternatives: an empty section contributes nothing and the rest still
// stands. A later section is the more specific one and is expected to refine what came before, but
// it cannot revoke anything the platform grants — the tool contract is not in this text at all.
//
// A section that fails to read contributes nothing rather than failing the turn: a prompt is not
// the place to discover that somebody tidied up their space.
func (s *Service) withInstalled(ctx context.Context,
	conversation *domain.Conversation) string {
	space := ""
	if conversation.GroupID != "" && s.spaces != nil {
		if text, err := s.spaces.InstructionsOf(ctx, conversation.GroupID); err == nil {
			space = text
		}
	}
	installed := ""
	if s.presets != nil {
		if assembly, err := s.repo.ConversationAssembly(ctx, conversation.ID); err == nil {
			if text, err := s.presets.Installed(ctx, assembly); err == nil {
				installed = text
			}
		}
	}
	text := assembleInstructions(space, conversation.SystemPrompt, installed)
	return joinSections([]string{text, s.channelInstructions(ctx, conversation)})
}

// channelInstructions describes the channels bound to this conversation. It is context, not
// permission: what may be sent, and where, comes from the binding rows the tool reads.
func (s *Service) channelInstructions(ctx context.Context, conversation *domain.Conversation) string {
	if s.connectors == nil {
		return ""
	}
	channels, err := s.repo.Channels(ctx, conversation.ID)
	if err != nil || len(channels) == 0 {
		return ""
	}
	lines := make([]string, 0, len(channels))
	for _, channel := range channels {
		connector, err := s.connectors.Connector(ctx, channel.ChannelID, conversation.CreatedBy)
		if err != nil {
			continue
		}
		destination := channel.ChatType
		if channel.ChatID != "" {
			destination += ":" + channel.ChatID
		}
		lines = append(lines, fmt.Sprintf(
			"### Channel: %s\nUse when: %s\nCall `channel_send` with channelId `%s`.\nDestination: %s",
			connector.Name, channel.Condition, channel.ID, destination))
	}
	if len(lines) == 0 {
		return ""
	}
	return "## Channels\n\n" + strings.Join(lines, "\n\n")
}

// assembleInstructions is the order itself, in one place: the space, then the agent, then what this
// thread installed. It takes the three texts rather than the services so that the order can be read
// — and tested — without a database.
func assembleInstructions(space, agent, installed string) string {
	return joinSections([]string{space, agent, installed})
}

// joinSections is the whole assembly rule: drop what is empty, keep the order, separate with a blank
// line. One function so that the order is stated once rather than remembered at each call.
func joinSections(sections []string) string {
	kept := make([]string, 0, len(sections))
	for _, section := range sections {
		if trimmed := strings.TrimSpace(section); trimmed != "" {
			kept = append(kept, trimmed)
		}
	}
	return strings.Join(kept, "\n\n")
}

// requestMessages is one stored conversation as a request carries it. Shared with compaction,
// because a summary written from a differently-shaped transcript is a summary of something
// else: the calls an earlier step asked for travel on the assistant turn that asked for them,
// and a tool result answering a call that is not there is refused by every provider.
func requestMessages(system string, history []domain.Message,
	calls map[string][]domain.ToolCall, parts map[string][]provider.Part) []provider.ChatMessage {
	return assembleMessages(system, history, calls, parts, true)
}

// wholeMessages is the same request with every reply as it was written.
//
// One caller: the summariser. A summary is stored and read by a person, so a summary written from a
// shortened transcript would put `[chart: …]` into the transcript itself — the one place a
// placeholder must never end up.
func wholeMessages(system string, history []domain.Message,
	calls map[string][]domain.ToolCall) []provider.ChatMessage {
	// No pictures: a summary is words about a conversation, and the pictures stay where a reader can
	// see them.
	return assembleMessages(system, history, calls, nil, false)
}

func assembleMessages(system string, history []domain.Message,
	calls map[string][]domain.ToolCall, parts map[string][]provider.Part, elide bool) []provider.ChatMessage {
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
		content := m.Content
		if elide {
			// What a turn carries, which for a reply is its sentences and the names of what it drew
			// — never the rows behind a chart. This is the request only: the row keeps them, and the
			// transcript a reader sees is the row.
			content = heard(m)
		}
		entry := provider.ChatMessage{Role: string(m.Role), Content: content, Parts: parts[m.ID]}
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

// Presets is what this thread has installed, both as the record and as the texts, so a page can
// draw what the prompt will contain without a second call per id.
func (s *Service) Presets(ctx context.Context,
	conversationID string) (domain.Assembly, []domain.Preset, error) {
	assembly, err := s.repo.ConversationAssembly(ctx, conversationID)
	if err != nil {
		return domain.Assembly{}, nil, err
	}
	installed, err := s.presets.Resolve(ctx, assembly)
	if err != nil {
		return domain.Assembly{}, nil, err
	}
	return assembly, installed, nil
}

// Assembly reports what this conversation has installed.
func (s *Service) Assembly(ctx context.Context, conversationID string) (domain.Assembly, error) {
	return s.repo.ConversationAssembly(ctx, conversationID)
}

// Install puts one preset into the conversation's context and answers with the assembly as it now
// stands.
//
// Installing what is already installed changes nothing — not even the version — because the assembly
// is the prompt's prefix, and a prefix that moves every turn is a cache that never hits. That is also
// why this is safe for a model to call on a hunch: the worst it can do is name something twice.
func (s *Service) Install(ctx context.Context, actor *domain.User, conversationID,
	key string) (domain.Assembly, *domain.Preset, error) {
	preset, err := s.presets.ByKey(ctx, actor, key)
	if err != nil {
		return domain.Assembly{}, nil, err
	}
	if !preset.Enabled {
		return domain.Assembly{}, nil, httpx.NewError(409, "preset_disabled",
			"that preset is turned off")
	}

	assembly, err := s.repo.ConversationAssembly(ctx, conversationID)
	if err != nil {
		return domain.Assembly{}, nil, conversationFailure(err)
	}
	if assembly.Holds(preset.ID) {
		return assembly, preset, nil
	}

	switch preset.Kind {
	case domain.PresetPlaybook:
		// Replacing, not stacking: a context runs one flow. The old one is not "removed" first — it
		// is simply what was in the slot.
		assembly.Playbook = preset.ID
	case domain.PresetGuideline:
		assembly.Guidelines = append(assembly.Guidelines, preset.ID)
	}
	if err := s.repo.SetConversationAssembly(ctx, conversationID, assembly); err != nil {
		return domain.Assembly{}, nil, conversationFailure(err)
	}
	return assembly, preset, nil
}

// Drop takes one preset out. A key that is not installed is not an error: the caller wanted it gone
// and it is gone.
func (s *Service) Drop(ctx context.Context, actor *domain.User, conversationID,
	key string) (domain.Assembly, error) {
	preset, err := s.presets.ByKey(ctx, actor, key)
	if errors.Is(err, httpx.ErrNotFound) {
		return s.repo.ConversationAssembly(ctx, conversationID)
	}
	if err != nil {
		return domain.Assembly{}, err
	}

	assembly, err := s.repo.ConversationAssembly(ctx, conversationID)
	if err != nil {
		return domain.Assembly{}, conversationFailure(err)
	}
	if !assembly.Holds(preset.ID) {
		return assembly, nil
	}
	if assembly.Playbook == preset.ID {
		assembly.Playbook = ""
	}
	kept := make([]string, 0, len(assembly.Guidelines))
	for _, one := range assembly.Guidelines {
		if one != preset.ID {
			kept = append(kept, one)
		}
	}
	assembly.Guidelines = kept
	if err := s.repo.SetConversationAssembly(ctx, conversationID, assembly); err != nil {
		return domain.Assembly{}, err
	}
	return assembly, nil
}

// conversationFailure is the shape the thread's own reads fail in: a missing conversation is a 404,
// everything else is whatever the repository said.
func conversationFailure(err error) error {
	if errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	return err
}
