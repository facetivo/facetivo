package documents

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// An editor can discard a draft and create another with the same seq. Include
// its generation, the published version and the stable ID (slugs can be reused).
func documentRevision(id string, w *WorkingCopy) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%d/%d", id, w.Version, w.Seq, w.UpdatedAt.UnixMicro())))
	return fmt.Sprintf("%x", sum[:8])
}

func toolCopy(ctx context.Context, d *Service, rt tooling.Runtime, slug, expected string, writing bool) (string, *WorkingCopy, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return "", nil, errors.New("name the page using its slug from document_list")
	}
	// Keep legacy MCP calls compatible. Native edits must name the exact working copy.
	if writing && rt.ToolCallID != "" && expected == "" {
		return "", nil, errors.New("supply expectedRevision from the latest document_read or write result. For a new document_write, omit slug")
	}
	page, err := pageByName(ctx, d, rt, slug)
	if err != nil {
		return "", nil, err
	}
	w, err := d.workingCopy(ctx, rt.Actor, page)
	if err != nil {
		return "", nil, err
	}
	if err := inWorkspace(w.GroupID, rt.GroupID); err != nil {
		return "", nil, err
	}
	if expected != "" && expected != documentRevision(page.ID, w) {
		return "", nil, fmt.Errorf("document changed: %w. Read it again and check the change before editing", httpx.ErrConflict)
	}
	return page.ID, w, nil
}

func documentResult(id string, w *WorkingCopy) map[string]any {
	state := "published"
	if w.Draft {
		state = "draft"
	}
	return map[string]any{
		"artifact": documentArtifact(id, w.Seq, w.Version, w.Draft),
		"slug":     w.Slug, "title": w.Title, "format": string(w.Format), "state": state,
		"version": w.Version, "seq": w.Seq, "revision": documentRevision(id, w),
	}
}

// Slice by code point so minified HTML, emoji and a single long line can be
// read without splitting UTF-8 or changing any text used as an edit anchor.
func (in documentReadIn) excerpt(out map[string]any, body string, native bool) error {
	length := utf8.RuneCountInString(body)
	out["length"] = length
	selection := in.Offset != nil || in.Limit != nil || in.Search != nil
	if in.Overview && in.Full || selection && (in.Overview || in.Full) {
		return errors.New("choose only one of overview, full, or an excerpt")
	}
	if in.Overview {
		return nil
	}
	if in.Full || !selection && (!native || length <= 4096) {
		out["body"] = body
		return nil
	}
	offset, limit := 0, 1200
	if in.Offset != nil {
		offset = *in.Offset
	}
	if in.Search != nil {
		limit = 480
	}
	if in.Limit != nil {
		limit = *in.Limit
	}
	if offset < 0 || offset > length || limit < 1 || limit > 8192 {
		return fmt.Errorf("use an offset from 0 to %d and a limit from 1 to 8192", length)
	}
	if in.Search != nil {
		needle := *in.Search
		n := utf8.RuneCountInString(needle)
		if n == 0 || n > limit {
			return errors.New("search must be nonempty and fit in the excerpt limit")
		}
		tail := afterCharacters(body, offset)
		index := strings.Index(tail, needle)
		out["found"] = index >= 0
		out["matches"] = strings.Count(body, needle)
		if index < 0 {
			return nil
		}
		match := offset + utf8.RuneCountInString(tail[:index])
		out["matchOffset"] = match
		if strings.Contains(tail[index+len(needle):], needle) {
			out["nextOffset"] = match + n
		}
		offset = max(0, min(match-(limit-n)/2, length-limit))
	} else if offset+limit < length {
		out["nextOffset"] = offset + limit
	}
	out["offset"] = offset
	out["partial"] = offset > 0 || limit < length
	part := afterCharacters(body, offset)
	out["body"] = part[:len(part)-len(afterCharacters(part, limit))]
	return nil
}

// Avoid allocating a rune slice the size of a whole page for one small span.
func afterCharacters(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[i:]
		}
		n--
	}
	return ""
}
