package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/httpx"
)

// A form that fixes one error per save is a form somebody gives up on, so the check answers every
// field that is wrong at once. The provider is empty on purpose: the check reaches the store only
// when there is a provider to look up, which is what lets this test run without one.
func TestAgentValidationNamesTheFieldsAtOnce(t *testing.T) {
	service := &AgentService{tools: testRegistry(t)}
	_, err := service.normalize(context.Background(), AgentInput{
		Name:       "",
		ProviderID: "",
		Tools:      []string{"memory_put", "not_a_tool"},
		Starters:   []string{"one", "two", "three", "four", "five"},
	}, nil)

	var failure *httpx.Error
	if !errors.As(err, &failure) {
		t.Fatalf("validation returned %v, want a field error", err)
	}
	for _, field := range []string{"name", "providerId", "tools", "starters"} {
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
	service := &AgentService{tools: testRegistry(t)}
	_, err := service.normalize(context.Background(), AgentInput{
		Name:       strings.Repeat("a", maxAgentNameRunes+1),
		ProviderID: "",
	}, nil)

	var failure *httpx.Error
	if !errors.As(err, &failure) || failure.Fields["name"] == "" {
		t.Fatalf("an over-long name was accepted: %v", err)
	}
}
