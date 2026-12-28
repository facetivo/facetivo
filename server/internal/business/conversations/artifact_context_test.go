package conversations

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/business/documents"
	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestOnlySuccessfulArtifactArgumentsAreShortened(t *testing.T) {
	raw := asJSON(map[string]any{"title": "Report", "body": strings.Repeat("报告", 2000)})
	for _, status := range []domain.ToolStatus{domain.ToolOK, domain.ToolPending, domain.ToolFailed, domain.ToolCancelled, domain.ToolInterrupted} {
		calls := map[string][]domain.ToolCall{"c": {{ID: "c", Name: "document_write", Arguments: raw, Status: status}}}
		for _, role := range []domain.MessageRole{domain.RoleToolCall, domain.RoleAssistant} {
			msg := requestMessages("system", []domain.Message{{ID: "c", Role: role}, {Role: domain.RoleToolResult, ToolCallID: "c", Content: `{"slug":"report","artifact":{"documentId":"doc"}}`}}, calls, nil, "")
			projectResults(msg, nil)
			args := msg[1].ToolCalls[0].Arguments
			if calls["c"][0].Arguments != raw || msg[1].ToolCalls[0].ID != "c" {
				t.Error("mutated transcript or call identity")
			}
			if status != domain.ToolOK {
				if args != raw {
					t.Errorf("lost %s arguments", status)
				}
			} else if args != `{"title":"Report"}` || !strings.Contains(msg[2].Content, `"appliedInFull":["body"]`) {
				t.Fatalf("bad history %.200s", args)
			}
		}
	}
	shorten := func(name, args string) string { short, _ := projectWrite(name, args, "{}"); return short }
	if shorten("unrelated", raw) != "" || shorten("document_write", `{"body":"short"}`) != "" || shorten("document_write", raw+"xx") != "" {
		t.Error("rewrote unrelated, short or invalid arguments")
	}
	for _, op := range []string{"panels", "sections", "panelPatches", "sectionPatches"} {
		payload := asJSON(map[string]any{op: []any{map[string]string{"id": "target", "title": strings.Repeat("body", 500)}}, "dashboardId": "b", "expectedVersion": 0, "baseVersion": 1})
		short, receipt := projectWrite("dashboard_update", payload, "{}")
		if !strings.Contains(receipt, "target") || strings.Contains(short, "target") || strings.Contains(short, "body") || !strings.Contains(short, `"expectedVersion":0`) {
			t.Error(short)
		}
	}
}

func TestArtifactReadsAreVersionAwareAndKeepExactHTML(t *testing.T) {
	html := "标题🌍<script>x='\\u003c';</script> & \r\n"
	page := func(id, revision, body string) string {
		return asJSON(map[string]any{"slug": "report", "artifact": map[string]any{"documentId": id}, "revision": revision, "body": body})
	}
	h := []provider.ChatMessage{
		{Role: "tool", ToolCallID: "old", Content: page("d", "old", strings.Repeat("old", 2000))},
		{Role: "user", Content: "continue"},
		{Role: "tool", ToolCallID: "a", Content: page("d", "a", "obsolete")},
		{Role: "tool", ToolCallID: "e", Content: page("another", "old", "other")},
		{Role: "tool", ToolCallID: "b", Content: page("d", "b", html)},
		{Role: "tool", ToolCallID: "c", Content: page("d", "b", "more")},
		{Role: "tool", ToolCallID: "f", Content: `{"error":"failed"}`},
	}
	names := map[string]string{"old": "document_read", "a": "document_read", "e": "document_read", "b": "document_read", "c": "document_read", "f": "document_edit"}
	projectArtifacts(h, names, 1)
	for _, idx := range []int{0, 2} {
		if !strings.Contains(h[idx].Content, "modelOmitted") || strings.Contains(h[idx].Content, `"body"`) {
			t.Error("stale body still present")
		}
	}
	var got struct{ Body string }
	if err := json.Unmarshal([]byte(h[4].Content), &got); err != nil || got.Body != html || !strings.Contains(h[4].Content, "<script>") {
		t.Error("HTML changed", err, h[4].Content)
	}
	if !strings.Contains(h[3].Content, "other") || !strings.Contains(h[5].Content, "more") || !strings.Contains(h[6].Content, "failed") {
		t.Error("dropped another document, same-revision excerpt or failure")
	}
}

