package agents

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// A form that fixes one error per save is a form somebody gives up on, so the check answers every
// field that is wrong at once. The provider is empty on purpose: the check reaches the store only
// when there is a provider to look up, which is what lets this test run without one.
func TestAgentValidationNamesTheFieldsAtOnce(t *testing.T) {
	service := &Service{tools: testRegistry(t)}
	_, err := service.normalize(context.Background(), AgentInput{
		Name:          map[string]string{"en": ""},
		Description:   map[string]string{},
		SystemPrompt:  "",
		DefaultLocale: "en",
		ProviderID:    "",
		Tools:         []string{"memory_put", "not_a_tool"},
		Starters:      map[string][]string{"en": {"one", "two", "three", "four", "five"}},
		Visibility:    "public",
	}, nil)

	var failure *httpx.Error
	if !errors.As(err, &failure) {
		t.Fatalf("validation returned %v, want a field error", err)
	}
	for _, field := range []string{"name", "providerId", "tools", "starters", "visibility"} {
		if failure.Fields[field] == "" {
			t.Errorf("%s was not reported: %v", field, failure.Fields)
		}
	}
	if !strings.Contains(failure.Fields["tools"], "not_a_tool") {
		t.Errorf("the tool error does not say which tool: %q", failure.Fields["tools"])
	}
}

// A name is a thing somebody picks from a list, not a paragraph.
func TestAgentNameHasAWidth(t *testing.T) {
	service := &Service{tools: testRegistry(t)}
	_, err := service.normalize(context.Background(), AgentInput{
		Name:          map[string]string{"en": strings.Repeat("a", maxAgentNameRunes+1)},
		DefaultLocale: "en",
		ProviderID:    "",
	}, nil)

	var failure *httpx.Error
	if !errors.As(err, &failure) || failure.Fields["name"] == "" {
		t.Fatalf("an over-long name was accepted: %v", err)
	}
}

// The content model is a real set of languages, not an open tag namespace, and the default name is
// the one the unique index and a conversation title use.
func TestAgentContentLocalesAndWidthsAreChecked(t *testing.T) {
	service := &Service{tools: testRegistry(t)}
	_, err := service.normalize(context.Background(), AgentInput{
		Name:          map[string]string{"en": strings.Repeat("a", maxAgentNameRunes+1)},
		DefaultLocale: "fr",
		ProviderID:    "",
		SystemPrompt:  strings.Repeat("a", maxAgentPromptRunes+1),
	}, nil)

	var failure *httpx.Error
	if !errors.As(err, &failure) {
		t.Fatalf("bad content was accepted: %v", err)
	}
	for _, field := range []string{"name", "defaultLocale", "systemPrompt"} {
		if failure.Fields[field] == "" {
			t.Errorf("%s was not reported: %v", field, failure.Fields)
		}
	}
}

// Exact language, then its base tag, then the agent's default locale.
func TestLocalizedTextFallsBackToTheDefaultLocale(t *testing.T) {
	values := map[string]string{"en": "Order Analyst", "zh": "\u8ba2\u5355\u5206\u6790\u5e08"}
	if got := domain.LocalizedText(values, "zh", "en-US"); got != "Order Analyst" {
		t.Fatalf("en-US chose %q", got)
	}
	if got := domain.LocalizedText(values, "zh", "fr"); got != "\u8ba2\u5355\u5206\u6790\u5e08" {
		t.Fatalf("an untranslated language chose %q", got)
	}
	if got := domain.LocalizedText(nil, "zh", "en"); got != "" {
		t.Fatalf("an empty map chose %q", got)
	}
}

// testRegistry is a catalogue with the harness's own tools: enough for a validation check that only
// asks whether a name exists.
func testRegistry(t *testing.T) *tooling.ToolRegistry {
	t.Helper()
	return tooling.NewToolRegistry(harness.HarnessTools())
}
