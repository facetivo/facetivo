package conversations

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestObjectLinksDoNotDependOnObjectPut(t *testing.T) {
	for _, catalogue := range [][]tooling.Catalogue{
		nil,
		{{Name: "dataset_ask", Description: "Read rows."}},
		{{Name: "object_put", Description: "Store bytes."}},
	} {
		prompt := Prompt("be useful", catalogue, nil, false)
		if strings.Count(prompt, ObjectLinksPrompt) != 1 {
			t.Fatalf("object link rules missing or repeated for %v: %q", catalogue, prompt)
		}
		for _, rule := range []string{
			"/api/objects/<objectId>/body?download=report.json",
			"actual returned objectId", "URL-encode", "does not convert",
			"signed-in session and object access", "not\npublic share links",
		} {
			if !strings.Contains(prompt, rule) {
				t.Errorf("missing rule %q", rule)
			}
		}
	}
}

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