func TestLargeWriteReceiptIsBoundedAndOnlyReplacesConfirmedArguments(t *testing.T) {
	panels := make([]map[string]string, 20)
	for i := range panels {
		panels[i] = map[string]string{"id": string(rune('a' + i)), "title": strings.Repeat("long", 60)}
	}
	raw := asJSON(map[string]any{"panels": panels, "name": "Overview"})
	args, receipt := projectWrite("dashboard_create", raw, `{"dashboardId":"d","version":1,"baseVersion":1}`)
	var saved struct {
		PanelsScope struct {
			IDs   []string
			Total int
		}
	}
	if json.Unmarshal([]byte(receipt), &saved) != nil || args != `{"name":"Overview"}` ||
		saved.PanelsScope.Total != 20 || strings.Join(saved.PanelsScope.IDs, "") != "abcdefghijkl" ||
		len(args)+len(receipt) >= len(raw) {
		t.Fatal(args, receipt)
	}
	for _, result := range []string{`{"error":"conflict"}`, `{"dashboardId":"d"}`, `{}`} {
		messages := []provider.ChatMessage{
			{Role: "assistant", ToolCalls: []domain.ToolCall{{ID: "a", Name: "dashboard_create", Arguments: raw, Status: domain.ToolOK}}},
			{Role: "tool", ToolCallID: "a", Content: result},
		}
		projectResults(messages, nil)
		if messages[0].ToolCalls[0].Arguments != raw || messages[1].Content != result {
			t.Error("shortened unconfirmed write", result)
		}
	}
}

func TestIdenticalLargeReadsShareOneModelCopy(t *testing.T) {
	raw := asJSON(map[string]any{"slug": "report", "artifact": map[string]any{"documentId": "doc"}, "revision": "r", "body": strings.Repeat("abc", 1000)})
	history := []provider.ChatMessage{{Role: "tool", ToolCallID: "a", Content: raw}, {Role: "tool", ToolCallID: "b", Content: raw}}
	projectArtifacts(history, map[string]string{"a": "document_read", "b": "document_read"}, -1)
	if history[1].Content != raw || strings.Contains(history[0].Content, "abc") || !strings.Contains(history[0].Content, "modelOmitted") {
		t.Fatal("reads were repeated or both lost")
	}
}

func TestOnlyTheImmediateSaveCanKeepAnAffordablePage(t *testing.T) {
	page := strings.Repeat("<b>订单</b>", 80)
	assemble := func(body string, window int, prompt string, next bool) *stepContext {
		h := store.RequestHistory{
			Messages: []domain.Message{
				{Role: domain.RoleUser, Content: prompt},
				{ID: "save", Role: domain.RoleToolCall},
				{Role: domain.RoleToolResult, ToolCallID: "save", Content: `{"slug":"report","artifact":{"documentId":"id"},"revision":"r"}`},
			},
			Calls: map[string][]domain.ToolCall{"save": {{ID: "save", Name: "document_write", Status: domain.ToolOK,
				Arguments: asJSON(map[string]string{"title": "Report", "body": body})}}},
		}
		if next {
			h.Messages = append(h.Messages, domain.Message{Role: domain.RoleUser, Content: "Next request"})
		}
		p := &stepContext{history: h, conversation: &domain.Conversation{ContextWindow: window}, counter: counterFor("qwen4")}
		p.assemble(h.Messages)
		p.keepJustSavedPage()
		if p.raw != p.counter.measure(p.messages, nil).Used || p.usage.Used != p.raw {
			t.Fatal("gauge does not describe the actual call")
		}
		return p
	}
	latest := assemble(page, 16384, "Create", false)
	var saved struct{ Body string }
	if json.Unmarshal([]byte(latest.messages[2].ToolCalls[0].Arguments), &saved) != nil || saved.Body != page {
		t.Fatal("immediate follow-up lost the saved page")
	}
	for _, p := range []*stepContext{
		assemble(page, 16384, "Create", true),
		assemble(page, 1024, "Create", false),
		assemble(page, 8192, strings.Repeat("1", 5900), false),
		assemble(strings.Repeat(page, 20), 65536, "Create", false),
	} {
		if strings.Contains(p.messages[2].ToolCalls[0].Arguments, "订单") {
			t.Error("replayed an old or over-budget body")
		}
	}
}

