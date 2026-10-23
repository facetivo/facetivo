package service

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// The pages domain is five tools and no delete: a run that could delete a page, or move one, would be
// a run deciding the shape of somebody's tree. What it can do is what an editor does — look, read,
// write, correct — and every one of them is behind a disclosure like the rest of the catalogue.
func TestDocumentToolsAreTheFourSteps(t *testing.T) {
	names := make([]string, 0, 5)
	for _, tool := range DocumentTools(NewDocumentService(nil)).Tools() {
		names = append(names, tool.Name())
	}
	if got := strings.Join(names, ","); got != "document_list,document_read,document_write,document_edit,document_insert" {
		t.Errorf("tools = %s", got)
	}
}

func TestDocumentToolsAreNotOfferedBeforeTheyAreRead(t *testing.T) {
	registry := testRegistry(t)
	for _, tool := range DocumentTools(NewDocumentService(nil)).Tools() {
		if registry.Visible(tool.Name(), nil) {
			t.Errorf("%s is callable before anything has been read", tool.Name())
		}
		read := map[string]domain.ToolDisclosure{tool.Name(): {First: 1, Last: 1}}
		if !registry.Visible(tool.Name(), read) {
			t.Errorf("%s is still not callable after being read", tool.Name())
		}
	}
}

// The section a run reads has to name the tools it can actually call: a prompt that mentions a tool
// the catalogue does not have is a model asking for a door that is not there.
func TestDocumentInstructionsNameTheirOwnTools(t *testing.T) {
	provider := DocumentTools(NewDocumentService(nil))
	for _, tool := range provider.Tools() {
		if !strings.Contains(provider.Instructions(), "`"+tool.Name()+"`") {
			t.Errorf("the instructions never mention %s", tool.Name())
		}
	}
}
