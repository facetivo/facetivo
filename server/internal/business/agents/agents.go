package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/providers"

	"github.com/facetivo/facetivo/server/internal/business/groups"

	"github.com/facetivo/facetivo/server/internal/business/accounts"

	"github.com/facetivo/facetivo/server/internal/business/contentlanguage"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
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
type Service struct {
	repo      *Repo
	providers *providers.Service
	tools     *tooling.ToolRegistry
	// users answers who a share names, and groups which place it goes to: the dialog searches both,
	// and each module searches its own tables.
	users  *accounts.UserService
	groups Spaces
	// authz answers whether this person administers groups at all, which decides whether the sharing
	// dialog offers every group or only their own.
	authz                 authorization.Overrides
	validateExternalTools func(context.Context, *domain.User, string, []string) error
}

func New(repo *Repo, providers *providers.Service, tools *tooling.ToolRegistry,
	users *accounts.UserService, spaces Spaces, authz authorization.Overrides) *Service {
	return &Service{repo: repo, providers: providers, tools: tools, users: users, groups: spaces,
		authz: authz}
}

func (s *Service) WithExternalTools(validate func(context.Context, *domain.User, string, []string) error) *Service {
	s.validateExternalTools = validate
	return s
}

// Spaces is what an agent asks groups: membership, the principals a grant names, and the group
// picker a sharing dialog draws. Sharing an agent to a place is a question only groups can answer.
type Spaces interface {
	CanSee(ctx context.Context, groupID, userID string) (bool, error)
	VisibleTo(ctx context.Context, actor *domain.User) ([]string, error)
	PrincipalsExist(ctx context.Context, users, groups []string) (bool, error)
	List(ctx context.Context, p groups.ListParams) (groups.ListResult, error)
	ListForUser(ctx context.Context, userID, query string, page, pageSize int) ([]domain.GroupRef, bool, error)
}

// AgentInput is what a form sends. It carries the whole configuration because an agent has no
// partial state worth saving: a half-updated prompt is a run waiting to behave differently from
// what its author meant.
type AgentInput struct {
	// GroupID is the home to create the agent in; empty is the caller's own.
	GroupID string `json:"groupId"`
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
	Tools         []string  `json:"tools"`
	ExternalTools *[]string `json:"externalTools,omitempty"`
	Asks          *bool     `json:"asks"`
	// Starters is a map from content language to up to four questions; the default locale is the
	// fallback. There is no "*" bucket.
	Starters map[string][]string `json:"starters"`
	// Visibility is private (owner and grants) or platform (every active account).
	Visibility domain.AgentVisibility `json:"visibility"`

	ExpectedVersion int64 `json:"expectedVersion"`
}

// List is one page of the agents this person may use. Home narrows it to one space; nil is every
// space the reader can reach. Query is the column's search box.
func (s *Service) List(ctx context.Context, actor *domain.User, home *string, query string, page,
	pageSize int) (AgentListResult, error) {
	visible, err := s.groups.VisibleTo(ctx, actor)
	if err != nil {
		return AgentListResult{}, err
	}
	return s.repo.ListAgentsFor(ctx, AgentListParams{
		UserID: actor.ID, VisibleGroups: visible, Home: home,
		Query: strings.TrimSpace(query), Page: page, PageSize: pageSize,
	})
}

// Get is every agent this person may use, not only the ones they wrote. Access is attached to the
// answer so the page can draw an editor it will refuse, rather than discovering that on save.
// GetAgent and AgentAccess are the two questions a conversation started from an agent asks: what it
// inherits, and whether the person asking may use it. They are the storage reads without an actor
// check, because the caller has already decided who is asking.
func (s *Service) GetAgent(ctx context.Context, id string) (*domain.Agent, error) {
	item, err := s.repo.GetAgent(ctx, id)
	if err != nil {
		return nil, translateAgent(err)
	}
	return item, nil
}

func (s *Service) AgentAccess(ctx context.Context, agentID, userID string) (domain.AgentAccess, error) {
	return s.repo.AgentAccess(ctx, agentID, userID)
}

