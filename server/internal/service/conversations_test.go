package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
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
	messages := requestMessages("system", history, calls)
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

func TestDocumentArtifactUsesStableID(t *testing.T) {
	artifact := documentArtifact("document-id", 7, 3, true)
	if artifact["documentId"] != "document-id" || artifact["draftSeq"] != int64(7) || artifact["publishedVersion"] != int64(3) {
		t.Fatalf("incomplete artifact: %+v", artifact)
	}
	if _, ok := documentArtifact("id", 0, 3, false)["draftSeq"]; ok {
		t.Fatal("published version must not be marked as a draft")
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

	messages := requestMessages("you are a harness", history, nil)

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

	messages := requestMessages("you are a harness", history, nil)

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

	messages := requestMessages("you are a harness", history, calls)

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

	messages := requestMessages("you are a harness", history, nil)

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

	asked := requestMessages("summarise", thoughtless(history), nil)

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

	messages := requestMessages("you are a harness", history, nil)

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
	messages := requestMessages("you are a harness", history, nil)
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

// The name of a thread is what somebody called it: their first line, in one line, short enough
// for a list to show.
func TestATitleIsTheFirstLineOfWhatWasTyped(t *testing.T) {
	cases := []struct{ said, want string }{
		{"Check yesterday's usage", "Check yesterday's usage"},
		{"Check yesterday's usage\nThen break it down by source", "Check yesterday's usage"},
		{"  Multiple   spaces\nSecond line", "Multiple spaces"},
		{"", ""},
		{"   \n  ", ""},
	}
	for _, one := range cases {
		if got := tidyTitle(one.said); got != one.want {
			t.Fatalf("title of %q = %q, want %q", one.said, got, one.want)
		}
	}

	long := strings.Repeat("\u5f88\u957f\u7684\u4e00\u6bb5\u8bdd ", 20)
	if got := []rune(tidyTitle(long)); len(got) > 61 {
		t.Fatalf("a long title was not cut: %d runes", len(got))
	}
}