func TestDashboardTrimmingPreservesLocatorAndLatestVersion(t *testing.T) {
	result := `{"dashboardId":"board","baseVersion":1,"version":0,"panels":[{"id":"p","details":"` + strings.Repeat("123", 3000) + `"}]}`
	h := []provider.ChatMessage{
		{Role: "assistant", ToolCalls: []domain.ToolCall{{ID: "a", Name: "dashboard_read"}}},
		{Role: "tool", ToolCallID: "a", Content: result},
	}
	trimToolPayloads(h, counterFor("qwen4"), 4000)
	if !strings.Contains(h[1].Content, `"version":0`) || !strings.Contains(h[1].Content, "dashboard_read") || strings.Contains(h[1].Content, "details") {
		t.Error("lost locator or version")
	}
	ref, _ := artifactResult("dashboard_read", []byte(result))
	newer, _ := artifactResult("dashboard_update", []byte(`{"dashboardId":"board","baseVersion":1,"version":2}`))
	doc, _ := artifactResult("document_insert", []byte(`{"slug":"report","revision":"r1","artifact":{"documentId":"foo","publishedVersion":5,"draftSeq":4}}`))
	raw := []string{asJSON(newer), asJSON(ref), asJSON(doc)}
	readers := []string{"document_read", "dashboard_read"}
	c := counterFor("qwen4")
	notes := artifactReferences(raw, readers, c, 384)
	if strings.Contains(notes, "r1") || !strings.Contains(notes, `"publishedVersion":5`) || !strings.Contains(notes, `"draftSeq":4`) {
		t.Fatal("a summary needs a locator but cannot replace a read", notes)
	}
	if !strings.Contains(notes, "report") || !strings.Contains(notes, `"version":2`) || strings.Contains(notes, `"version":0`) || strings.Contains(notes, `"details"`) || strings.Contains(notes, "modelOmitted") {
		t.Error(notes)
	}
	if artifactReferences(raw, readers, c, 12) != "" || strings.Contains(artifactReferences(raw, readers[:1], c, 384), "dashboard") {
		t.Error("ignored summary budget or available readers")
	}
}

func TestDocumentRevisionStaysOutOfSummaryInput(t *testing.T) {
	const args = `{"slug":"report","expectedRevision":"old","search":"price"}`
	const result = `{"slug":"report","revision":"new","body":"<b>价格</b>","artifact":{"documentId":"doc"}}`
	calls := map[string][]domain.ToolCall{"a": {
		{ID: "a", Name: "document_read", Arguments: args, Status: domain.ToolOK},
		{ID: "b", Name: "external_tool", Arguments: args, Status: domain.ToolOK},
	}}
	history := []domain.Message{
		{Role: domain.RoleAssistant, ID: "a"},
		{Role: domain.RoleToolResult, ToolCallID: "a", Content: result},
		{Role: domain.RoleToolResult, ToolCallID: "b", Content: result},
	}
	msg := requestMessages(compactRole, history, calls, nil, "")
	omitDocumentRevisions(msg)
	if strings.Contains(msg[1].ToolCalls[0].Arguments, "expectedRevision") || strings.Contains(msg[2].Content, "revision") ||
		!strings.Contains(msg[2].Content, "<b>价格</b>") || !strings.Contains(msg[1].ToolCalls[0].Arguments, "price") {
		t.Fatal("unexpected summary input", msg)
	}
	if msg[1].ToolCalls[1].Arguments != args || msg[3].Content != result || calls["a"][0].Arguments != args || history[1].Content != result {
		t.Fatal("changed unrelated call, original transcript or active tail")
	}
}