func (s *Service) Get(ctx context.Context, actor *domain.User, id string) (*domain.Agent, error) {
	access, err := s.repo.AgentAccess(ctx, id, actor.ID)
	if err != nil {
		return nil, err
	}
	item, err := s.repo.GetAgent(ctx, id)
	if err != nil {
		return nil, translateAgent(err)
	}
	// Reaching it through its home is the same question the list asks: may this reader see that
	// group at all. Asked here rather than joined into the access query, so the group's own rules
	// stay in the group module.
	if access == "" && item.GroupID != "" {
		seen, err := s.groups.CanSee(ctx, item.GroupID, actor.ID)
		if err != nil {
			return nil, err
		}
		if seen {
			access = domain.AgentAccessShared
		}
	}
	if access == "" {
		return nil, httpx.ErrNotFound
	}
	item.Access = access
	return item, nil
}

func (s *Service) Create(ctx context.Context, actor *domain.User, in AgentInput) (*domain.Agent, error) {
	locale, err := contentlanguage.Locale(ctx, s.repo.db)
	if err != nil {
		return nil, err
	}
	if locale != "" {
		in.DefaultLocale = locale
	}
	write, err := s.normalize(ctx, in, nil)
	if err != nil {
		return nil, err
	}
	// A home is a group whose members may use the agent, so it has to be one the author is in.
	if home := strings.TrimSpace(in.GroupID); home != "" {
		inGroup, err := s.groups.CanSee(ctx, home, actor.ID)
		if err != nil {
			return nil, err
		}
		if !inGroup {
			return nil, httpx.ValidationError(map[string]string{
				"groupId": "An agent belongs to a group you are in.",
			})
		}
		write.GroupID = home
	}
	if err := s.setExternalSelection(ctx, actor, write.GroupID, in.ExternalTools, nil, &write); err != nil {
		return nil, err
	}
	item, err := s.repo.CreateAgent(ctx, actor.ID, write)
	if err != nil {
		return nil, translateAgent(err)
	}
	item.Access = domain.AgentAccessOwner
	return item, nil
}

func (s *Service) Update(ctx context.Context, actor *domain.User, id string,
	in AgentInput) (*domain.Agent, error) {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if current.Access != domain.AgentAccessOwner {
		return nil, httpx.ErrForbidden
	}
	locale, err := contentlanguage.Locale(ctx, s.repo.db)
	if err != nil {
		return nil, err
	}
	if locale != "" {
		in.DefaultLocale = locale
	}
	write, err := s.normalize(ctx, in, current)
	if err != nil {
		return nil, err
	}
	if err := s.setExternalSelection(ctx, actor, current.GroupID, in.ExternalTools, current.ExternalTools, &write); err != nil {
		return nil, err
	}
	item, err := s.repo.UpdateAgent(ctx, current.ID, write, in.ExpectedVersion)
	if err != nil {
		return nil, translateAgent(err)
	}
	item.Access = domain.AgentAccessOwner
	return item, nil
}

func (s *Service) setExternalSelection(ctx context.Context, actor *domain.User, group string, input *[]string, existing []string, write *Write) error {
	write.ExternalTools = append([]string{}, existing...)
	if input == nil {
		return nil
	}
	write.ExternalTools = slices.Compact(slices.Sorted(slices.Values(*input)))
	added := make([]string, 0, len(write.ExternalTools))
	for _, name := range write.ExternalTools {
		if !slices.Contains(existing, name) {
			added = append(added, name)
		}
	}
	if len(write.ExternalTools) > maxAgentTools {
		return httpx.ValidationError(map[string]string{"externalTools": "Select at most 64 external tools."})
	}
	if len(added) == 0 {
		return nil
	}
	if s.validateExternalTools == nil {
		return httpx.ErrForbidden
	}
	return s.validateExternalTools(ctx, actor, group, added)
}

func (s *Service) Delete(ctx context.Context, actor *domain.User, id string,
	expectedVersion int64) error {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return err
	}
	if current.Access != domain.AgentAccessOwner {
		return httpx.ErrForbidden
	}
	if err := s.repo.DeleteAgent(ctx, id, expectedVersion); err != nil {
		return translateAgent(err)
	}
	return nil
}

// Grants is who may use an agent beyond its owner, or beyond the platform if it is open. Only the
// owner sees or changes the list; a grantee needs no view of the other grantees.
func (s *Service) Grants(ctx context.Context, actor *domain.User, id string) ([]domain.AgentGrant, error) {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if current.Access != domain.AgentAccessOwner {
		return nil, httpx.ErrForbidden
	}
	return s.repo.AgentGrants(ctx, id)
}

