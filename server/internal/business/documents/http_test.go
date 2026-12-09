package documents

import (
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func TestDocumentTag(t *testing.T) {
	item := &domain.Document{ID: "doc-1", Version: 6, Position: 1}
	nested := &domain.Document{ID: "doc-1", Version: 6, Position: 1, ParentID: ptr("doc-0")}
	draft := &domain.DocumentDraft{OwnerID: "user-1", Seq: 3, UpdatedAt: time.UnixMicro(1000)}
	otherDraft := &domain.DocumentDraft{OwnerID: "user-2", Seq: 3, UpdatedAt: draft.UpdatedAt}

	cases := []struct {
		name string
		item *domain.Document
		held *domain.DocumentDraft
		want string
	}{
		{"a page at the top", item, nil, `W/"doc-1-v6-top-1"`},
		{"a page under another", nested, nil, `W/"doc-1-v6-doc-0-1"`},
		{"with the reader's draft", item, draft, `W/"doc-1-v6-top-1-duser-1-3-1000"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := documentTag(tc.item, tc.held); got != tc.want {
				t.Fatalf("tag %q, want %q", got, tc.want)
			}
		})
	}

	// Two writers hold two different unfinished texts under one slug. A tag that ignored whose draft
	// it was would let one of them be told "unchanged" about the other's copy.
	if documentTag(item, draft) == documentTag(item, otherDraft) {
		t.Fatal("two readers' drafts share a tag")
	}
	recreated := *draft
	recreated.UpdatedAt = recreated.UpdatedAt.Add(time.Microsecond)
	if documentTag(item, draft) == documentTag(item, &recreated) {
		t.Fatal("recreated draft reused the previous draft's tag")
	}
	// A move renumbers the siblings around the page that moved, without touching their version.
	moved := *item
	moved.Position = 2
	if documentTag(item, nil) == documentTag(&moved, nil) {
		t.Fatal("a page that changed position kept its tag")
	}
}

func TestBodyTag(t *testing.T) {
	if got := bodyTag("d0c5b1a7"); got != `"d0c5b1a7"` {
		t.Fatalf("body tag %q", got)
	}
}

func ptr(value string) *string { return &value }
