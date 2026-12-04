package handbook

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

const maxSelections = 100

type GroupAccess interface {
	Access(context.Context, *domain.User, string) (*groups.Access, error)
	CanSee(context.Context, string, string) (bool, error)
}

type AgentAccess interface {
	Get(context.Context, *domain.User, string) (*domain.Agent, error)
}

type Service struct {
	repo   *Repo
	groups GroupAccess
	agents AgentAccess
}

func New(repo *Repo, groups GroupAccess, agents AgentAccess) *Service {
	return &Service{repo: repo, groups: groups, agents: agents}
}

type GroupSettings struct {
	Defaults domain.HandbookDefaults `json:"defaults"`
	Version  int64                   `json:"version"`
	Entries  []Entry                 `json:"entries"`
}

type AgentSettings struct {
	GroupDefaults domain.HandbookDefaults  `json:"groupDefaults"`
	Overrides     domain.HandbookOverrides `json:"overrides"`
	Effective     domain.HandbookDefaults  `json:"effective"`
	Version       int64                    `json:"version"`
	Entries       []Entry                  `json:"entries"`
	available     map[entryRef]entryInfo
}

type Entry struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Kind  entryKind `json:"kind"`
}

type BriefChoice struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Version int64  `json:"version"`
}

type EffectiveSettings struct {
	Effective domain.HandbookDefaults `json:"effective"`
	Briefs    []BriefChoice           `json:"briefs"`
}

func (s *Service) GetGroup(ctx context.Context, actor *domain.User, id string) (GroupSettings, error) {
	id, err := s.groupID(ctx, actor, id, false)
	if err != nil {
		return GroupSettings{}, err
	}
	return s.readGroupWithEntries(ctx, actor.ID, id)
}

func (s *Service) readGroupWithEntries(ctx context.Context, ownerID, id string) (GroupSettings, error) {
	stored, err := s.readGroup(ctx, id)
	if err != nil {
		return GroupSettings{}, err
	}
	requested := entries(defaultSelections(&stored.Defaults))
	available, err := s.repo.available(ctx, id, ownerID, requested)
	stored.Defaults = filterDefaults(stored.Defaults, available)
	stored.Entries = selectedEntries(requested, available)
	return stored, err
}

func (s *Service) SaveGroup(ctx context.Context, actor *domain.User, id string, defaults domain.HandbookDefaults, version int64) (GroupSettings, error) {
	id, err := s.groupID(ctx, actor, id, true)
	if err != nil {
		return GroupSettings{}, err
	}
	selected := defaultSelections(&defaults)
	available, err := s.checkSelections(ctx, actor, id, selected, version, nil)
	if err != nil {
		return GroupSettings{}, err
	}
	version, err = s.repo.write(ctx, groupTable, id, defaults, version)
	if err != nil {
		return GroupSettings{}, err
	}
	return GroupSettings{Defaults: defaults, Version: version, Entries: selectedEntries(entries(selected), available)}, nil
}

func (s *Service) GetAgent(ctx context.Context, actor *domain.User, id string) (AgentSettings, error) {
	agent, err := s.agentEditor(ctx, actor, id)
	if err != nil {
		return AgentSettings{}, err
	}
	return s.readAgent(ctx, actor.ID, agent.GroupID, agent.ID)
}

