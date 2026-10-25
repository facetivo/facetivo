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

// Content is keyed by the interface languages the build supports, not by an open-ended tag
// namespace: the editor can only present a language from its catalog, and the reader can only ask
// for one of them. `domain.ContentLocales` is the server half of that catalog.

// AgentService owns saved agents. An agent belongs to the person who saved it; other people may
// use it through a grant or because it is open to the platform, but only the owner edits it and
// decides who else may. A run is always authorized as the person running it.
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
	// GroupID is the home to create the agent in; absent or empty is the caller's own. A home the
	// caller is not in is refused — an agent in a group is used by that group.
	GroupID *string `json:"groupId"`
	// Name and description are authored copy keyed by content language. DefaultLocale is the
	// reader's fallback and the source of the unique name.
	Name          map[string]string `json:"name"`
	Description   map[string]string `json:"description"`
	DefaultLocale string            `json:"defaultLocale"`
	// SystemPrompt is one string, not a content map: the prompt is behaviour shared by every
	// language, and translating it would make each language a different agent.
	SystemPrompt string `json:"systemPrompt"`

	Icon            string                 `json:"icon"`
	ProviderID      string                 `json:"providerId"`
	ModelID         string                 `json:"modelId"`
	ContextWindow   int                    `json:"contextWindow"`
	ReasoningEffort domain.ReasoningEffort `json:"reasoningEffort"`
	// Tools is an allowlist. Null means every tool; an empty array means none. A form with
	// switches has to distinguish the two, so the wire does too.
	Tools []string `json:"tools"`
	Asks  *bool    `json:"asks"`
	// Starters is a map from content language to up to four questions; the default locale is the
	// fallback. There is no "*" bucket.
	Starters map[string][]string `json:"starters"`
	// Visibility is private (owner and grants) or platform (every active account).
	Visibility domain.AgentVisibility `json:"visibility"`

	ExpectedVersion int64 `json:"expectedVersion"`
}

func (s *AgentService) List(ctx context.Context, actor *domain.User) ([]domain.Agent, error) {
	return s.store.ListAgentsFor(ctx, actor.ID)
}

// Get is every agent this person may use, not only the ones they wrote. Access is attached to the
// answer so the page can draw an editor it will refuse, rather than discovering that on save.
func (s *AgentService) Get(ctx context.Context, actor *domain.User, id string) (*domain.Agent, error) {
	access, err := s.store.AgentAccess(ctx, id, actor.ID)
	if err != nil {
		return nil, err
	}
	if access == "" {
		return nil, httpx.ErrNotFound
	}
	item, err := s.store.GetAgent(ctx, id)
	if err != nil {
		return nil, translateAgent(err)
	}
	item.Access = access
	return item, nil
}

func (s *AgentService) Create(ctx context.Context, actor *domain.User, in AgentInput) (*domain.Agent, error) {
	write, err := s.normalize(ctx, in, nil)
	if err != nil {
		return nil, err
	}
	// A home is a group whose members may use the agent, so it has to be one the author is in.
	if in.GroupID != nil && strings.TrimSpace(*in.GroupID) != "" {
		home := strings.TrimSpace(*in.GroupID)
		inGroup, err := s.store.IsGroupMember(ctx, home, actor.ID)
		if err != nil {
			return nil, err
		}
		if !inGroup {
			return nil, httpx.ValidationError(map[string]string{
				"groupId": "An agent belongs to a group you are in.",
			})
		}
		write.GroupID = &home
	}
	item, err := s.store.CreateAgent(ctx, actor.ID, write)
	if err != nil {
		return nil, translateAgent(err)
	}
	item.Access = domain.AgentAccessOwner
	return item, nil
}

func (s *AgentService) Update(ctx context.Context, actor *domain.User, id string,
	in AgentInput) (*domain.Agent, error) {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if current.Access != domain.AgentAccessOwner {
		return nil, httpx.ErrForbidden
	}
	write, err := s.normalize(ctx, in, current)
	if err != nil {
		return nil, err
	}
	item, err := s.store.UpdateAgent(ctx, current.ID, write, in.ExpectedVersion)
	if err != nil {
		return nil, translateAgent(err)
	}
	item.Access = domain.AgentAccessOwner
	return item, nil
}

func (s *AgentService) Delete(ctx context.Context, actor *domain.User, id string,
	expectedVersion int64) error {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return err
	}
	if current.Access != domain.AgentAccessOwner {
		return httpx.ErrForbidden
	}
	if err := s.store.DeleteAgent(ctx, id, expectedVersion); err != nil {
		return translateAgent(err)
	}
	return nil
}

