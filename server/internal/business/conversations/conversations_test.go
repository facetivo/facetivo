package conversations

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Earlier turns are answered without their working-out. It stays on the row — the page reads it
// back — but the model answering the newest question pays for every character of it on every
// turn and can do nothing with it.
func TestToolOnlyStepsKeepAuthoritativeCallsAndSignatures(t *testing.T) {
	step1, step2 := 1, 2
	history := []domain.Message{
		{ID: "u", Role: domain.RoleUser, Content: "Run the test"},
		{ID: "r1", Role: domain.RoleReasoning, TurnID: "t", StepIndex: &step1, Content: "Thinking", ReasoningSignature: "server-only"},
		{ID: "c1", Role: domain.RoleToolCall, TurnID: "t", StepIndex: &step1, Content: `{"name":"wrong","arguments":"old"}`},
		{ID: "o1", Role: domain.RoleToolResult, TurnID: "t", StepIndex: &step1, ToolCallID: "c1", Content: `{"notes":["Keep this"]}`},
		{ID: "r2", Role: domain.RoleReasoning, TurnID: "t", StepIndex: &step2, Content: "Continuing", ReasoningSignature: "second"},
		{ID: "c2", Role: domain.RoleToolCall, TurnID: "t", StepIndex: &step2},
		{ID: "o2", Role: domain.RoleToolResult, TurnID: "t", StepIndex: &step2, ToolCallID: "c2", Content: "Done"},
	}
	calls := map[string][]domain.ToolCall{
		"c1": {{ID: "c1", Name: "note_search", Arguments: `{"text":"Notes"}`}},
		"c2": {{ID: "c2", Name: "note_put", Arguments: `{"content":"Notes"}`}},
	}
	messages := requestMessages("system", history, calls, nil, "")
	if len(messages) != 6 {
		t.Fatalf("incorrect message count for tool-only steps: %+v", messages)
	}
	if messages[2].Reasoning != "Thinking" || messages[2].ReasoningSignature != "server-only" || messages[2].ToolCalls[0].Name != "note_search" {
		t.Fatalf("arguments or signature were lost: %+v", messages[2])
	}
	if messages[4].Reasoning != "Continuing" || messages[4].ReasoningSignature != "second" || messages[4].ToolCalls[0].ID != "c2" {
		t.Fatalf("steps were mixed: %+v", messages[4])
	}
	if messages[3].Content != history[3].Content {
		t.Fatal("note result was lost")
	}
	encoded, err := json.Marshal(history)
	if err != nil || strings.Contains(string(encoded), "server-only") {
		t.Fatal("public Message leaked a signature", err)
	}
}

func TestEarlierTurnsGoWithoutTheirWorkingOut(t *testing.T) {
	history := []domain.Message{
		{ID: "m1", Role: domain.RoleUser, Seq: 1, Content: "what is the population of Iceland"},
		{ID: "m2", Role: domain.RoleReasoning, Seq: 2, Content: "look it up"},
		{ID: "m3", Role: domain.RoleAssistant, Seq: 3, Content: "about 390,000"},
		{ID: "m4", Role: domain.RoleUser, Seq: 4, Content: "and of Malta"},
		{ID: "m5", Role: domain.RoleReasoning, Seq: 5, Content: "Malta is smaller"},
		{ID: "m6", Role: domain.RoleAssistant, Seq: 6, Content: "about 540,000"},
	}

	messages := requestMessages("you are a harness", history, nil, nil, "")

	if got := messages[2].Reasoning; got != "" {
		t.Fatalf("an earlier turn came back with its working-out: %q", got)
	}
	if got := messages[4].Reasoning; got != "Malta is smaller" {
		t.Fatalf("the turn in hand lost its working-out: %q", got)
	}
	if got := messages[2].Content; got != "about 390,000" {
		t.Fatalf("content = %q, want the answer without what it thought", got)
	}
}

// A tool loop is one turn: the model continues from the call it just made, so the reasoning
// behind that call is still there when the result comes back.
func TestAToolLoopKeepsItsOwnReasoning(t *testing.T) {
	history := []domain.Message{
		{ID: "m1", Role: domain.RoleUser, Seq: 1, Content: "check the disk"},
		{ID: "m2", Role: domain.RoleReasoning, Seq: 2, Content: "ask the tool"},
		{ID: "m3", Role: domain.RoleAssistant, Seq: 3},
		{ID: "m4", Role: domain.RoleToolResult, Seq: 4, ToolCallID: "c1", Content: `{"free":"12G"}`},
	}

	messages := requestMessages("you are a harness", history, nil, nil, "")

	if got := messages[2].Reasoning; got != "ask the tool" {
		t.Fatalf("the call being continued lost its reasoning: %q", got)
	}
	if got := messages[3].ToolCallID; got != "c1" {
		t.Fatalf("tool result lost the call it answers: %q", got)
	}
}

