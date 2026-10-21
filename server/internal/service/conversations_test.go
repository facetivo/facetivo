package service

import (
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// Earlier turns are answered without their working-out. It stays on the row — the page reads it
// back — but the model answering the newest question pays for every character of it on every
// turn and can do nothing with it.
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