func (s *Service) SaveAgent(ctx context.Context, actor *domain.User, id string, overrides domain.HandbookOverrides, version int64) (AgentSettings, error) {
	agent, err := s.agentEditor(ctx, actor, id)
	if err != nil {
		return AgentSettings{}, err
	}
	fields := map[string]string{}
	switch overrides.PlaybookMode {
	case domain.HandbookInheritPlaybook, domain.HandbookRemovePlaybook:
		if overrides.PlaybookID != "" {
			fields["playbookId"] = "Only a replacement selects a playbook."
		}
	case domain.HandbookReplacePlaybook:
		if overrides.PlaybookID == "" {
			fields["playbookId"] = "Select a replacement playbook."
		}
	default:
		fields["playbookMode"] = "Choose whether to inherit, replace, or remove the group playbook."
	}
	if _, err := s.checkSelections(ctx, actor, agent.GroupID, overrideSelections(&overrides), version, fields); err != nil {
		return AgentSettings{}, err
	}
	if overlap(overrides.AddedGuidelineIDs, overrides.RemovedGuidelineIDs) {
		fields["removedGuidelineIds"] = "A guideline cannot be both added and removed."
	}
	if overlap(overrides.AddedBriefIDs, overrides.RemovedBriefIDs) {
		fields["removedBriefIds"] = "A brief cannot be both added and removed."
	}
	if len(fields) != 0 {
		return AgentSettings{}, httpx.ValidationError(fields)
	}
	version, err = s.repo.write(ctx, agentTable, agent.ID, overrides, version)
	if err != nil {
		return AgentSettings{}, err
	}
	return s.agentSettings(ctx, actor.ID, agent.GroupID, overrides, version)
}

// Effective computes defaults available to this caller where the conversation runs.
func (s *Service) Effective(ctx context.Context, actor *domain.User, home, agentID string) (domain.HandbookDefaults, error) {
	settings, err := s.effective(ctx, actor, home, agentID)
	return settings.Effective, err
}

// PublishedBriefMetadata rechecks current access to conversation defaults, without loading their bodies.
func (s *Service) PublishedBriefMetadata(ctx context.Context, actor *domain.User, home string, ids []string) ([]domain.Brief, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	allowed, err := s.canReadHome(ctx, actor, home)
	if err != nil || !allowed {
		return nil, err
	}
	return s.repo.briefMetadata(ctx, home, actor.ID, ids)
}

func (s *Service) GetEffective(ctx context.Context, actor *domain.User, home, agentID string) (EffectiveSettings, error) {
	for _, key := range []*string{&home, &agentID} {
		if *key == "" {
			continue
		}
		id, err := uuid.Parse(*key)
		if err != nil {
			return EffectiveSettings{}, httpx.ErrNotFound
		}
		*key = id.String()
	}
	settings, err := s.effective(ctx, actor, home, agentID)
	if err != nil {
		return EffectiveSettings{}, err
	}
	choices := make([]BriefChoice, 0, len(settings.Effective.BriefIDs))
	for _, id := range settings.Effective.BriefIDs {
		info := settings.available[entryRef{id, briefEntry}]
		choices = append(choices, BriefChoice{ID: id, Title: info.title, Version: info.version})
	}
	return EffectiveSettings{Effective: settings.Effective, Briefs: choices}, nil
}

func (s *Service) effective(ctx context.Context, actor *domain.User, home, agentID string) (AgentSettings, error) {
	allowed, err := s.canReadHome(ctx, actor, home)
	if err != nil || !allowed {
		return AgentSettings{Effective: filterDefaults(domain.HandbookDefaults{}, nil)}, err
	}
	if agentID != "" {
		agent, err := s.agents.Get(ctx, actor, agentID)
		if err != nil && !errors.Is(err, httpx.ErrNotFound) && !errors.Is(err, httpx.ErrForbidden) {
			return AgentSettings{}, err
		}
		if agent == nil || agent.GroupID != home || home == "" && agent.OwnerID != actor.ID {
			agentID = ""
		}
	}
	return s.readAgent(ctx, actor.ID, home, agentID)
}

func (s *Service) canReadHome(ctx context.Context, actor *domain.User, home string) (bool, error) {
	if actor == nil || actor.ID == "" {
		return false, httpx.ErrUnauthorized
	}
	if home == "" {
		return true, nil
	}
	return s.groups.CanSee(ctx, home, actor.ID)
}

func (s *Service) readGroup(ctx context.Context, id string) (GroupSettings, error) {
	var settings GroupSettings
	version, err := s.repo.read(ctx, groupTable, id, &settings.Defaults)
	settings.Version = version
	return settings, err
}

func (s *Service) readAgent(ctx context.Context, actorID, home, id string) (AgentSettings, error) {
	overrides := domain.HandbookOverrides{PlaybookMode: domain.HandbookInheritPlaybook}
	version, err := s.repo.read(ctx, agentTable, id, &overrides)
	if err != nil {
		return AgentSettings{}, err
	}
	return s.agentSettings(ctx, actorID, home, overrides, version)
}

