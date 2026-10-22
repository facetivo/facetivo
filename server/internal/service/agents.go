package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// An agent is a note, not a document: a name somebody can pick from a list, and instructions that
// fit in a prompt. The limits are the shape of the thing rather than a paranoid ceiling.
const (
	maxAgentNameRunes        = 80
	maxAgentDescriptionRunes = 500
	maxAgentPromptRunes      = 32000
	maxAgentIconRunes        = 32
	maxAgentTools            = 64
	maxAgentStarters         = 4
	maxAgentStarterRunes     = 200
)

// AgentService owns saved agents. Access is by ownership, not by capability: an agent belongs to
// the person who saved it, and it holds nobody else's data.
type AgentService struct {
	store     *store.Store
	providers *ProviderService
	tools     *ToolRegistry
}

func NewAgentService(s *store.Store, providers *ProviderService, tools *ToolRegistry) *AgentService {
	return &AgentService{store: s, providers: providers, tools: tools}
}

// AgentInput is what a form sends. It carries the whole configuration because an agent has no
// partial state worth saving: a half-updated prompt is a run waiting to behave differently from
// what its author meant.
type AgentInput struct {
	Name            string                 `json:"name"`
	Description     string                 `json:"description"`
	Icon            string                 `json:"icon"`
	ProviderID      string                 `json:"providerId"`
	ModelID         string                 `json:"modelId"`
	ContextWindow   int                    `json:"contextWindow"`
	ReasoningEffort domain.ReasoningEffort `json:"reasoningEffort"`
	SystemPrompt    string                 `json:"systemPrompt"`
	// Tools is an allowlist. Null means every tool; an empty array means none. A form with
	// switches has to distinguish the two, so the wire does too.
	Tools    []string `json:"tools"`
	Asks     *bool    `json:"asks"`
	Starters []string `json:"starters"`

	ExpectedVersion int64 `json:"expectedVersion"`
}

func (s *AgentService) List(ctx context.Context, actor *domain.User) ([]domain.Agent, error) {
	return s.store.ListAgents(ctx, actor.ID)
}

func (s *AgentService) Get(ctx context.Context, actor *domain.User, id string) (*domain.Agent, error) {
	item, err := s.store.GetAgent(ctx, id)
	if err != nil {
		return nil, translateAgent(err)
	}
	if item.OwnerID != actor.ID {
		return nil, httpx.ErrNotFound
	}
	return item, nil
}

func (s *AgentService) Create(ctx context.Context, actor *domain.User, in AgentInput) (*domain.Agent, error) {
	if err := requireCapability(ctx, s.store, actor, domain.PermAgentsCreate); err != nil {
		return nil, err
	}
	write, err := s.normalize(ctx, in, nil)
	if err != nil {
		return nil, err
	}
	item, err := s.store.CreateAgent(ctx, actor.ID, write)
	if err != nil {
		return nil, translateAgent(err)
	}
	return item, nil
}

func (s *AgentService) Update(ctx context.Context, actor *domain.User, id string,
	in AgentInput) (*domain.Agent, error) {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	write, err := s.normalize(ctx, in, current)
	if err != nil {
		return nil, err
	}
	item, err := s.store.UpdateAgent(ctx, current.ID, write, in.ExpectedVersion)
	if err != nil {
		return nil, translateAgent(err)
	}
	return item, nil
}

func (s *AgentService) Delete(ctx context.Context, actor *domain.User, id string,
	expectedVersion int64) error {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return err
	}
	if err := s.store.DeleteAgent(ctx, id, expectedVersion); err != nil {
		return translateAgent(err)
	}
	return nil
}

// Tools is the catalogue a person choosing between them reads. It is the domain tools only: the
// harness's two are not choices, and a page that listed them would be offering a switch whose off
// position breaks the catalogue itself.
func (s *AgentService) Tools() []domain.ToolInfo {
	return s.tools.Listing()
}

