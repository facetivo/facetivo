package conversations

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
)

// projectResults only touches the model copy. Identical capabilities can be
// referenced while their first occurrence is still in the active prefix.
func projectResults(messages []provider.ChatMessage, specs []domain.ToolSpec) {
	active := make(map[string]domain.ToolSpec, len(specs))
	for _, spec := range specs {
		active[spec.Name] = spec
	}
	names := map[string]string{}
	languages := map[string]string{}
	lastUser := -1
	for i, m := range messages {
		if m.Role == "user" {
			lastUser = i
		}
		for _, call := range m.ToolCalls {
			names[call.ID] = call.Name
		}
	}
	projectArtifacts(messages, names, lastUser)
	for i := range messages {
		m := &messages[i]
		if m.Role != "tool" {
			continue
		}
		switch names[m.ToolCallID] {
		case "tool_schema":
			var read domain.ToolSpec
			if json.Unmarshal([]byte(m.Content), &read) == nil && read.Name != "" {
				if spec, ok := active[read.Name]; ok && spec.Description == read.Description && bytes.Equal(spec.Parameters, read.Parameters) {
					m.Content = asJSON(map[string]any{"name": read.Name, "loaded": true})
				}
			}
		case "dataset_describe":
			m.Content = languageReference(m.Content, languages)
		case "prometheus_query":
			// Also handle older transcripts without a stored projection.
			if strings.Contains(m.Content, `"samples"`) {
				m.Content = compactSeries(m.Content)
			}
		case "dataset_ask", harness.ContextReadMessage:
			if i < lastUser && (names[m.ToolCallID] == "dataset_ask" || len(m.Content) >= 1024) {
				m.Content = historicalPage(m.Content)
			}
			// Label a reader as ready only while its schema is on this
			// specific request. Its residency can expire between turns.
			if _, ok := active[harness.ContextReadMessage]; ok && strings.Contains(m.Content, `"messageId":`) {
				var page rowPage
				if json.Unmarshal([]byte(m.Content), &page) == nil && page.MessageID != "" && page.OmittedRows > 0 {
					page.ReadyTool = harness.ContextReadMessage
					m.Content = asJSON(page)
				}
			}
		}
	}
}

func asJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func historicalPage(raw string) string {
	var p rowPage
	if json.Unmarshal([]byte(raw), &p) != nil || p.MessageID == "" || p.RowCount == 0 || p.Columns == nil {
		return raw
	}
	// A short answer stays useful, even across turns.
	if p.OmittedRows == 0 && len(raw) < 1024 {
		return raw
	}
	p.Rows = []json.RawMessage{}
	p.OmittedRows = p.RowCount
	p.NextOffset = nil
	p.Offset = 0
	return asJSON(p)
}

// Keys include the entire language, not just the engine label. Keep custom
// signatures and historical versions. The system prompt supplies the common
// signatures, while dataset_describe narrows them to the engine's subset.
func languageReference(raw string, seen map[string]string) string {
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &obj) != nil || obj["slug"] == nil || obj["sqlFunctions"] == nil {
		return raw
	}
	key := string(obj["engine"]) + "\n" + string(obj["sqlFunctions"]) + "\n" + string(obj["sqlFeatures"])
	if first, ok := seen[key]; ok {
		delete(obj, "sqlFunctions")
		delete(obj, "sqlFeatures")
		obj["sameSQLCapabilitiesAs"] = json.RawMessage(first)
	} else {
		seen[key] = string(obj["slug"])
		for _, field := range []string{"sqlFunctions", "sqlFeatures"} {
			var list []querylang.SQLCapability
			if json.Unmarshal(obj[field], &list) != nil || len(list) == 0 {
				continue
			}
			names := make([]string, 0, len(list))
			for _, entry := range list {
				if !commonSignatures[entry] {
					names = nil
					break
				}
				names = append(names, entry.Name)
			}
			if len(names) > 0 {
				obj[field], _ = json.Marshal(names)
			}
		}
	}
	return asJSON(obj)
}

var commonSignatures = func() map[querylang.SQLCapability]bool {
	out := map[querylang.SQLCapability]bool{}
	for _, capability := range append(querylang.Functions(""), querylang.SyntaxCapabilities("")...) {
		out[capability] = true
	}
	return out
}()