func (s *Service) agentSettings(ctx context.Context, actorID, home string, overrides domain.HandbookOverrides, version int64) (AgentSettings, error) {
	group, err := s.readGroup(ctx, home)
	if err != nil {
		return AgentSettings{}, err
	}
	requested := append(entries(defaultSelections(&group.Defaults)), entries(overrideSelections(&overrides))...)
	available, err := s.repo.available(ctx, home, actorID, requested)
	if err != nil {
		return AgentSettings{}, err
	}
	defaults := filterDefaults(group.Defaults, available)
	overrides = filterOverrides(overrides, available)
	return AgentSettings{GroupDefaults: defaults, Overrides: overrides, Effective: merge(defaults, overrides),
		Version: version, Entries: selectedEntries(requested, available), available: available}, nil
}

func (s *Service) groupID(ctx context.Context, actor *domain.User, id string, editing bool) (string, error) {
	if actor == nil || actor.ID == "" {
		return "", httpx.ErrUnauthorized
	}
	groupID, err := uuid.Parse(id)
	if err != nil {
		return "", httpx.ErrNotFound
	}
	access, err := s.groups.Access(ctx, actor, groupID.String())
	if err != nil {
		return "", err
	}
	if !access.CanEnter {
		return "", httpx.ErrNotFound
	}
	if editing && !access.CanEdit {
		return "", httpx.ErrForbidden
	}
	return groupID.String(), nil
}

func (s *Service) agentEditor(ctx context.Context, actor *domain.User, id string) (*domain.Agent, error) {
	if actor == nil || actor.ID == "" {
		return nil, httpx.ErrUnauthorized
	}
	agentID, err := uuid.Parse(id)
	if err != nil {
		return nil, httpx.ErrNotFound
	}
	agent, err := s.agents.Get(ctx, actor, agentID.String())
	if err != nil {
		return nil, err
	}
	if agent.Access != domain.AgentAccessOwner {
		return nil, httpx.ErrForbidden
	}
	if agent.GroupID != "" {
		allowed, err := s.groups.CanSee(ctx, agent.GroupID, actor.ID)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, httpx.ErrNotFound
		}
	}
	return agent, nil
}

type selection struct {
	field  string
	kind   entryKind
	single *string
	list   *[]string
}

func (s selection) ids() []string {
	if s.single != nil {
		if *s.single != "" {
			return []string{*s.single}
		}
		return nil
	}
	return *s.list
}

func defaultSelections(defaults *domain.HandbookDefaults) []selection {
	return []selection{
		{field: "playbookId", kind: playbookEntry, single: &defaults.PlaybookID},
		{field: "guidelineIds", kind: guidelineEntry, list: &defaults.GuidelineIDs},
		{field: "briefIds", kind: briefEntry, list: &defaults.BriefIDs},
	}
}

func overrideSelections(overrides *domain.HandbookOverrides) []selection {
	return []selection{
		{field: "playbookId", kind: playbookEntry, single: &overrides.PlaybookID},
		{field: "addedGuidelineIds", kind: guidelineEntry, list: &overrides.AddedGuidelineIDs},
		{field: "removedGuidelineIds", kind: guidelineEntry, list: &overrides.RemovedGuidelineIDs},
		{field: "addedBriefIds", kind: briefEntry, list: &overrides.AddedBriefIDs},
		{field: "removedBriefIds", kind: briefEntry, list: &overrides.RemovedBriefIDs},
	}
}

func entries(selections []selection) []entryRef {
	var entries []entryRef
	for _, sel := range selections {
		for _, id := range sel.ids() {
			entries = append(entries, entryRef{id: id, kind: sel.kind})
		}
	}
	return entries
}

