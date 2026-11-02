package service

import (
	"regexp"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/sqlparse"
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

func TestDocumentInstructionsUseSQLAndSecondArgumentOptions(t *testing.T) {
	instructions := DocumentTools(NewDocumentService(nil)).Instructions()
	examples := regexp.MustCompile(`(?s)facetivo\.ask\(\s*'([^']+)',\s*(\{[^}]+\})\)`).FindAllStringSubmatch(instructions, -1)
	if len(examples) != 2 || strings.Count(instructions, "facetivo.ask(") != len(examples) {
		t.Fatalf("示例必须全部使用 SQL 和第二参数 options，得到 %d 个", len(examples))
	}
	for _, example := range examples {
		query, err := sqlparse.Parse(example[1])
		if err != nil {
			t.Errorf("SQL 示例不能解析：%v", err)
			continue
		}
		if len(query.From) != 1 || query.From[0].Dataset != "shop-orders-pg" {
			t.Errorf("SQL 示例的数据集来源 = %+v", query.From)
		}
		for _, projection := range query.Select {
			if projection.As == "" {
				t.Errorf("SQL 示例必须显式命名投影：%s", example[1])
			}
		}
		if strings.Count(example[1], " AS ") != len(query.Select) {
			t.Errorf("SQL 示例必须使用显式 AS：%s", example[1])
		}
		if !strings.Contains(example[2], "label:") {
			t.Errorf("options 缺少 label：%s", example[2])
		}
	}
	if !strings.Contains(examples[1][2], "timeoutMs: 600000") {
		t.Error("第二个 SQL 示例缺少 timeoutMs")
	}
	for _, obsolete := range []string{
		"The third argument", "{ select:", "kind: 'column'", "carries the window",
		"question is the tree", "...",
	} {
		if strings.Contains(instructions, obsolete) {
			t.Errorf("说明仍有旧接口或占位符：%s", obsolete)
		}
	}
}

func TestDocumentInstructionsKeepReaderAndSandboxBoundaries(t *testing.T) {
	instructions := DocumentTools(NewDocumentService(nil)).Instructions()
	for _, contract := range []string{
		"It runs as whoever is", "the page holds no credential", "opaque origin",
		"submit a form", "open a window", "fetch/XHR", "permits HTTPS resource loads",
		"not blanket network isolation", "Only a page its reader has let run can ask",
		"does not cancel the server's query",
	} {
		if !strings.Contains(instructions, contract) {
			t.Errorf("说明缺少既有安全或等待契约：%s", contract)
		}
	}
	for _, overclaim := range []string{"cannot fetch\nanything else", "no network at all"} {
		if strings.Contains(instructions, overclaim) {
			t.Errorf("说明含有绝对网络隔离声明：%s", overclaim)
		}
	}
}
