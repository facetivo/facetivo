package conversations

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
)

// Only a successful, identified artifact can replace bulky model input. The
// actual arguments remain available in the transcript and event stream.
type artifactRef struct {
	ReadWith     string `json:"readWith"`
	DocumentID   string `json:"documentId,omitempty"`
	Slug         string `json:"slug,omitempty"`
	Revision     string `json:"revision,omitempty"`
	Published    int64  `json:"publishedVersion,omitempty"`
	DraftSeq     int64  `json:"draftSeq,omitempty"`
	DashboardID  string `json:"dashboardId,omitempty"`
	Version      *int64 `json:"version,omitempty"`
	BaseVersion  int64  `json:"baseVersion,omitempty"`
	ModelOmitted bool   `json:"modelOmitted,omitempty"`
}

func (ref artifactRef) key() string { return ref.ReadWith + "/" + ref.DocumentID + ref.DashboardID }

func artifactResult(name string, payload []byte) (artifactRef, bool) {
	switch name {
	case "document_read", "document_edit", "document_insert", "document_write":
		var r struct {
			Artifact struct {
				DocumentID                 string
				PublishedVersion, DraftSeq int64
			}
			Slug, Revision string
		}
		if json.Unmarshal(payload, &r) == nil && r.Artifact.DocumentID != "" && r.Slug != "" {
			return artifactRef{ReadWith: "document_read", DocumentID: r.Artifact.DocumentID, Slug: r.Slug,
				Revision: r.Revision, Published: r.Artifact.PublishedVersion, DraftSeq: r.Artifact.DraftSeq, ModelOmitted: true}, true
		}
	case "dashboard_read", "dashboard_create", "dashboard_update":
		var r struct {
			DashboardID string
			Version     *int64
			BaseVersion int64
		}
		if json.Unmarshal(payload, &r) == nil && r.DashboardID != "" && r.Version != nil && *r.Version >= 0 && r.BaseVersion > 0 {
			return artifactRef{ReadWith: "dashboard_read", DashboardID: r.DashboardID, Version: r.Version, BaseVersion: r.BaseVersion, ModelOmitted: true}, true
		}
	}
	return artifactRef{}, false
}

// Never put invented fields in a historical function call. Models can copy
// such fields on the next edit. Confirm that the server applied the large
// values so a missing body in history doesn't look like a failed write.
func projectWrite(name, raw, result string) (string, string) {
	switch name {
	case "document_write", "document_edit", "document_insert", "dashboard_create", "dashboard_update":
	default:
		return "", ""
	}
	if len(raw) < 512 {
		return "", ""
	}
	var fields, receipt map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &fields) != nil || json.Unmarshal([]byte(result), &receipt) != nil || receipt == nil {
		return "", ""
	}
	var omitted []string
	for key, value := range fields {
		switch key {
		case "slug", "dashboardId", "baseVersion", "expectedVersion", "expectedRevision", "all", "format":
			continue
		case "title", "name", "folderId", "grid", "theme", "removePanelIds", "removeSectionIds":
			if len(value) < 256 {
				continue
			}
		case "panels", "sections", "panelPatches", "sectionPatches":
			var entries []struct{ ID string }
			if json.Unmarshal(value, &entries) != nil {
				return "", ""
			}
			take := min(12, len(entries))
			ids := make([]string, 0, take)
			for _, entry := range entries[:take] {
				ids = append(ids, entry.ID)
			}
			receipt[key+"Scope"], _ = json.Marshal(struct {
				IDs   []string `json:"ids"`
				Total int      `json:"total"`
			}{ids, len(entries)})
		case "body", "find", "replace", "after", "text", "description":
		default:
			return "", ""
		}
		delete(fields, key)
		omitted = append(omitted, key)
	}
	if len(omitted) == 0 {
		return "", ""
	}
	slices.Sort(omitted)
	receipt["appliedInFull"], _ = json.Marshal(omitted)
	brief, reply := asJSON(fields), asJSON(receipt)
	if len(brief)+len(reply) >= len(raw)+len(result) {
		return "", ""
	}
	return brief, reply
}

func (s *Service) artifactReaders(c *domain.Conversation) []string {
	var enabled []string
	if s.tools != nil {
		for _, name := range []string{"document_read", "dashboard_read"} {
			if _, ok := s.tools.Get(name); ok && (c.Tools == nil || slices.Contains(c.Tools, name)) {
				enabled = append(enabled, name)
			}
		}
	}
	return enabled
}

// A handover preserves the document locator and observed history, but must
// not supply an edit revision without the source. Remove it from the input
// to the summarizer too. An exact read in the retained tail is still valid.
func omitDocumentRevisions(messages []provider.ChatMessage) {
	ids := map[string]bool{}
	for i := range messages {
		m := &messages[i]
		for j := range m.ToolCalls {
			call := &m.ToolCalls[j]
			switch call.Name {
			case "document_read", "document_edit", "document_insert", "document_write":
				ids[call.ID] = true
				call.Arguments = withoutRevision(call.Arguments, "expectedRevision")
			}
		}
		if m.Role == "tool" && ids[m.ToolCallID] {
			m.Content = withoutRevision(m.Content, "revision")
		}
	}
}

