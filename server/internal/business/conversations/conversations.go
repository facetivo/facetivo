package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/business/objects"
	"github.com/facetivo/facetivo/server/internal/business/presets"

	"github.com/facetivo/facetivo/server/internal/business/titles"

	"github.com/facetivo/facetivo/server/internal/business/providers"

	"github.com/facetivo/facetivo/server/internal/business/accounts"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/google/uuid"
)

// Service owns workbench threads. Access is by ownership, not by capability: a thread belongs to
// the person who started it.
type Service struct {
	// titles names a thread from its first message. Optional: a build without it keeps the name
	// the thread was opened with.
	titles    *titles.Service
	repo      *store.Repo
	providers *providers.Service
	tools     *tooling.ToolRegistry
	// presets is what a conversation may install into its own prompt. Optional: a build without them
	// runs every conversation on the agent's instructions alone.
	presets  *presets.Service
	briefs   BriefReader
	handbook HandbookDefaultsReader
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
	// putter stores a tool's answer when the call asked for it. Optional: a build without one answers
	// every question and stores none of the answers.
	putter           Putter
	pictures         Pictures
	channelTools     func(context.Context, *domain.User, *domain.Conversation, *domain.TurnSource) ([]tooling.Tool, error)
	reminderAccess   func(context.Context, string, string) error
	externalTools    func(context.Context, *domain.User, *domain.Conversation, *domain.TurnSource) ([]tooling.Tool, error)
	mcpExternalTools func(context.Context, *domain.User, string) ([]tooling.Tool, error)
	executorSlots    chan struct{}
}

func (s *Service) WithExternalTools(resolve func(context.Context, *domain.User, *domain.Conversation, *domain.TurnSource) ([]tooling.Tool, error)) *Service {
	s.externalTools = resolve
	return s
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

func New(repo *store.Repo, providers *providers.Service,
	tools *tooling.ToolRegistry, users *accounts.UserService) *Service {
	// The catalogue arrives rather than being assembled here: a run knows what a tool is for and
	// how to offer it, and nothing about which domains exist. Adding a domain is a provider
	// registered at the composition root, not an edit to this constructor.
	return &Service{repo: repo, providers: providers, tools: tools, users: users, executorSlots: make(chan struct{}, 4)}
}

// Spaces is the group question a thread asks before it is created in one, and the section of the
// prompt a space contributes to the threads answered inside it.
type Spaces interface {
	CanSee(ctx context.Context, groupID, userID string) (bool, error)
	VisibleGroupRefs(ctx context.Context, actor *domain.User) ([]domain.GroupRef, error)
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

// Agents is what a thread started from an agent needs: the agent, read as this person may read it.
//
// One method, because there is one question — may this reader reach this agent at all — and it is
// already answered where the list and the agent page ask it. A second answer here is how an agent
// becomes one somebody can open but not start: `AgentAccess` alone says "was this granted to you",
// which is narrower than the list's "can you see the space it lives in".
type Agents interface {
	Get(ctx context.Context, actor *domain.User, id string) (*domain.Agent, error)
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
func (s *Service) WithTools(tools *tooling.ToolRegistry) *Service {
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
func (s *Service) List(ctx context.Context, actor *domain.User, cursor, groupID, search, agentID string,
	limit int) ([]domain.Conversation, string, error) {
	if agentID != "" {
		id, err := uuid.Parse(agentID)
		if err != nil {
			return nil, "", httpx.ErrNotFound
		}
		agentID = id.String()
	}
	if limit <= 0 {
		limit = defaultPageSize
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	items, err := s.repo.ListConversations(ctx, actor.ID, cursor, groupID, strings.TrimSpace(search), agentID, limit)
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
	item, err := s.ownedConversation(ctx, actor, id)
	if err == nil && item.ChannelPrivate {
		return nil, httpx.ErrNotFound
	}
	return item, err
}

func (s *Service) ownedConversation(ctx context.Context, actor *domain.User, id string) (*domain.Conversation, error) {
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

func (s *Service) Create(ctx context.Context, actor *domain.User, in CreateConversationInput,
	locale string) (*domain.Conversation, error) {
	return s.create(ctx, actor, in, locale, "", "", false)
}

func (s *Service) create(ctx context.Context, actor *domain.User, in CreateConversationInput,
	locale, externalKey, runKey string, channelPrivate bool) (*domain.Conversation, error) {
	title := strings.TrimSpace(in.Title)
	write := store.ConversationWrite{Asks: true}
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
		write = store.ConversationWrite{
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
			ExternalTools:      agent.ExternalTools,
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
		write = store.ConversationWrite{
			GroupID: write.GroupID,
			Title:   title, ProviderID: providerID, ModelID: modelID,
			ContextWindow: in.ContextWindow, ReasoningEffort: in.ReasoningEffort,
			SystemPrompt: strings.TrimSpace(in.SystemPrompt),
			Asks:         true,
		}
	}

	if s.handbook != nil {
		defaults, err := s.handbook.Effective(ctx, actor, write.GroupID, write.AgentID)
		if err != nil {
			return nil, err
		}
		write.HandbookDefaults = defaults
	}
	write.ExternalThreadKey = externalKey
	write.IntegrationRunKey = runKey
	write.ChannelPrivate = channelPrivate
	var item *domain.Conversation
	var err error
	if runKey != "" {
		item, err = s.repo.CreateTriggeredConversation(ctx, actor.ID, write, nil)
	} else {
		item, err = s.repo.CreateConversation(ctx, actor.ID, write)
	}
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ValidationError(map[string]string{"providerId": "That provider no longer exists."})
	}
	return item, err
}

// agentFor is the ownership check a thread from an agent makes: an agent is somebody's, and a
// person cannot start a thread from one they cannot see. It will read a grant as well when agents
// are shared; today the only owner is the author.
func (s *Service) agentFor(ctx context.Context, actor *domain.User, id string) (*domain.Agent, error) {
	// Nothing is decided here: the rule is the one the list, the agent page and this all share, so
	// that an agent offered by a space can be started from that space.
	return s.agents.Get(ctx, actor, id)
}

func (s *Service) Update(ctx context.Context, actor *domain.User, id string, in UpdateConversationInput) (*domain.Conversation, error) {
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

func conversationFailure(err error) error {
	if errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	return err
}