// And with the answer recorded, the same map entry travels.
func TestACallAnsweredTravelsThroughTheMap(t *testing.T) {
	history := []domain.Message{
		{ID: "m1", Role: domain.RoleUser, Seq: 1, Content: "how many pages"},
		{ID: "m2", Role: domain.RoleAssistant, Seq: 2, Content: "looking"},
		{ID: "m3", Role: domain.RoleToolResult, Seq: 3, ToolCallID: "c1", Content: `{"pages":[]}`},
	}
	calls := map[string][]domain.ToolCall{
		"m2": {{ID: "c1", Name: "document_list", Arguments: "{}"}},
	}

	messages := requestMessages("you are a harness", history, calls, nil, "")

	var seen bool
	for _, message := range messages {
		for _, call := range message.ToolCalls {
			if call.ID == "c1" {
				seen = true
			}
		}
	}
	if !seen {
		t.Fatal("an answered call was dropped")
	}
}

// The same turn, with the answer: the call travels, because now something answers it.
func TestACallWithItsAnswerIsSent(t *testing.T) {
	history := []domain.Message{
		{ID: "m1", Role: domain.RoleUser, Seq: 1, Content: "how many pages"},
		{ID: "m2", Role: domain.RoleAssistant, Seq: 2, Content: "looking"},
		{ID: "m3", Role: domain.RoleToolCall, Seq: 3, Content: `{"name":"document_list","arguments":"{}"}`},
		{ID: "m4", Role: domain.RoleToolResult, Seq: 4, ToolCallID: "m3", Content: `{"pages":[]}`},
	}

	messages := requestMessages("you are a harness", history, nil, nil, "")

	var seen bool
	for _, message := range messages {
		for _, call := range message.ToolCalls {
			if call.ID == "m3" && call.Name == "document_list" {
				seen = true
			}
		}
	}
	if !seen {
		t.Fatal("a call with an answer to it was not sent")
	}
}

// A summary is a handover of what was said. How it was arrived at is not part of a handover, and
// a summary call is the one place with no turn in hand to protect — so nothing it reads carries
// the working-out, and the history the run is still using is left alone.
func TestASummaryReadsNoWorkingOut(t *testing.T) {
	history := []domain.Message{
		{ID: "m1", Role: domain.RoleUser, Seq: 1, Content: "check the disk"},
		{ID: "m2", Role: domain.RoleAssistant, Seq: 2, Content: "12G free", Reasoning: "ask the tool"},
	}

	asked := requestMessages("summarise", thoughtless(history), nil, nil, "")

	for _, message := range asked {
		if message.Reasoning != "" {
			t.Fatalf("%s came back with its working-out: %q", message.Role, message.Reasoning)
		}
	}
	if history[1].Reasoning != "ask the tool" {
		t.Fatalf("the summary edited the history it was given: %q", history[1].Reasoning)
	}
}

// Nothing said at all is a run continued from a tool result: everything in it is an earlier
// turn, because there is no turn in hand to protect.
func TestWithNothingSaidEveryTurnIsEarlier(t *testing.T) {
	history := []domain.Message{
		{ID: "m1", Role: domain.RoleAssistant, Seq: 1, Content: "because", Reasoning: "why"},
		{ID: "m2", Role: domain.RoleToolResult, Seq: 2, ToolCallID: "c1", Content: "out"},
	}

	messages := requestMessages("you are a harness", history, nil, nil, "")

	if got := messages[2].Reasoning; got != "" {
		t.Fatalf("reasoning = %q, want it dropped", got)
	}
}

// A refused question comes back with the paths that were refused, not only the sentence: a model
// repairing a tree needs to know which clause, and three identical sentences say nothing about
// where. The map is the same one a form gets — the failure is the same failure.
func TestAFailedCallCarriesItsFields(t *testing.T) {
	refused := httpx.ValidationError(map[string]string{
		"where[2]": `"or" takes two sides`,
		"where[3]": `"or" takes two sides`,
	})

	content, err := toolFailure(refused)
	if err != nil {
		t.Fatalf("the failure could not be written: %v", err)
	}

	var payload struct {
		Error  string            `json:"error"`
		Fields map[string]string `json:"fields"`
	}
	if err := json.Unmarshal(content, &payload); err != nil {
		t.Fatalf("the failure is not JSON a model can read: %v (%s)", err, content)
	}
	if payload.Fields["where[2]"] != `"or" takes two sides` {
		t.Fatalf("the position was dropped: %q", content)
	}
	if !strings.Contains(payload.Error, "takes two sides") {
		t.Fatalf("the sentence lost its reason: %q", payload.Error)
	}
}