// SetGrants writes the whole list. The principals are checked here rather than by the foreign key
// because a grant has a polymorphic target: the table cannot know whether a uuid should name a
// person or a group.
func (s *Service) SetGrants(ctx context.Context, actor *domain.User, id string,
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
	found, err := s.groups.PrincipalsExist(ctx, users, groups)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, httpx.ValidationError(map[string]string{
			"grants": "One of those accounts or groups does not exist.",
		})
	}
	if err := s.repo.ReplaceAgentGrants(ctx, current.ID, actor.ID, clean); err != nil {
		return nil, err
	}
	return s.repo.AgentGrants(ctx, current.ID)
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
	Users    []ShareUser  `json:"users"`
	Groups   []ShareGroup `json:"groups"`
	NextPage int          `json:"nextPage,omitempty"`
}

// ShareTargets is the search behind the sharing dialog. A group administrator may name any group;
// everybody else is offered the groups they already belong to, which is the set they can explain.
func (s *Service) ShareTargets(ctx context.Context, actor *domain.User,
	query string, page int) (ShareTargets, error) {
	query = strings.TrimSpace(query)
	page = max(page, 1)
	const usersPerPage, groupsPerPage = 10, 20
	users, err := s.users.List(ctx, accounts.ListParams{
		Query: strings.TrimPrefix(query, "@"), Status: string(domain.StatusActive), ExcludeID: actor.ID,
		Page: page, PageSize: usersPerPage,
	})
	if err != nil {
		return ShareTargets{}, err
	}
	result := ShareTargets{
		Users:    make([]ShareUser, 0, len(users.Items)),
		Groups:   make([]ShareGroup, 0, groupsPerPage),
		NextPage: platformdb.NextPage(page, usersPerPage, users.Total),
	}
	// The general users directory clamps a page beyond its end back to the final one.
	// That page is already loaded here if the group results continue further.
	if users.Page == page {
		for _, user := range users.Items {
			result.Users = append(result.Users, ShareUser{
				ID: user.ID, Name: user.Name, Username: user.Username,
			})
		}
	}

	manageGroups, err := authorization.Allow(ctx, s.authz, actor, domain.PermGroupsUpdate)
	if err != nil {
		return ShareTargets{}, err
	}
	if manageGroups {
		found, err := s.groups.List(ctx, groups.ListParams{Query: query, Page: page, PageSize: groupsPerPage})
		if err != nil {
			return ShareTargets{}, err
		}
		for _, group := range found.Items {
			result.Groups = append(result.Groups, ShareGroup{ID: group.ID, Name: group.Name})
		}
		result.NextPage = max(result.NextPage, platformdb.NextPage(page, groupsPerPage, found.Total))
	} else {
		found, more, err := s.groups.ListForUser(ctx, actor.ID, query, page, groupsPerPage)
		if err != nil {
			return ShareTargets{}, err
		}
		for _, group := range found {
			result.Groups = append(result.Groups, ShareGroup{ID: group.ID, Name: group.Name})
		}
		if more {
			result.NextPage = page + 1
		}
	}
	return result, nil
}

// Tools is the catalogue a person choosing between them reads. It is the domain tools only: the
// harness's two are not choices, and a page that listed them would be offering a switch whose off
// position breaks the catalogue itself.
func (s *Service) Tools() []domain.ToolInfo {
	return s.tools.Listing()
}

// normalize is the one place an agent's configuration is checked. It answers with the row to write
// or every field that is wrong at once, because a form that fixes one error per save is a form
// somebody gives up on.
func (s *Service) normalize(ctx context.Context, in AgentInput,
	current *domain.Agent) (Write, error) {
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

	name, problem := domain.NormalizeContent(in.Name, maxAgentNameRunes)
	if problem != "" {
		fields["name"] = problem
	}
	if name[defaultLocale] == "" {
		fields["name"] = "Give the agent a name in its default language."
	}

	description, problem := domain.NormalizeContent(in.Description, maxAgentDescriptionRunes)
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
			return Write{}, err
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
		return Write{}, httpx.ValidationError(fields)
	}
	return Write{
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

func translateAgent(err error) error {
	switch {
	case errors.Is(err, ErrNameTaken):
		return httpx.ValidationError(map[string]string{
			"name": "An agent with this name already exists.",
		})
	case errors.Is(err, platformdb.ErrConflict):
		return httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return httpx.ErrNotFound
	}
	return err
}