// Model-only encoding. Each regular series carries its own clock. Never
// interpolate a missing point, round fractional timestamps or parse a value
// (Prometheus also uses string values such as NaN and +Inf).
func compactSeries(raw string) string {
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &obj) != nil || string(obj["type"]) != `"matrix"` {
		return raw
	}
	var series []map[string]json.RawMessage
	if json.Unmarshal(obj["series"], &series) != nil {
		return raw
	}
	changed := false
	for _, s := range series {
		var points []struct {
			Time  *float64 `json:"time"`
			Value *string  `json:"value"`
		}
		decoder := json.NewDecoder(bytes.NewReader(s["samples"]))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&points) != nil || len(points) < 3 || points[0].Time == nil || points[1].Time == nil || s["values"] != nil || s["start"] != nil || s["stepSeconds"] != nil {
			continue
		}
		start := *points[0].Time
		step := *points[1].Time - start
		if step <= 0 || math.IsInf(step, 0) {
			continue
		}
		values := make([]string, 0, len(points))
		for i, p := range points {
			if p.Time == nil || p.Value == nil || *p.Time != start+float64(i)*step {
				break
			}
			values = append(values, *p.Value)
		}
		if len(values) != len(points) {
			continue
		}
		delete(s, "samples")
		s["start"], _ = json.Marshal(start)
		s["stepSeconds"], _ = json.Marshal(step)
		s["values"], _ = json.Marshal(values)
		changed = true
	}
	if !changed {
		return raw
	}
	obj["series"], _ = json.Marshal(series)
	return asJSON(obj)
}

// Compact message previews before considering
// an LLM call. Leave smaller exchanges byte-for-byte stable between steps.
func (p *stepContext) reduceResults(target int) {
	excess := p.usage.Used - target
	if excess <= 0 {
		return
	}
	previews := map[string]bool{}
	for i := range p.messages {
		m := &p.messages[i]
		for _, call := range m.ToolCalls {
			if call.Name == "dataset_ask" {
				previews[call.ID] = true
			}
		}
		if m.Role != "tool" || !previews[m.ToolCallID] || !strings.Contains(m.Content, `"messageId":`) {
			continue
		}
		short := historicalPage(m.Content)
		if saved := p.counter.count(m.Content) - p.counter.count(short); saved > 0 {
			m.Content = short
			excess -= saved
			if excess <= 0 {
				break
			}
		}
	}
	p.measure()
}

func trimToolPayloads(messages []provider.ChatMessage, c *tokenCounter, excess int) {
	queryPages := make(map[string]bool)
	reads := make(map[string]string)
	for i := range messages {
		if excess <= 0 {
			break
		}
		m := &messages[i]
		for _, call := range m.ToolCalls {
			if call.Name == "dashboard_read" || call.Name == "document_read" {
				reads[call.ID] = call.Name
			}
			if call.Name == "dataset_ask" || call.Name == harness.ContextReadMessage {
				queryPages[call.ID] = true
			}
		}
		if m.Role != "tool" {
			continue
		}
		n := c.count(m.Content)
		if n <= 256 {
			continue
		}
		if name := reads[m.ToolCallID]; name != "" {
			if ref, ok := artifactResult(name, []byte(m.Content)); ok {
				m.Content = asJSON(ref)
				excess -= n - c.count(m.Content)
				continue
			}
		}
		shortenTool(m, c, max(192, n-excess-32), queryPages[m.ToolCallID])
		excess -= n - c.count(m.Content)
	}
}

func shortenTool(m *provider.ChatMessage, c *tokenCounter, limit int, queryPage bool) {
	var page rowPage
	if queryPage && json.Unmarshal([]byte(m.Content), &page) == nil && page.MessageID != "" && page.Columns != nil {
		// Keep a usable prefix of the requested page, with the next
		// offset pointing to the first row the model has not seen.
		for len(page.Rows) > 0 {
			page.Rows = page.Rows[:len(page.Rows)/2]
			page.OmittedRows = page.RowCount - len(page.Rows)
			page.NextOffset = nil
			if len(page.Rows) > 0 {
				next := page.Offset + len(page.Rows)
				page.NextOffset = &next
				if body := asJSON(page); c.count(body) <= limit {
					m.Content = body
					return
				}
			}
		}
		page.ModelOmitted = true
		if c.count(asJSON(page)) > limit {
			page.Columns = nil
		}
		m.Content = asJSON(page)
		return
	}
	// This is deliberately not the source's "truncated" flag. Unknown payloads
	// are quoted as a partial string rather than invalid or misleading JSON.
	text := m.Content
	for n := min(len(text), limit*3); n > 0; n /= 2 {
		for n > 0 && n < len(text) && !utf8.RuneStart(text[n]) {
			n--
		}
		preview := asJSON(map[string]any{"modelOmitted": true, "notice": "Partial result. Narrow the request before drawing conclusions.", "prefix": text[:n]})
		if c.count(preview) <= limit {
			m.Content = preview
			return
		}
	}
	m.Content = `{"modelOmitted":true,"notice":"Result too large. Narrow the request."}`
}
