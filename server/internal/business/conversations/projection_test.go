package conversations

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
)

func savedRows(count int) string {
	rows := make([]string, count)
	for i := range rows {
		rows[i] = fmt.Sprintf(`[%d,9007199254740993,"渠道%02d",12.7000]`, i+1, i%20)
	}
	return `{"queryId":"q","objectId":"o","cached":true,"computedAt":"2026-01-01T00:00:00Z","source":"warehouse","sql":"select ...","columns":["id","uid","channel","value"],"rows":[` + strings.Join(rows, ",") + `],"truncated":true}`
}

func TestPreviewAndExactReadKeepResultMetadataAndPrecision(t *testing.T) {
	if datasetPreview([]byte(savedRows(2)), "r", "qwen4", 32768) != "" {
		t.Fatal("small results must stay intact")
	}
	raw := savedRows(5000)
	view := datasetPreview([]byte(raw), "r", "qwen4", 32768)
	var p rowPage
	if json.Unmarshal([]byte(view), &p) != nil || len(p.Rows) != 12 || p.RowCount != 5000 || p.OmittedRows != 4988 || p.NextOffset == nil || *p.NextOffset != 12 || !p.Truncated || p.MessageID != "r" || p.QueryID != "q" || p.ObjectID != "o" || p.ComputedAt == "" || !p.Cached {
		t.Fatalf("lost metadata: %.500s", view)
	}
	if !strings.Contains(string(p.Rows[0]), "9007199254740993") {
		t.Fatal("preview rounded a number")
	}
	paged, err := readPage(raw, harness.ReadMessageInput{MessageID: "r", Offset: 4998, Limit: 3, Columns: []string{"value", "uid", "id"}})
	if err != nil || len(paged.Rows) != 2 || string(paged.Rows[0]) != `[12.7000,9007199254740993,4999]` || paged.NextOffset != nil || paged.OmittedRows != 4998 || !paged.Truncated {
		t.Fatalf("page=%+v err=%v", paged, err)
	}
	if strings.Contains(historicalPage(view), "9007199254740993") {
		t.Fatal("old preview kept bulk rows")
	}
	ref := messageReferences([]string{view}, counterFor("qwen4"), 512)
	if !strings.Contains(ref, harness.ContextReadMessage) || !strings.Contains(ref, `"messageId":"r"`) || !strings.Contains(ref, `"rowCount":5000`) {
		t.Fatalf("locator: %s", ref)
	}
	for _, field := range []string{"9007199254740993", `"rows"`, "queryId", "objectId"} {
		if strings.Contains(ref, field) {
			t.Fatalf("unexpected %q in message metadata: %s", field, ref)
		}
	}
	if messageReferences([]string{view}, counterFor("qwen4"), 10) != "" {
		t.Fatal("unbounded locator")
	}
	for _, input := range []harness.ReadMessageInput{{Offset: -1}, {Offset: 3}, {Limit: -1}, {Limit: 101}, {Columns: []string{"hidden"}}, {Columns: []string{"id", "id"}}} {
		if _, err := readPage(savedRows(2), input); err == nil {
			t.Errorf("accepted %+v", input)
		}
	}
}

func TestMessageIDOnOtherToolsDoesNotImplyQueryAccess(t *testing.T) {
	raw := `{"messageId":"r","columns":["n"],"rows":[[` + strings.Repeat("9", 1024) + `]],"rowCount":1}`
	for _, name := range []string{"dataset_ask", harness.ContextReadMessage, "other"} {
		msgs := []provider.ChatMessage{
			{Role: "assistant", ToolCalls: []domain.ToolCall{{Name: name, ID: "call"}}},
			{Role: "tool", ToolCallID: "call", Content: raw},
		}
		trimToolPayloads(msgs, counterFor("qwen4"), 900)
		var page rowPage
		if err := json.Unmarshal([]byte(msgs[1].Content), &page); err != nil || !page.ModelOmitted {
			t.Fatal(name, "missing omission marker", err)
		}
		if (page.MessageID == "r") != (name != "other") {
			t.Fatal(name, "incorrect query message reference", msgs[1].Content)
		}
	}
}

func TestWideRowsAndNarrowWindows(t *testing.T) {
	raw := `{"columns":["a","b"],"rows":[[1,"` + strings.Repeat("界", 3000) + `"],[2,"ok"]]}`
	view := datasetPreview([]byte(raw), "r", "qwen4", 4096)
	if !strings.Contains(view, `"omittedRows":2`) || strings.Contains(view, `"nextOffset"`) {
		t.Fatal("wide preview should identify missing rows without emitting a non-advancing cursor")
	}
	if _, err := readPage(raw, harness.ReadMessageInput{}); err == nil {
		t.Fatal("oversized row accepted")
	}
	read, err := readPage(raw, harness.ReadMessageInput{Columns: []string{"a"}})
	if err != nil || len(read.Rows) != 2 || string(read.Rows[0]) != "[1]" || read.Truncated {
		t.Fatal("could not read a narrow subset", err)
	}
	if datasetPreview([]byte(savedRows(22)), "r", "qwen4", 4096) == "" {
		t.Fatal("did not apply the window-relative token threshold")
	}
}