// normalize is the one place an agent's configuration is checked. It answers with the row to write
// or every field that is wrong at once, because a form that fixes one error per save is a form
// somebody gives up on.
func (s *AgentService) normalize(ctx context.Context, in AgentInput,
	current *domain.Agent) (store.AgentWrite, error) {
	fields := map[string]string{}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		fields["name"] = "Give the agent a name."
	} else if len([]rune(name)) > maxAgentNameRunes {
		fields["name"] = fmt.Sprintf("Keep the name under %d characters.", maxAgentNameRunes)
	}

	description := strings.TrimSpace(in.Description)
	if len([]rune(description)) > maxAgentDescriptionRunes {
		fields["description"] = fmt.Sprintf("Keep the description under %d characters.", maxAgentDescriptionRunes)
	}

	icon := strings.TrimSpace(in.Icon)
	if len([]rune(icon)) > maxAgentIconRunes {
		fields["icon"] = "That is not a name for a picture."
	}

	prompt := strings.TrimSpace(in.SystemPrompt)
	if len([]rune(prompt)) > maxAgentPromptRunes {
		fields["systemPrompt"] = fmt.Sprintf("Keep the instructions under %d characters.", maxAgentPromptRunes)
	}

	// The provider and the model are one decision, and the model belongs to the provider: a model
	// id is only meaningful against the endpoint that serves it.
	providerID := strings.TrimSpace(in.ProviderID)
	modelID := strings.TrimSpace(in.ModelID)
	var model *domain.ProviderModel
	switch {
	case providerID == "":
		fields["providerId"] = "Pick a provider."
	case modelID == "":
		fields["modelId"] = "Pick a model."
	default:
		item, err := s.providers.Get(ctx, providerID)
		if errors.Is(err, httpx.ErrNotFound) {
			fields["providerId"] = "That provider no longer exists."
		} else if err != nil {
			return store.AgentWrite{}, err
		} else if !item.Enabled {
			fields["providerId"] = "That provider is switched off."
		} else {
			for index := range item.Models {
				if item.Models[index].ID == modelID {
					model = &item.Models[index]
					break
				}
			}
			if model == nil {
				fields["modelId"] = "That provider does not serve this model."
			} else if !model.Enabled {
				fields["modelId"] = "That model is switched off."
			}
		}
	}

	contextWindow := in.ContextWindow
	if model != nil && len(model.ContextWindows) > 0 {
		if contextWindow == 0 {
			contextWindow = model.ContextWindows[len(model.ContextWindows)-1].Value
		} else {
			found := false
			for _, option := range model.ContextWindows {
				if option.Value == contextWindow {
					found = true
					break
				}
			}
			if !found {
				fields["contextWindow"] = "Pick one of this model's context windows."
			}
		}
	}

	effort := in.ReasoningEffort
	if model != nil {
		switch {
		case len(model.ReasoningEfforts) == 0:
			effort = ""
		case effort == "":
			effort = model.ReasoningEfforts[0]
		case !slices.Contains(model.ReasoningEfforts, effort):
			fields["reasoningEffort"] = "This model does not offer that reasoning effort."
		}
	}

	// Nil is "every tool" and an empty list is "no tools". The distinction survives the round trip
	// because the field is not `omitempty` and the column stores JSON null rather than SQL NULL.
	var tools []string
	if in.Tools != nil {
		seen := make(map[string]bool, len(in.Tools))
		tools = make([]string, 0, len(in.Tools))
		for _, raw := range in.Tools {
			tool := strings.TrimSpace(raw)
			if tool == "" || seen[tool] {
				continue
			}
			if !s.tools.SelectableTool(tool) {
				fields["tools"] = fmt.Sprintf("%q is not a tool this build offers.", tool)
				continue
			}
			seen[tool] = true
			tools = append(tools, tool)
		}
		if len(tools) > maxAgentTools {
			fields["tools"] = fmt.Sprintf("An agent may carry at most %d tools.", maxAgentTools)
		}
		slices.Sort(tools)
	}

	starters := make([]string, 0, min(len(in.Starters), maxAgentStarters))
	seenStarter := map[string]bool{}
	for _, raw := range in.Starters {
		starter := strings.TrimSpace(raw)
		if starter == "" || seenStarter[starter] {
			continue
		}
		if len(starters) == maxAgentStarters {
			fields["starters"] = fmt.Sprintf("At most %d starters.", maxAgentStarters)
			break
		}
		if len([]rune(starter)) > maxAgentStarterRunes {
			fields["starters"] = fmt.Sprintf("Keep each starter under %d characters.", maxAgentStarterRunes)
			continue
		}
		seenStarter[starter] = true
		starters = append(starters, starter)
	}

	asks := true
	if current != nil {
		asks = current.Asks
	}
	if in.Asks != nil {
		asks = *in.Asks
	}

	if len(fields) > 0 {
		return store.AgentWrite{}, httpx.ValidationError(fields)
	}
	return store.AgentWrite{
		Name:            name,
		Description:     description,
		Icon:            icon,
		ProviderID:      providerID,
		ModelID:         modelID,
		ContextWindow:   contextWindow,
		ReasoningEffort: effort,
		SystemPrompt:    prompt,
		Tools:           tools,
		Asks:            asks,
		Starters:        starters,
	}, nil
}

func translateAgent(err error) error {
	switch {
	case errors.Is(err, store.ErrAgentNameTaken):
		return httpx.ValidationError(map[string]string{
			"name": "An agent with this name already exists.",
		})
	case errors.Is(err, store.ErrConflict):
		return httpx.ErrConflict
	case errors.Is(err, store.ErrNotFound):
		return httpx.ErrNotFound
	}
	return err
}