// A failure with nothing to point at stays a sentence: an `error` field is the whole shape.
func TestAPlainFailureStaysASentence(t *testing.T) {
	content, err := toolFailure(errors.New("no such dataset"))
	if err != nil {
		t.Fatalf("the failure could not be written: %v", err)
	}
	if string(content) != `{"error":"no such dataset"}` {
		t.Fatalf("a plain failure grew a shape: %s", content)
	}
}

// And a complete exchange travels as it is — the case that has to keep working.
func TestACompleteExchangeIsSent(t *testing.T) {
	history := []domain.Message{
		{ID: "m1", Role: domain.RoleUser, Seq: 1, Content: "how many pages"},
		{ID: "m2", Role: domain.RoleAssistant, Seq: 2, Content: "looking"},
		{ID: "m3", Role: domain.RoleToolCall, Seq: 3, Content: `{"name":"document_list","arguments":"{}"}`},
		{ID: "m4", Role: domain.RoleToolCall, Seq: 4, Content: `{"name":"dataset_list","arguments":"{}"}`},
		{ID: "m5", Role: domain.RoleToolResult, Seq: 5, ToolCallID: "m3", Content: `{"pages":[]}`},
		{ID: "m6", Role: domain.RoleToolResult, Seq: 6, ToolCallID: "m4", Content: `{"sets":[]}`},
	}
	messages := requestMessages("you are a harness", history, nil, nil, "")
	var calls, results int
	for _, message := range messages {
		calls += len(message.ToolCalls)
		if message.Role == "tool" {
			results++
		}
	}
	if calls != 2 || results != 2 {
		t.Fatalf("a complete exchange was altered: calls=%d results=%d", calls, results)
	}
}

// The system message is sections appended in one order: the space says how the team works, the agent
// says who is answering, the installed playbooks say what this thread is doing. Empty ones vanish and
// the rest still stands — a space with nothing to say does not silence the agent.
func TestInstructionSectionsAreAppendedInOrder(t *testing.T) {
	got := assembleInstructions("space rules", "agent role", "playbook")
	if want := "space rules\n\nagent role\n\nplaybook"; got != want {
		t.Errorf("assembly = %q, want %q", got, want)
	}
	if got := assembleInstructions("  ", "agent role", ""); got != "agent role" {
		t.Errorf("empty sections were not dropped: %q", got)
	}
	if got := assembleInstructions("", "", ""); got != "" {
		t.Errorf("three empty sections produced %q", got)
	}
	// Whitespace inside a section survives; only the edges are trimmed.
	if got := assembleInstructions("", "first\n  indented", ""); got != "first\n  indented" {
		t.Errorf("indentation was trimmed: %q", got)
	}
}

// What a share publishes is somebody's questions and answers. The working-out and the data a tool
// came back with are not the answer: the first is thinking, the second is a table — and the table
// only travels when the sharer ticked the box that says it does.
func TestPublishedItemsLeaveOutWhatAReaderDidNotAskFor(t *testing.T) {
	service := &Service{}
	messages := []domain.Message{
		{Seq: 1, Role: domain.RoleUser, Content: "UV 口径会重复吗？"},
		{Seq: 2, Role: domain.RoleReasoning, Content: "先看分区…"},
		{Seq: 3, Role: domain.RoleToolCall, ToolCallID: "call-1"},
		{Seq: 4, Role: domain.RoleToolResult, Content: `{"rows":[{"cnt":5766608}]}`, ToolCallID: "call-1"},
		{Seq: 5, Role: domain.RoleAssistant, Content: "不会。"},
	}
	items, err := service.publishItems(t.Context(), "cid", messages, false)
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("published %d items, want the question and the answer: %+v", len(items), items)
	}
	if items[0].Role != string(domain.RoleUser) || items[1].Role != string(domain.RoleAssistant) {
		t.Errorf("roles = %s, %s", items[0].Role, items[1].Role)
	}
	// Positions are the transcript's order, and they are contiguous after the dropped rows.
	if items[0].Position != 0 || items[1].Position != 1 {
		t.Errorf("positions = %d, %d", items[0].Position, items[1].Position)
	}
	for _, item := range items {
		if strings.Contains(item.Content, "5766608") {
			t.Errorf("a tool result reached the share without the tools box: %q", item.Content)
		}
	}
}