func TestReaderAvailabilityIsScopedToOneRequest(t *testing.T) {
	view := datasetPreview([]byte(savedRows(200)), "r", "qwen4", 8192)
	if strings.Contains(view, "readyTool") {
		t.Fatal("residency leaked into a stored preview")
	}
	for _, active := range []bool{true, false} {
		var tools []domain.ToolSpec
		if active {
			tools = []domain.ToolSpec{{Name: harness.ContextReadMessage}}
		}
		messages := []provider.ChatMessage{
			{Role: "assistant", ToolCalls: []domain.ToolCall{{ID: "r", Name: "dataset_ask"}}},
			{Role: "tool", ToolCallID: "r", Content: view},
			{Role: "user", Content: "show row 100"},
		}
		projectResults(messages, tools)
		if got := messages[1].Content; strings.Contains(got, `"readyTool":"context_read_message"`) != active || !strings.Contains(got, `"omittedRows":200`) {
			t.Fatal(got)
		}
	}
}

func TestRegularSeriesPreserveTimestampsAndExceptionalValues(t *testing.T) {
	raw := `{"type":"matrix","truncated":true,"warnings":["late"],"series":[
    {"labels":{"node":"one"},"samples":[{"time":100.5,"value":"-0"},{"time":100.75,"value":"NaN"},{"time":101,"value":"+Inf"}]},
    {"samples":[{"time":1,"value":"1"},{"time":2,"value":"2"},{"time":4,"value":"3"}]},
    {"samples":[{"time":1,"value":"1","other":true},{"time":2,"value":"2"},{"time":3,"value":"3"}]}]}`
	content := compactSeries(raw)
	var obj struct {
		Series    []map[string]any
		Truncated bool
		Warnings  []string
	}
	if json.Unmarshal([]byte(content), &obj) != nil || !obj.Truncated || len(obj.Warnings) != 1 || len(obj.Series) != 3 {
		t.Fatal(content)
	}
	one := obj.Series[0]
	if one["start"] != 100.5 || one["stepSeconds"] != 0.25 || !reflect.DeepEqual(one["values"], []any{"-0", "NaN", "+Inf"}) || one["samples"] != nil || one["labels"] == nil {
		t.Fatal(one)
	}
	if obj.Series[1]["samples"] == nil || obj.Series[2]["samples"] == nil || compactSeries(content) != content {
		t.Fatal("lossy series or unstable encoding")
	}
}

func TestProjectionOnlyDeduplicatesEquivalentResidentContracts(t *testing.T) {
	spec := domain.ToolSpec{Name: "ask", Description: "ask it", Parameters: json.RawMessage(`{"type":"object"}`)}
	raw := asJSON(spec)
	caps := querylang.Functions("postgresql")
	describe := func(slug string) string {
		return asJSON(map[string]any{"slug": slug, "engine": "postgresql", "sqlFunctions": caps, "columns": []string{"sales"}})
	}
	msgs := []provider.ChatMessage{
		{Role: "assistant", ToolCalls: []domain.ToolCall{{ID: "a", Name: "tool_schema"}, {ID: "b", Name: "dataset_describe"}, {ID: "c", Name: "dataset_describe"}}},
		{Role: "tool", ToolCallID: "a", Content: raw},
		{Role: "tool", ToolCallID: "b", Content: describe("x")},
		{Role: "tool", ToolCallID: "c", Content: describe("y")},
	}
	projectResults(msgs, nil)
	if msgs[1].Content != raw || !strings.Contains(msgs[2].Content, `"sum"`) || strings.Contains(msgs[2].Content, `"signature"`) || !strings.Contains(msgs[3].Content, `"sameSQLCapabilitiesAs":"x"`) || !strings.Contains(msgs[3].Content, "sales") {
		t.Fatalf("bad model projection %.180s / %.180s", msgs[2].Content, msgs[3].Content)
	}
	projectResults(msgs, []domain.ToolSpec{spec})
	if !strings.Contains(msgs[1].Content, `"loaded":true`) {
		t.Fatal("duplicate tool schema")
	}
	spec.Parameters = json.RawMessage(`{"type":"string"}`)
	msgs[1].Content = raw
	projectResults(msgs, []domain.ToolSpec{spec})
	if msgs[1].Content != raw {
		t.Fatal("changed contract was hidden")
	}
	custom := `{"slug":"z","sqlFunctions":[{"name":"special","signature":"custom()"}]}`
	if !strings.Contains(languageReference(custom, map[string]string{}), "custom()") {
		t.Fatal("unknown signature dropped")
	}
}

func TestMultipleResultsInOneStepFitWithoutTrimmingTheQuestion(t *testing.T) {
	h := []domain.Message{{Role: domain.RoleUser, Content: "preserve this"}}
	step := 1
	calls := map[string][]domain.ToolCall{}
	for _, id := range []string{"a", "b", "c", "d"} {
		calls[id] = []domain.ToolCall{{ID: id, Name: "other", Arguments: "{}"}}
		h = append(h, domain.Message{Role: domain.RoleToolCall, StepIndex: &step, ID: id}, domain.Message{Role: domain.RoleToolResult, StepIndex: &step, ToolCallID: id, Content: strings.Repeat("9", 1024)})
	}
	p := testStep(4096, h...)
	p.history.Calls = calls
	p.assemble(h)
	if p.chooseCut(3200) != 0 {
		t.Fatal("would split a step")
	}
	if err := (&Service{}).fitContext(t.Context(), nil, p, &provider.ChatOptions{}); err != nil || p.usage.Used > inputLimit(4096, 0) {
		t.Fatalf("usage %+v, %v", p.usage, err)
	}
	if p.messages[1].Content != "preserve this" || !strings.Contains(p.messages[3].Content, "modelOmitted") || p.messages[len(p.messages)-1].Content != strings.Repeat("9", 1024) {
		t.Fatal("wanted original question, explicit omission and intact latest result")
	}
}