func withoutRevision(raw, key string) string {
	if !strings.Contains(raw, `"`+key+`"`) {
		return raw
	}
	var data map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &data) != nil || data[key] == nil {
		return raw
	}
	delete(data, key)
	return literalDocumentBody(asJSON(data))
}

func artifactReferences(values, readers []string, counter *tokenCounter, limit int) string {
	const header = "Recent artifacts and their last observed versions. Load readWith using tool_schema if needed. Before editing a summarized document, search it for the original text and a fresh revision."
	seen := map[string]bool{}
	text := ""
	for _, value := range values {
		var ref artifactRef
		if json.Unmarshal([]byte(value), &ref) != nil || !slices.Contains(readers, ref.ReadWith) || seen[ref.key()] {
			continue
		}
		seen[ref.key()] = true
		ref.ModelOmitted = false
		ref.Revision = ""
		next := text
		if next == "" {
			next = header
		}
		next += "\n" + asJSON(ref)
		if counter.count(next) > limit {
			break
		}
		text = next
		if len(seen) == 4 {
			break
		}
	}
	return text
}

// A successful write supersedes earlier reads of that artifact in the
// active step. Keep different excerpts of the same revision together. Do
// not drop failed calls, unconfirmed writes or another artifact's data.
func projectArtifacts(messages []provider.ChatMessage, names map[string]string, lastUser int) {
	latest := map[string]artifactRef{}
	replies := map[string]*provider.ChatMessage{}
	seen := map[string]bool{}
	for i := len(messages) - 1; i >= 0; i-- {
		m := &messages[i]
		// Pre-migration calls have their full arguments. Compact confirmed
		// writes only, and keep the actual function and its matching reply.
		for j := range m.ToolCalls {
			call := &m.ToolCalls[j]
			if result := replies[call.ID]; result != nil && call.Status == domain.ToolOK {
				if args, brief := projectWrite(call.Name, call.Arguments, result.Content); args != "" {
					call.Arguments, result.Content = args, brief
				}
			}
		}
		if m.Role != "tool" {
			continue
		}
		name := names[m.ToolCallID]
		switch name {
		case "document_read", "document_write", "document_edit", "document_insert", "dashboard_read", "dashboard_create", "dashboard_update":
		default:
			continue
		}
		ref, ok := artifactResult(name, []byte(m.Content))
		if !ok {
			continue
		}
		newest, found := latest[ref.key()]
		if !found {
			latest[ref.key()] = ref
		}
		if name != ref.ReadWith {
			replies[m.ToolCallID] = m
			continue
		}
		duplicate := false
		if len(m.Content) > 2048 {
			duplicate = seen[m.Content]
			seen[m.Content] = true
		}
		if duplicate || (i < lastUser && len(m.Content) > 2048) || (found && !ref.sameRevision(newest)) {
			m.Content = asJSON(ref)
		} else if name == "document_read" {
			m.Content = literalDocumentBody(m.Content)
		}
	}
}

// Chat content is plain text. Re-encode escaped markup as literal HTML for
// the model. Decoding the JSON preserves escaped backslashes in source code.
func literalDocumentBody(raw string) string {
	if !strings.Contains(raw, `\u003`) && !strings.Contains(raw, `\u0026`) {
		return raw
	}
	var obj map[string]any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&obj) != nil || obj["body"] == nil {
		return raw
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(obj) != nil {
		return raw
	}
	return strings.TrimSpace(out.String())
}

func (ref artifactRef) sameRevision(other artifactRef) bool {
	if ref.Version == nil || other.Version == nil {
		return ref.Revision == other.Revision
	}
	return *ref.Version == *other.Version && ref.BaseVersion == other.BaseVersion
}

// When the very last exchange is a whole-page save, removing its required
// body can make a model submit the same page again. Let it see that call
// once if it fits. The history query fetches at most 64 KiB for this check.
// Subsequent steps, summaries and tight windows use the compact receipt.
func (p *stepContext) keepJustSavedPage() {
	if len(p.messages) < 2 {
		return
	}
	last := p.messages[len(p.messages)-1]
	if last.Role != "tool" {
		return
	}
	calls := p.history.Calls[last.ToolCallID]
	if len(calls) != 1 || calls[0].Status != domain.ToolOK || calls[0].Name != "document_write" || len(calls[0].Arguments) > 64<<10 {
		return
	}
	step := &p.messages[len(p.messages)-2]
	for i := range step.ToolCalls {
		call := &step.ToolCalls[i]
		if call.ID != last.ToolCallID || call.Arguments == calls[0].Arguments {
			continue
		}
		full := literalDocumentBody(calls[0].Arguments)
		window := p.conversation.ContextWindow
		limit := 4096
		if window > 0 {
			limit = min(limit, window/8)
		}
		if p.counter.count(full) > limit {
			return
		}
		short, raw, usage := call.Arguments, p.raw, p.usage
		call.Arguments = full
		p.measure()
		if window > 0 && p.usage.Used > softLimit(window) {
			call.Arguments, p.raw, p.usage = short, raw, usage
		}
		return
	}
}
