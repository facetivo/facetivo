package conversations

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/briefs"
	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/business/handbook"
	"github.com/facetivo/facetivo/server/internal/business/presets"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type handbookTestAgent struct{ item domain.Agent }

func (s *handbookTestAgent) Get(_ context.Context, actor *domain.User, id string) (*domain.Agent, error) {
	if id != s.item.ID || (actor.ID != s.item.OwnerID && s.item.Visibility != domain.AgentPlatform) {
		return nil, httpx.ErrNotFound
	}
	return &s.item, nil
}

func TestConversationHandbookSnapshotsAgentDefaultsAndAppliesOnlyAvailableEntries(t *testing.T) {
	requests := make(chan []provider.ChatMessage, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Messages []provider.ChatMessage }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- input.Messages
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Verified\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer model.Close()
	ctx := context.Background()
	var groupService *groups.Service
	var presetRepo *presets.Repo
	var published *briefs.Service
	var defaults *handbook.Service
	var pool *sql.DB
	agents := &handbookTestAgent{}
	s, _, user, seed := serviceTurnFixture(t, model.URL, func(s *Service, conn *sql.DB) {
		pool = conn
		groupService = groups.New(groups.NewRepo(conn), s.users, nil)
		presetRepo = presets.NewRepo(conn)
		published = briefs.New(briefs.NewRepo(conn), groupService)
		s.tools = tooling.NewToolRegistry(harness.HarnessTools(), BriefTools(published))
		defaults = handbook.New(handbook.NewRepo(conn), groupService, agents)
		s.WithSpaces(groupService).WithAgents(agents).WithPresets(presets.New(presetRepo, groupService)).WithBriefs(published).WithHandbookDefaults(defaults)
	})
	group, err := groupService.Create(ctx, user, groups.CreateInput{Name: "Handbook workspace"})
	if err != nil {
		t.Fatal(err)
	}
	agent := domain.Agent{ID: db.NewID(), OwnerID: user.ID, GroupID: group.ID, Provider: seed.Provider, ModelID: seed.ModelID,
		Name: map[string]string{"en": "Auditor"}, DefaultLocale: "en", Access: domain.AgentAccessOwner}
	if _, err := pool.ExecContext(ctx, `INSERT INTO agents (id, owner_id, group_id, provider_id, name, name_key, model_id)
		VALUES ($1, $2, $3, $4, '{"en":"Auditor"}', 'Auditor', $5)`, agent.ID, user.ID, group.ID, seed.Provider, seed.ModelID); err != nil {
		t.Fatal(err)
	}
	agents.item = agent
	addPreset := func(key, body string, kind domain.PresetKind) string {
		t.Helper()
		entry, err := presetRepo.CreatePreset(ctx, presets.Write{
			OwnerID: user.ID, GroupID: group.ID, Key: key, Kind: kind, Title: key, Body: body, Enabled: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		return entry.ID
	}
	groupFlow := addPreset("default-flow", "Read the monthly policy first", domain.PresetPlaybook)
	unselected := addPreset("unselected-rule", "This rule must not run", domain.PresetGuideline)
	groupRule := addPreset("group-rule", "Use the reporting timezone", domain.PresetGuideline)
	agentRule := addPreset("agent-rule", "Include the reconciliation table", domain.PresetGuideline)
	createBrief := func(title, body string) *domain.Brief {
		t.Helper()
		item, err := published.Create(ctx, user, briefs.Input{GroupID: group.ID, Fields: briefs.Fields{Title: &title, Body: &body}})
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	keepBrief := createBrief("Current exceptions", "Confidential full text available through the tool")
	removeBrief := createBrief("Archived exceptions", "Unused text")
	if _, err := defaults.SaveGroup(ctx, user, group.ID, domain.HandbookDefaults{
		PlaybookID: groupFlow, GuidelineIDs: []string{groupRule, unselected}, BriefIDs: []string{keepBrief.ID, removeBrief.ID},
	}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := defaults.SaveAgent(ctx, user, agent.ID, domain.HandbookOverrides{
		PlaybookMode: domain.HandbookInheritPlaybook, AddedGuidelineIDs: []string{agentRule},
		RemovedGuidelineIDs: []string{unselected}, RemovedBriefIDs: []string{removeBrief.ID},
	}, 0); err != nil {
		t.Fatal(err)
	}
	conversation, err := s.Create(ctx, user, CreateConversationInput{GroupID: group.ID, AgentID: agent.ID}, "en")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := defaults.SaveGroup(ctx, user, group.ID, domain.HandbookDefaults{}, 1); err != nil {
		t.Fatal(err)
	}
	newChat, err := s.Create(ctx, user, CreateConversationInput{GroupID: group.ID, AgentID: agent.ID}, "en")
	if err != nil || newChat.HandbookDefaults.PlaybookID != "" || !slices.Equal(newChat.HandbookDefaults.GuidelineIDs, []string{agentRule}) {
		t.Fatalf("new conversations should inherit current group selection: %+v, %v", newChat, err)
	}
	state, err := s.Handbook(ctx, user, conversation.ID)
	if err != nil || state.Defaults == nil || state.Defaults.PlaybookID != groupFlow ||
		!slices.Equal(state.Defaults.GuidelineIDs, []string{groupRule, agentRule}) || len(state.DefaultBriefs) != 1 ||
		state.DefaultBriefs[0] != (HandbookBriefChoice{ID: keepBrief.ID, Title: keepBrief.Title, Version: keepBrief.Version}) {
		t.Fatalf("existing chat must keep captured effective defaults: %+v, %v", state, err)
	}
	if _, err := s.Drop(ctx, user, conversation.ID, "group-rule"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SubmitTurn(ctx, user, conversation.ID, SubmitTurnInput{ClientMessageID: "handbook-defaults", Content: "Review this period"}, "en"); err != nil {
		t.Fatal(err)
	}
	turn, err := s.repo.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatalf("claim test turn: %+v, %v", turn, err)
	}
	s.executeTurn(ctx, turn)
	select {
	case messages := <-requests:
		if len(messages) != 2 || !strings.Contains(messages[0].Content, "Read the monthly policy first") ||
			!strings.Contains(messages[0].Content, "Include the reconciliation table") || strings.Contains(messages[0].Content, "Use the reporting timezone") ||
			strings.Contains(messages[0].Content, "This rule must not run") || !strings.Contains(messages[1].Content, keepBrief.ID) ||
			strings.Contains(messages[1].Content, removeBrief.ID) || strings.Contains(messages[1].Content, keepBrief.Body) {
			t.Fatalf("model should see the active defaults and only preferred Brief metadata: %+v", messages)
		}
	default:
		t.Fatal("no request reached the model")
	}
	unpublished := false
	if _, err := published.Update(ctx, user, keepBrief.ID, briefs.Input{Fields: briefs.Fields{Published: &unpublished}, ExpectedVersion: keepBrief.Version}); err != nil {
		t.Fatal(err)
	}
	state, err = s.Handbook(ctx, user, conversation.ID)
	if err != nil || state.Defaults == nil || len(state.DefaultBriefs) != 0 || !slices.Equal(state.Assembly.Guidelines, []string{agentRule}) {
		t.Fatalf("disabled Briefs and manually removed presets should stop applying: %+v, %v", state, err)
	}
}