// Grants is who may use an agent beyond its owner, or beyond the platform if it is open. Only the
// owner sees or changes the list; a grantee needs no view of the other grantees.
func (s *AgentService) Grants(ctx context.Context, actor *domain.User, id string) ([]domain.AgentGrant, error) {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if current.Access != domain.AgentAccessOwner {
		return nil, httpx.ErrForbidden
	}
	return s.store.AgentGrants(ctx, id)
}

// SetGrants writes the whole list. The principals are checked here rather than by the foreign key
// because a grant has a polymorphic target: the table cannot know whether a uuid should name a
// person or a group.
func (s *AgentService) SetGrants(ctx context.Context, actor *domain.User, id string,
	grants []domain.AgentGrant) ([]domain.AgentGrant, error) {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if current.Access != domain.AgentAccessOwner {
		return nil, httpx.ErrForbidden
	}

	users := make([]string, 0, len(grants))
	groups := make([]string, 0, len(grants))
	seen := map[string]bool{}
	clean := make([]domain.AgentGrant, 0, len(grants))
	for _, grant := range grants {
		principalID := strings.TrimSpace(grant.PrincipalID)
		if principalID == "" {
			return nil, httpx.ValidationError(map[string]string{
				"grants": "Every grant needs somebody to grant it to.",
			})
		}
		key := string(grant.PrincipalType) + ":" + principalID
		if seen[key] {
			continue
		}
		switch grant.PrincipalType {
		case domain.PrincipalUser:
			users = append(users, principalID)
		case domain.PrincipalGroup:
			groups = append(groups, principalID)
		default:
			return nil, httpx.ValidationError(map[string]string{
				"grants": "A grant goes to a person or to a group.",
			})
		}
		seen[key] = true
		clean = append(clean, domain.AgentGrant{PrincipalType: grant.PrincipalType, PrincipalID: principalID})
	}
	found, err := s.store.PrincipalsExist(ctx, users, groups)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, httpx.ValidationError(map[string]string{
			"grants": "One of those accounts or groups does not exist.",
		})
	}
	if err := s.store.ReplaceAgentGrants(ctx, current.ID, actor.ID, clean); err != nil {
		return nil, err
	}
	return s.store.AgentGrants(ctx, current.ID)
}

// ShareUser and ShareGroup are the picker's view: enough to choose somebody, no email or role.
// The directory is visible to signed-in people because sharing an agent with a colleague requires
// finding the colleague; what a grant then permits is still only use of that one agent.
type ShareUser struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
}

type ShareGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ShareTargets struct {
	Users  []ShareUser  `json:"users"`
	Groups []ShareGroup `json:"groups"`
}