func (s *Service) checkSelections(ctx context.Context, actor *domain.User, home string, selections []selection, version int64, fields map[string]string) (map[entryRef]entryInfo, error) {
	if fields == nil {
		fields = map[string]string{}
	}
	if version < 0 {
		fields["expectedVersion"] = "Use the current settings version."
	}
	for _, sel := range selections {
		values := sel.ids()
		if len(values) > maxSelections {
			fields[sel.field] = "Select at most 100 entries in each list."
			continue
		}
		seen := map[string]bool{}
		ids := make([]string, 0, len(values))
		for _, value := range values {
			id, err := uuid.Parse(strings.TrimSpace(value))
			if err != nil {
				fields[sel.field] = "Select entries from this workspace."
				break
			}
			if key := id.String(); !seen[key] {
				seen[key] = true
				ids = append(ids, key)
			}
		}
		if sel.list != nil {
			*sel.list = ids
		} else if len(ids) > 0 {
			*sel.single = ids[0]
		}
	}
	if len(fields) != 0 {
		return nil, httpx.ValidationError(fields)
	}
	available, err := s.repo.available(ctx, home, actor.ID, entries(selections))
	if err != nil {
		return nil, err
	}
	for _, sel := range selections {
		for _, id := range sel.ids() {
			if _, ok := available[entryRef{id, sel.kind}]; !ok {
				fields[sel.field] = "Select enabled or published entries of this type from this workspace."
				break
			}
		}
	}
	if len(fields) != 0 {
		return nil, httpx.ValidationError(fields)
	}
	return available, nil
}

func selectedEntries(requested []entryRef, available map[entryRef]entryInfo) []Entry {
	selected := make([]Entry, 0, len(available))
	seen := make(map[entryRef]bool, len(available))
	for _, ref := range requested {
		if info, ok := available[ref]; ok && !seen[ref] {
			selected = append(selected, Entry{ID: ref.id, Title: info.title, Kind: ref.kind})
			seen[ref] = true
		}
	}
	return selected
}

func filterSelections(selections []selection, available map[entryRef]entryInfo) {
	for _, sel := range selections {
		if sel.single != nil {
			if _, ok := available[entryRef{*sel.single, sel.kind}]; !ok {
				*sel.single = ""
			}
			continue
		}
		kept := make([]string, 0, len(*sel.list))
		for _, id := range *sel.list {
			if _, ok := available[entryRef{id, sel.kind}]; ok {
				kept = append(kept, id)
			}
		}
		*sel.list = kept
	}
}

func filterDefaults(defaults domain.HandbookDefaults, available map[entryRef]entryInfo) domain.HandbookDefaults {
	filterSelections(defaultSelections(&defaults), available)
	return defaults
}

func filterOverrides(overrides domain.HandbookOverrides, available map[entryRef]entryInfo) domain.HandbookOverrides {
	filterSelections(overrideSelections(&overrides), available)
	if overrides.PlaybookMode == domain.HandbookReplacePlaybook && overrides.PlaybookID == "" {
		overrides.PlaybookMode = domain.HandbookRemovePlaybook
	}
	return overrides
}

func overlap(a, b []string) bool {
	return slices.ContainsFunc(a, func(id string) bool { return slices.Contains(b, id) })
}

func merge(defaults domain.HandbookDefaults, overrides domain.HandbookOverrides) domain.HandbookDefaults {
	switch overrides.PlaybookMode {
	case domain.HandbookReplacePlaybook:
		defaults.PlaybookID = overrides.PlaybookID
	case domain.HandbookRemovePlaybook:
		defaults.PlaybookID = ""
	}
	defaults.GuidelineIDs = mergeIDs(defaults.GuidelineIDs, overrides.AddedGuidelineIDs, overrides.RemovedGuidelineIDs)
	defaults.BriefIDs = mergeIDs(defaults.BriefIDs, overrides.AddedBriefIDs, overrides.RemovedBriefIDs)
	return defaults
}

func mergeIDs(defaults, added, removed []string) []string {
	merged := make([]string, 0, len(defaults)+len(added))
	for _, id := range defaults {
		if !slices.Contains(removed, id) {
			merged = append(merged, id)
		}
	}
	for _, id := range added {
		if !slices.Contains(merged, id) {
			merged = append(merged, id)
		}
	}
	return merged
}
