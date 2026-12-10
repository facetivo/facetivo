package documents

import (
	"regexp"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// The pages domain is five tools and no delete: a run that could delete a page, or move one, would be
// a run deciding the shape of somebody's tree. What it can do is what an editor does — look, read,
// write, correct — and every one of them is behind a disclosure like the rest of the catalogue.
func TestDocumentToolsAreTheFourSteps(t *testing.T) {
	names := make([]string, 0, 5)
	for _, tool := range DocumentTools(New(nil, nil, nil)).Tools() {
		names = append(names, tool.Name())
	}
	if got := strings.Join(names, ","); got != "document_list,document_read,document_write,document_edit,document_insert" {
		t.Errorf("tools = %s", got)
	}
}

func TestDocumentToolsAreNotOfferedBeforeTheyAreRead(t *testing.T) {
	registry := testRegistry(t)
	for _, tool := range DocumentTools(New(nil, nil, nil)).Tools() {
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
	provider := DocumentTools(New(nil, nil, nil))
	for _, tool := range provider.Tools() {
		if !strings.Contains(provider.Instructions(), "`"+tool.Name()+"`") {
			t.Errorf("the instructions never mention %s", tool.Name())
		}
	}
}

// A page can draw an answer that was put away, and this section is the only place that says so: a
// model that never reads the call cannot write a page that uses it, and the page would ask the
// warehouse for numbers that were already settled.
func TestDocumentInstructionsSayHowToReadStoredAnswers(t *testing.T) {
	instructions := DocumentTools(New(nil, nil, nil)).Instructions()
	for _, said := range []string{
		"facetivo.object(",
		"facetivo.objects(",
		// A page names a prefix it can keep, not an id written into it once.
		"prefix: 'document/",
		// Where the id comes from is the half a model gets wrong: the call reads, and only a call
		// that asked to put its answer away produces one.
		"`put`",
		// What tells a reader when the numbers were true.
		"computedAt",
	} {
		if !strings.Contains(instructions, said) {
			t.Errorf("the instructions never mention %s", said)
		}
	}
}

func TestDocumentInstructionsUseSQLAndSecondArgumentOptions(t *testing.T) {
	instructions := DocumentTools(New(nil, nil, nil)).Instructions()
	examples := regexp.MustCompile(`(?s)facetivo\.(ask|submit)\(\s*'([^']+)',\s*(\{[^}]+\})\)`).FindAllStringSubmatch(instructions, -1)
	if len(examples) != 2 || examples[0][1] != "ask" || examples[1][1] != "submit" {
		t.Fatalf("all examples must use SQL and second-argument options; got %d", len(examples))
	}
	for _, example := range examples {
		query, err := sqlparse.Parse(example[2])
		if err != nil {
			t.Errorf("SQL example cannot be parsed: %v", err)
			continue
		}
		if len(query.From) != 1 || query.From[0].Dataset != "shop-orders-pg" {
			t.Errorf("SQL example dataset source = %+v", query.From)
		}
		for _, projection := range query.Select {
			if projection.As == "" {
				t.Errorf("SQL example must name projections explicitly: %s", example[2])
			}
		}
		if strings.Count(example[2], " AS ") != len(query.Select) {
			t.Errorf("SQL example must use explicit AS: %s", example[2])
		}
		if !strings.Contains(example[3], "label:") {
			t.Errorf("options missing label: %s", example[3])
		}
	}
	if !strings.Contains(instructions, "facetivo.poll(runId)") || !strings.Contains(instructions, "facetivo.release(runId)") {
		t.Error("async instructions must show polling and release")
	}
	for _, obsolete := range []string{
		"The third argument", "{ select:", "kind: 'column'", "carries the window",
		"question is the tree", "...",
	} {
		if strings.Contains(instructions, obsolete) {
			t.Errorf("instructions still contain an obsolete interface or placeholder: %s", obsolete)
		}
	}
}

func TestDocumentInstructionsKeepReaderAndSandboxBoundaries(t *testing.T) {
	instructions := DocumentTools(New(nil, nil, nil)).Instructions()
	for _, contract := range []string{
		"It runs as whoever is", "the page holds no credential", "opaque origin",
		"submit a form", "open a window", "fetch/XHR", "permits HTTPS resource loads",
		"not blanket network isolation", "HTML documents run in a sandbox when opened or previewed",
		"For a direct ask, options.timeoutMs", "does not cancel the server's query",
	} {
		if !strings.Contains(instructions, contract) {
			t.Errorf("instructions missing a safety or waiting contract: %s", contract)
		}
	}
	for _, overclaim := range []string{"cannot fetch\nanything else", "no network at all"} {
		if strings.Contains(instructions, overclaim) {
			t.Errorf("instructions claim absolute network isolation: %s", overclaim)
		}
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

// testRegistry is the catalogue this module's tools are offered through: the same one a run holds,
// built from what pages contribute and nothing else.
func testRegistry(t *testing.T) *tooling.ToolRegistry {
	t.Helper()
	return tooling.NewToolRegistry(nil, DocumentTools(New(nil, nil, nil)))
}