// ShareTargets is the search behind the sharing dialog. A group administrator may name any group;
// everybody else is offered the groups they already belong to, which is the set they can explain.
func (s *AgentService) ShareTargets(ctx context.Context, actor *domain.User,
	query string) (ShareTargets, error) {
	query = strings.TrimSpace(query)
	users, err := s.store.List(ctx, store.ListParams{
		Query: query, Status: string(domain.StatusActive), Page: 1, PageSize: 10,
	})
	if err != nil {
		return ShareTargets{}, err
	}
	result := ShareTargets{
		Users:  make([]ShareUser, 0, len(users.Items)),
		Groups: make([]ShareGroup, 0, 10),
	}
	for _, user := range users.Items {
		if user.ID == actor.ID {
			continue
		}
		result.Users = append(result.Users, ShareUser{
			ID: user.ID, Name: user.Name, Username: user.Username,
		})
	}

	manageGroups, err := holdsCapability(ctx, s.store, actor, domain.PermGroupsUpdate)
	if err != nil {
		return ShareTargets{}, err
	}
	if manageGroups {
		groups, err := s.store.ListGroups(ctx, store.GroupListParams{
			Query: query, Page: 1, PageSize: 20,
		})
		if err != nil {
			return ShareTargets{}, err
		}
		for _, group := range groups.Items {
			result.Groups = append(result.Groups, ShareGroup{ID: group.ID, Name: group.Name})
		}
	} else {
		groups, err := s.store.ListGroupsForUser(ctx, actor.ID, query, 20)
		if err != nil {
			return ShareTargets{}, err
		}
		for _, group := range groups {
			result.Groups = append(result.Groups, ShareGroup{ID: group.ID, Name: group.Name})
		}
	}
	return result, nil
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

	defaultLocale := strings.ToLower(strings.TrimSpace(in.DefaultLocale))
	if defaultLocale == "" {
		if current != nil && current.DefaultLocale != "" {
			defaultLocale = current.DefaultLocale
		} else {
			defaultLocale = domain.DefaultContentLocale
		}
	}
	if !domain.IsContentLocale(defaultLocale) {
		fields["defaultLocale"] = "Pick one of the interface languages this build supports."
	}

	name, problem := normalizeContentMap(in.Name, maxAgentNameRunes)
	if problem != "" {
		fields["name"] = problem
	}
	if name[defaultLocale] == "" {
		fields["name"] = "Give the agent a name in its default language."
	}

	description, problem := normalizeContentMap(in.Description, maxAgentDescriptionRunes)
	if problem != "" {
		fields["description"] = problem
	}
	systemPrompt := strings.TrimSpace(in.SystemPrompt)
	if len([]rune(systemPrompt)) > maxAgentPromptRunes {
		fields["systemPrompt"] = fmt.Sprintf("Keep the instructions under %d characters.",
			maxAgentPromptRunes)
	}

	icon := strings.TrimSpace(in.Icon)
	if len([]rune(icon)) > maxAgentIconRunes {
		fields["icon"] = "That is not a name for a picture."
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

	starters := make(map[string][]string, len(in.Starters))
	for rawLocale, values := range in.Starters {
		locale := strings.ToLower(strings.TrimSpace(rawLocale))
		if !domain.IsContentLocale(locale) {
			fields["starters"] = "Write starters in one of the interface languages this build supports."
			continue
		}
		set := make([]string, 0, min(len(values), maxAgentStarters))
		seenStarter := map[string]bool{}
		for _, raw := range values {
			starter := strings.TrimSpace(raw)
			if starter == "" || seenStarter[starter] {
				continue
			}
			if len([]rune(starter)) > maxAgentStarterRunes {
				fields["starters"] = fmt.Sprintf("Keep each starter under %d characters.",
					maxAgentStarterRunes)
				continue
			}
			if len(set) == maxAgentStarters {
				fields["starters"] = fmt.Sprintf("At most %d starters per language.",
					maxAgentStarters)
				break
			}
			seenStarter[starter] = true
			set = append(set, starter)
		}
		if len(set) > 0 {
			starters[locale] = set
		}
	}

	visibility := in.Visibility
	if visibility == "" {
		if current != nil {
			visibility = current.Visibility
		} else {
			visibility = domain.AgentPrivate
		}
	}
	if !visibility.Valid() {
		fields["visibility"] = "An agent is private or open to the platform."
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
		SystemPrompt:    systemPrompt,
		DefaultLocale:   defaultLocale,
		Icon:            icon,
		ProviderID:      providerID,
		ModelID:         modelID,
		ContextWindow:   contextWindow,
		ReasoningEffort: effort,
		Tools:           tools,
		Asks:            asks,
		Starters:        starters,
		Visibility:      visibility,
	}, nil
}

// normalizeContentMap trims a language map and drops empty values. A language this build does not
// show is a validation error rather than silently stored content nobody can edit.
//
// The problem comes back as a sentence instead of being written into a field map, because the
// caller is the one that knows what else to say about it: an agent's name is a field of the form,
// and one column's display names are a line in a list of forty.
func normalizeContentMap(input map[string]string, maxRunes int) (map[string]string, string) {
	values := make(map[string]string, len(input))
	for rawLocale, rawText := range input {
		locale := strings.ToLower(strings.TrimSpace(rawLocale))
		text := strings.TrimSpace(rawText)
		if text == "" {
			continue
		}
		if !domain.IsContentLocale(locale) {
			return nil, "Write this in one of the interface languages this build supports."
		}
		if len([]rune(text)) > maxRunes {
			return nil, fmt.Sprintf("Keep each language version under %d characters.", maxRunes)
		}
		values[locale] = text
	}
	return values, ""
}

// localizedText is the reader's view of a content map: exact language, then its base tag, then the
// agent's default locale. The page uses the same rule for the list; the conversation uses it for
// its title, system prompt and agent name.
func localizedText(values map[string]string, defaultLocale, locale string) string {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if value := values[locale]; value != "" {
		return value
	}
	if base := strings.SplitN(locale, "-", 2)[0]; base != locale {
		if value := values[base]; value != "" {
			return value
		}
	}
	return values[defaultLocale]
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
