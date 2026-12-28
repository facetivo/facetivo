package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type resultAuthorizer interface {
	AuthorizeResult(ctx context.Context, arguments, binding string) bool
}

// Keep numbers as JSON, including IDs and decimals outside float64 precision.
// MessageID always identifies the original dataset_ask result message, even
// when returning another page. OmittedRows counts rows outside this page.
// Truncated describes the underlying query's own limit.
type rowPage struct {
	MessageID    string            `json:"messageId,omitempty"`
	ReadyTool    string            `json:"readyTool,omitempty"`
	QueryID      string            `json:"queryId,omitempty"`
	ObjectID     string            `json:"objectId,omitempty"`
	ComputedAt   string            `json:"computedAt,omitempty"`
	Cached       bool              `json:"cached"`
	Source       string            `json:"source,omitempty"`
	Columns      []string          `json:"columns"`
	Rows         []json.RawMessage `json:"rows"`
	RowCount     int               `json:"rowCount"`
	Truncated    bool              `json:"truncated"`
	Offset       int               `json:"offset"`
	OmittedRows  int               `json:"omittedRows"`
	NextOffset   *int              `json:"nextOffset,omitempty"`
	ModelOmitted bool              `json:"modelOmitted,omitempty"`
}

const previewBytes = 2048

// The stored projection has a stable size across subsequent requests. No
// sample is taken for the UI, SQL endpoint, object store or external MCP host.
func datasetPreview(payload []byte, messageID, model string, window int) string {
	// Count borderline results. Never tokenize a whole multi-megabyte table
	// merely to determine that it requires a preview.
	limit := 1536
	if window > 0 {
		limit = min(limit, max(256, window/12))
	}
	if len(payload) <= limit {
		return ""
	}
	counter := counterFor(model)
	if len(payload) <= 4*limit && counter.count(string(payload)) <= limit {
		return ""
	}
	var page rowPage
	if json.Unmarshal(payload, &page) != nil || page.Columns == nil {
		return ""
	}
	page.MessageID = messageID
	page.take(0, 12, previewBytes)
	// Leave room for the column names, flags and the next-page cursor.
	for len(page.Rows) > 0 && counter.count(asJSON(page)) > limit {
		page.Rows = page.Rows[:len(page.Rows)-1]
		page.OmittedRows++
		page.NextOffset = nil
		if n := len(page.Rows); n > 0 {
			page.NextOffset = &n
		}
	}
	body, err := json.Marshal(page)
	if err != nil || len(body) >= len(payload) {
		return ""
	}
	return string(body)
}

func (p *rowPage) take(offset, limit, budget int) {
	rows := p.Rows
	p.Offset = offset
	p.RowCount = len(rows)
	p.Rows = []json.RawMessage{}
	for _, row := range rows[offset : offset+min(limit, len(rows)-offset)] {
		if len(row) > budget {
			break
		}
		p.Rows = append(p.Rows, row)
		budget -= len(row)
	}
	p.OmittedRows = len(rows) - len(p.Rows)
	p.NextOffset = nil
	if next := offset + len(p.Rows); next < len(rows) && next > offset {
		p.NextOffset = &next
	}
}

func (s *Service) messageReader(access resultAuthorizer) tooling.Tool {
	return harness.NewContextReadMessageTool(func(ctx context.Context, in harness.ReadMessageInput) (any, error) {
		rt, ok := tooling.RuntimeFrom(ctx)
		if !ok || rt.Actor == nil || rt.ConversationID == "" || uuid.Validate(in.MessageID) != nil {
			return nil, httpx.ErrNotFound
		}
		args, key, content, err := s.repo.QueryResultMessage(ctx, rt.Actor.ID, rt.ConversationID, in.MessageID)
		if err != nil {
			return nil, err
		}
		if !access.AuthorizeResult(ctx, args, key) {
			return nil, httpx.ErrForbidden
		}
		return readPage(content, in)
	})
}

func readPage(content string, in harness.ReadMessageInput) (rowPage, error) {
	var page rowPage
	if err := json.Unmarshal([]byte(content), &page); err != nil {
		return page, err
	}
	if in.Limit == 0 {
		in.Limit = 20
	}
	if in.Offset < 0 || in.Offset > len(page.Rows) || in.Limit < 1 || in.Limit > 100 {
		return page, fmt.Errorf("use an offset from 0 to %d and a limit from 1 to 100", len(page.Rows))
	}
	page.MessageID = in.MessageID
	if len(in.Columns) > 0 {
		indices := make([]int, len(in.Columns))
		for i, name := range in.Columns {
			idx := slices.Index(page.Columns, name)
			if idx < 0 || slices.Contains(page.Columns[idx+1:], name) || slices.Contains(in.Columns[:i], name) {
				return page, errors.New("select unique column names from the original message")
			}
			indices[i] = idx
		}
		for i := in.Offset; i < min(len(page.Rows), in.Offset+in.Limit); i++ {
			var raw []json.RawMessage
			if err := json.Unmarshal(page.Rows[i], &raw); err != nil || len(raw) != len(page.Columns) {
				return page, errors.New("invalid row in query result message")
			}
			selected := make([]json.RawMessage, len(indices))
			for j, idx := range indices {
				selected[j] = raw[idx]
			}
			page.Rows[i], _ = json.Marshal(selected)
		}
		page.Columns = in.Columns
	}
	page.take(in.Offset, in.Limit, previewBytes*4)
	if in.Offset < page.RowCount && len(page.Rows) == 0 {
		return page, errors.New("row exceeds the read budget, select fewer columns")
	}
	return page, nil
}

// Rebuild references from the original messages on each cut. The summary
// model never has to transcribe a message ID.
func (s *Service) summaryReferences(ctx context.Context, p *stepContext, through int64) (string, error) {
	if s.resultAccess(p.conversation) != nil {
		raw, err := s.repo.RecentPreviews(ctx, p.conversation.ID, through)
		if err != nil {
			return "", err
		}
		return messageReferences(raw, p.counter, min(512, p.conversation.ContextWindow/24)), nil
	}
	return "", nil
}

func messageReferences(raw []string, counter *tokenCounter, limit int) string {
	// Only retain metadata that identifies the original message. Other IDs
	// (query log, object storage) cannot be used to read its rows.
	type reference struct {
		MessageID  string   `json:"messageId"`
		Source     string   `json:"source,omitempty"`
		ComputedAt string   `json:"computedAt,omitempty"`
		Columns    []string `json:"columns,omitempty"`
		RowCount   int      `json:"rowCount"`
		Truncated  bool     `json:"truncated"`
	}
	const header = "Query result messages in this conversation, newest first. Only metadata is shown. " +
		"For a row value, first call " + harness.ContextReadMessage + " with messageId and offset (row number minus one)."
	refs := ""
	for _, text := range raw {
		var ref reference
		if json.Unmarshal([]byte(text), &ref) != nil || ref.MessageID == "" {
			continue
		}
		prefix := refs
		if prefix == "" {
			prefix = header
		}
		next := prefix + "\n" + asJSON(ref)
		if counter.count(next) > limit || counter.count(asJSON(ref)) > limit/2 {
			ref.Columns = nil
			next = prefix + "\n" + asJSON(ref)
		}
		if counter.count(next) > limit {
			break
		}
		refs = next
	}
	return refs
}