func TestTurnPostgresArtifactReplayDoesNotChangeTranscript(t *testing.T) {
	var db *sql.DB
	s, accounts, user, c := serviceTurnFixture(t, "http://127.0.0.1:1", func(_ *Service, conn *sql.DB) { db = conn })
	docs := documents.New(documents.NewRepo(db), accounts, groups.New(groups.NewRepo(db), s.users, accounts))
	s.WithTools(tooling.NewToolRegistry(harness.HarnessTools(), documents.DocumentTools(docs)))
	ctx := t.Context()
	begin := func(id string) *domain.Turn {
		t.Helper()
		if _, err := s.SubmitTurn(ctx, user, c.ID, SubmitTurnInput{ClientMessageID: id, Content: id}, "en"); err != nil {
			t.Fatal(err)
		}
		turn, err := s.repo.ClaimTurn(ctx)
		if err != nil || turn == nil {
			t.Fatal(err)
		}
		return turn
	}
	first := begin("create")
	writer := store.WithTurnLease(ctx, first)
	rt, err := s.newRuntime(writer, c, user, first, nil)
	if err != nil {
		t.Fatal(err)
	}
	invoke := func(name, args string) {
		t.Helper()
		first.StepIndex++
		if err := s.repo.AdvanceTurn(writer, first.StepIndex); err != nil {
			t.Fatal(err)
		}
		if err := s.runTool(writer, rt, c.ID, first.StepIndex, domain.ToolCall{Name: name, Arguments: args}); err != nil {
			t.Fatal(err)
		}
	}
	body := strings.Repeat("<p>精确保留</p>", 150)
	args := asJSON(map[string]any{"title": "Regional report", "format": "html", "body": body})
	invoke("tool_schema", `{"name":"document_write"}`)
	invoke("document_write", args)
	c.ContextWindow = 32768
	justSaved, err := s.prepareContext(ctx, user, c, "system", nil)
	if err != nil {
		t.Fatal(err)
	}
	lastCall := justSaved.messages[len(justSaved.messages)-2].ToolCalls
	if len(lastCall) != 1 || !strings.Contains(lastCall[0].Arguments, body) {
		t.Fatal("immediate confirmation lost the page")
	}
	c.ContextWindow = 2048
	small, err := s.prepareContext(ctx, user, c, "system", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(small.messages[len(small.messages)-2].ToolCalls[0].Arguments, "精确保留") {
		t.Fatal("resent a whole page in a tight window")
	}
	c.ContextWindow = 32768
	invoke("tool_schema", `{"name":"document_read"}`)
	invoke("document_read", `{"slug":"regional-report","full":true}`)
	calls, err := s.repo.TurnTools(ctx, first.ID)
	if err != nil || len(calls) != 4 || calls[1].Arguments != args || calls[3].Status != domain.ToolOK || !strings.Contains(calls[3].Result, "精确保留") {
		t.Fatal("wrong transcript", err)
	}
	h, err := s.repo.RequestHistory(ctx, c.ID)
	if err != nil || strings.Contains(h.Calls[calls[1].ID][0].Arguments, "精确保留") || !strings.Contains(h.Messages[4].Content, "appliedInFull") || h.Messages[len(h.Messages)-1].Content != calls[3].Result {
		t.Fatal("bad active projection", err)
	}
	if err := s.repo.FinishTurn(writer, first, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	second := begin("continue")
	h, err = s.repo.RequestHistory(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	ref := h.Messages[len(h.Messages)-2]
	if len(ref.Content) > 512 || !strings.Contains(ref.Content, "revision") || !strings.Contains(ref.Content, "regional-report") {
		t.Error("missing historical reference")
	}
	values, err := s.repo.RecentArtifacts(ctx, c.ID, ref.Seq)
	if err != nil || len(values) != 2 || !strings.Contains(values[0], "document_read") {
		t.Fatal("missing references", err)
	}
	events, err := s.repo.ConversationEvents(ctx, c.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if strings.Contains(string(event.Data), "appliedInFull") {
			t.Fatal("private projection leaked onto stream")
		}
	}
	writer = store.WithTurnLease(ctx, second)
	if _, err := s.repo.Summarise(writer, platformdb.NewID(), c, ref.Seq, "summary", domain.Usage{}); err != nil {
		t.Fatal(err)
	}
	later, err := s.repo.RecentArtifacts(ctx, c.ID, ref.Seq)
	if err != nil || len(later) != 2 || values[0] != later[0] {
		t.Fatal("lost ID across second cut", err)
	}
	original, err := s.repo.GetToolCall(ctx, calls[1].ID)
	if err != nil || original.Arguments != args {
		t.Error("raw write lost", err)
	}
	if err := s.repo.FinishTurn(writer, second, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
}
