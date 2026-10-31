package conversations

import (
	"strings"
	"testing"
)

// A run that cannot ask a person has no section teaching it when to. The section is advice about
// a capability that is not in the request, and a model reading it would spend a step calling a
// tool it does not have.
func TestAnAgentThatCannotAskHasNoAskingSection(t *testing.T) {
	withAsking := Prompt("be useful", nil, nil, true)
	if !strings.Contains(withAsking, "ask_user") {
		t.Fatal("a prompt for an agent that may ask does not mention asking")
	}

	withoutAsking := Prompt("be useful", nil, nil, false)
	if strings.Contains(withoutAsking, "ask_user") {
		t.Fatalf("a prompt for an agent that cannot ask still teaches it to: %q", withoutAsking)
	}
	if !strings.Contains(withoutAsking, "be useful") {
		t.Fatal("the person's instructions were lost with the asking section")
	}
}
