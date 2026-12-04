package handbook

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/agents"
	"github.com/facetivo/facetivo/server/internal/business/briefs"
	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/business/presets"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func TestWorkspaceDefaultsAndAgentOverrides(t *testing.T) {
	dsn := os.Getenv("HANDBOOK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set HANDBOOK_TEST_DATABASE_URL to test Handbook defaults against PostgreSQL")
	}
	ctx := context.Background()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := platformdb.Open(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	user := func() *domain.User {
		id := platformdb.NewID()
		exec(`INSERT INTO users (id, username, name, role_key) VALUES ($1, $2, 'Handbook tester', 'member')`, id, "handbook-"+id[:8])
		return &domain.User{ID: id, Role: domain.RoleMember}
	}
	owner, member, outsider := user(), user(), user()
	defer exec(`DELETE FROM users WHERE id IN ($1, $2, $3)`, owner.ID, member.ID, outsider.ID)
	home := platformdb.NewID()
	exec(`INSERT INTO groups (id, name, created_by) VALUES ($1, $2, $3)`, home, "Handbook test "+home, owner.ID)
	defer exec(`DELETE FROM groups WHERE id = $1`, home)
	exec(`INSERT INTO group_members (group_id, user_id, role) VALUES ($1, $2, 'manager'), ($1, $3, 'member')`, home, owner.ID, member.ID)
	providerID := platformdb.NewID()
	exec(`INSERT INTO providers (id, slug, name, base_url) VALUES ($1, $2, 'Handbook test model', 'http://127.0.0.1:1')`, providerID, "handbook-"+providerID[:8])
	defer exec(`DELETE FROM providers WHERE id = $1`, providerID)
	groupsService := groups.New(groups.NewRepo(pool), nil, accounts.NewRepo(pool))
	agentsRepo := agents.NewRepo(pool)
	createAgent := func(group, title string) *domain.Agent {
		t.Helper()
		agent, err := agentsRepo.CreateAgent(ctx, owner.ID, agents.Write{
			Name: map[string]string{"en": title}, DefaultLocale: "en", GroupID: group,
			ModelID: "mock", ProviderID: providerID, Visibility: domain.AgentPlatform,
		})
		if err != nil {
			t.Fatal(err)
		}
		return agent
	}
	groupAgent := createAgent(home, "Working agent")
	personalAgent := createAgent("", "Private work")
	service := New(NewRepo(pool), groupsService, agents.New(agentsRepo, nil, nil, nil, groupsService, accounts.NewRepo(pool)))
	presetsRepo := presets.NewRepo(pool)
	createPreset := func(kind domain.PresetKind, title string) string {
		t.Helper()
		item, err := presetsRepo.CreatePreset(ctx, presets.Write{
			OwnerID: owner.ID, GroupID: home, Key: title, Title: title, Kind: kind, Body: title, Enabled: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		return item.ID
	}
	defer exec(`DELETE FROM presets WHERE group_id = $1`, home)
	flow := createPreset(domain.PresetPlaybook, "team-flow")
	replacement := createPreset(domain.PresetPlaybook, "agent-flow")
	groupGuideline := createPreset(domain.PresetGuideline, "team-guideline")
	agentGuideline := createPreset(domain.PresetGuideline, "agent-guideline")
	newGroupGuideline := createPreset(domain.PresetGuideline, "new-team-guideline")
	briefsService := briefs.New(briefs.NewRepo(pool), groupsService)
	createBrief := func(group, title string, published bool) string {
		t.Helper()
		record, err := briefsService.Create(ctx, owner, briefs.Input{GroupID: group, Fields: briefs.Fields{
			Title: &title, Body: &title, Published: &published,
		}})
		if err != nil {
			t.Fatal(err)
		}
		return record.ID
	}
	groupBrief := createBrief(home, "group brief", true)
	personalBrief := createBrief("", "personal brief", true)
	draft := createBrief(home, "draft", false)

	initial, err := service.GetAgent(ctx, owner, groupAgent.ID)
	if err != nil || initial.Version != 0 || initial.Overrides.PlaybookMode != domain.HandbookInheritPlaybook {
		t.Fatalf("new agent settings = %+v, %v", initial, err)
	}
	defaults := domain.HandbookDefaults{PlaybookID: flow, GuidelineIDs: []string{groupGuideline}, BriefIDs: []string{groupBrief}}
	settings, err := service.SaveGroup(ctx, owner, home, defaults, 0)
	if err != nil || settings.Version != 1 || len(settings.Entries) != 3 {
		t.Fatalf("save group defaults = %+v, %v", settings, err)
	}
	if _, err := service.SaveGroup(ctx, owner, home, defaults, 0); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("concurrent group create = %v", err)
	}
	if _, err := service.SaveGroup(ctx, member, home, defaults, 1); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("member changed group defaults: %v", err)
	}
	if read, err := service.GetGroup(ctx, member, home); err != nil || read.Defaults.PlaybookID != flow {
		t.Fatalf("member could not read defaults: %+v, %v", read, err)
	}
	if _, err := service.GetGroup(ctx, outsider, home); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("outsider read group defaults: %v", err)
	}
	for _, invalid := range []domain.HandbookDefaults{
		{PlaybookID: groupGuideline}, {BriefIDs: []string{personalBrief}}, {BriefIDs: []string{draft}},
	} {
		if _, err := service.SaveGroup(ctx, owner, home, invalid, 1); err == nil {
			t.Fatalf("accepted wrong-kind, personal, or draft default: %+v", invalid)
		}
	}
	overrides := domain.HandbookOverrides{
		PlaybookMode: domain.HandbookReplacePlaybook, PlaybookID: replacement,
		AddedGuidelineIDs: []string{agentGuideline}, RemovedGuidelineIDs: []string{groupGuideline},
	}
	if _, err := service.SaveAgent(ctx, member, groupAgent.ID, overrides, 0); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("member changed somebody else's agent: %v", err)
	}
	selected, err := service.SaveAgent(ctx, owner, groupAgent.ID, overrides, 0)
	if err != nil || len(selected.Entries) != 5 || selected.Version != 1 || selected.Effective.PlaybookID != replacement ||
		!slices.Equal(selected.Effective.GuidelineIDs, []string{agentGuideline}) || !slices.Equal(selected.Effective.BriefIDs, []string{groupBrief}) {
		t.Fatalf("agent override = %+v, %v", selected, err)
	}
	defaults.GuidelineIDs = []string{newGroupGuideline}
	settings, err = service.SaveGroup(ctx, owner, home, defaults, settings.Version)
	if err != nil || settings.Version != 2 {
		t.Fatalf("update group defaults = %+v, %v", settings, err)
	}
	selected, err = service.GetAgent(ctx, owner, groupAgent.ID)
	if err != nil || !slices.Equal(selected.Overrides.RemovedGuidelineIDs, []string{groupGuideline}) ||
		!slices.Equal(selected.Effective.GuidelineIDs, []string{newGroupGuideline, agentGuideline}) {
		t.Fatalf("agent inheritance after group changes = %+v, %v", selected, err)
	}
	defaults.GuidelineIDs = []string{groupGuideline}
	if _, err := service.SaveGroup(ctx, owner, home, defaults, settings.Version); err != nil {
		t.Fatal(err)
	}
	effective, err := service.GetEffective(ctx, member, home, groupAgent.ID)
	if err != nil || effective.Effective.PlaybookID != replacement || !slices.Equal(effective.Effective.GuidelineIDs, []string{agentGuideline}) ||
		len(effective.Briefs) != 1 || effective.Briefs[0].Title != "group brief" || effective.Briefs[0].Version != 1 {
		t.Fatalf("member runtime preview = %+v, %v", effective, err)
	}
	metadata, err := service.PublishedBriefMetadata(ctx, member, home, []string{personalBrief, groupBrief, draft})
	if err != nil || len(metadata) != 1 || metadata[0].ID != groupBrief || metadata[0].Body != "" {
		t.Fatalf("scoped metadata = %+v, %v", metadata, err)
	}
	if _, err := service.SaveAgent(ctx, owner, personalAgent.ID, domain.HandbookOverrides{
		PlaybookMode: domain.HandbookInheritPlaybook, AddedBriefIDs: []string{personalBrief},
	}, 0); err != nil {
		t.Fatal(err)
	}
	if personal, err := service.Effective(ctx, owner, "", personalAgent.ID); err != nil || !slices.Equal(personal.BriefIDs, []string{personalBrief}) {
		t.Fatalf("owner's personal defaults = %+v, %v", personal, err)
	}
	if shared, err := service.Effective(ctx, member, "", personalAgent.ID); err != nil || len(shared.BriefIDs) != 0 {
		t.Fatalf("shared agent leaked its owner's brief: %+v, %v", shared, err)
	}
	exec(`UPDATE workspace_briefs SET published = false WHERE id = $1`, groupBrief)
	exec(`UPDATE presets SET enabled = false WHERE id = $1`, replacement)
	current, err := service.Effective(ctx, member, home, groupAgent.ID)
	if err != nil || current.PlaybookID != "" || len(current.BriefIDs) != 0 || !slices.Equal(current.GuidelineIDs, []string{agentGuideline}) {
		t.Fatalf("retired entries were retained or fallback wrongly enabled: %+v, %v", current, err)
	}
}
