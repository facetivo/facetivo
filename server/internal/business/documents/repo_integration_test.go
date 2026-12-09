package documents

import (
	"context"
	"errors"
	"os"
	"testing"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

func TestCreateDocumentReturnsInsertedPage(t *testing.T) {
	dsn := os.Getenv("DOCUMENTS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set DOCUMENTS_TEST_DATABASE_URL to test document creation against PostgreSQL")
	}
	ctx := context.Background()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := platformdb.Open(ctx, dsn, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	ownerID, groupID, readerID := platformdb.NewID(), platformdb.NewID(), platformdb.NewID()
	if _, err := pool.ExecContext(ctx, `INSERT INTO users (id, username, name, role_key, status)
		VALUES ($1, $2, 'Document author', 'owner', 'active')`, ownerID, "author-"+ownerID[:8]); err != nil {
		t.Fatal(err)
	}
	defer pool.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, ownerID)
	if _, err := pool.ExecContext(ctx, `INSERT INTO users (id, username, name, role_key, status)
		VALUES ($1, $2, 'Document reader', 'member', 'active')`, readerID, "reader-"+readerID[:8]); err != nil {
		t.Fatal(err)
	}
	defer pool.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, readerID)
	if _, err := pool.ExecContext(ctx, `INSERT INTO groups (id, name, created_by) VALUES ($1, $2, $3)`,
		groupID, "Editorial "+groupID, ownerID); err != nil {
		t.Fatal(err)
	}
	defer pool.ExecContext(ctx, `DELETE FROM groups WHERE id = $1`, groupID)
	defer pool.ExecContext(ctx, `DELETE FROM documents WHERE owner_id = $1`, ownerID)

	// An author can keep a personal page and a group page under the same reference name.
	repo := NewRepo(pool)
	slug := "weekly-review"
	first, err := repo.CreateDocument(ctx, ownerID, nil, slug, 0, DocumentWrite{})
	if err != nil {
		t.Fatal(err)
	}
	body := "The editorial team's weekly review."
	second, err := repo.CreateDocument(ctx, ownerID, &groupID, slug, 0, DocumentWrite{Body: &body})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID || second.GroupID == nil || *second.GroupID != groupID || second.Body != body {
		t.Fatalf("group create returned the wrong page: %+v", second)
	}
	if _, err := repo.CreateDocument(ctx, ownerID, &groupID, slug, 1, DocumentWrite{}); !errors.Is(err, ErrSlugTaken) {
		t.Fatalf("duplicate reference in the same group: %v", err)
	}

	// The outline names an unpublished page using only the reader's own draft.
	blank, err := repo.CreateDocument(ctx, ownerID, &groupID, "new-report", 1, DocumentWrite{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveDocumentDraft(ctx, blank.ID, ownerID, "Draft report", "Report body", blank.Version, DocumentDraftRevision{}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveDocumentDraft(ctx, second.ID, ownerID, "Unpublished rename", body, second.Version, DocumentDraftRevision{}); err != nil {
		t.Fatal(err)
	}
	for _, view := range []struct{ user, expectedTitle string }{{ownerID, "Draft report"}, {readerID, blank.Title}} {
		outline, err := repo.ListDocumentNodes(ctx, DocumentListParams{OwnerID: view.user, GroupID: groupID, VisibleGroups: []string{groupID}, Page: 1, PageSize: 20})
		if err != nil {
			t.Fatal(err)
		}
		titles := make(map[string]string, len(outline.Nodes))
		for _, node := range outline.Nodes {
			titles[node.ID] = node.Title
		}
		if title, found := titles[blank.ID]; !found || title != view.expectedTitle || titles[second.ID] != second.Title {
			t.Fatalf("outline returned wrong titles: %+v", titles)
		}
	}
	old, err := repo.GetDocumentDraft(ctx, blank.ID, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	newer, err := repo.SaveDocumentDraft(ctx, blank.ID, ownerID, "Newer draft", "New body", blank.Version, DocumentDraftRevision{Seq: old.Seq, UpdatedAt: old.UpdatedAt})
	if err != nil {
		t.Fatal(err)
	}
	stale := DocumentDraftRevision{Seq: old.Seq, UpdatedAt: old.UpdatedAt}
	if _, err := repo.SaveDocumentDraft(ctx, blank.ID, ownerID, "Stale edit", body, blank.Version, stale); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("stale editor overwrote a newer draft: %v", err)
	}
	if _, err := repo.UpdateDocument(ctx, blank.ID, DocumentWrite{ActorID: ownerID, Body: &body, DraftRevision: &stale}, blank.Version); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("stale editor published over a newer draft: %v", err)
	}
	if held, err := repo.GetDocumentDraft(ctx, blank.ID, ownerID); err != nil || held.Seq != newer.Seq || held.Body != "New body" {
		t.Fatalf("rejected writes changed the saved draft: %+v %v", held, err)
	}
	if err := repo.DiscardDocumentDraft(ctx, blank.ID, ownerID, old.Seq, old.UpdatedAt); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("stale confirmation did not conflict: %v", err)
	}
	if err := repo.DiscardDocumentDraft(ctx, blank.ID, ownerID, newer.Seq, newer.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveDocumentDraft(ctx, blank.ID, ownerID, "Deleted draft", body, blank.Version, stale); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("stale editor recreated a discarded draft: %v", err)
	}
	if _, err := repo.SaveDocumentDraft(ctx, blank.ID, ownerID, "Recreated draft", "New copy", blank.Version, DocumentDraftRevision{}); err != nil {
		t.Fatal(err)
	}
	if err := repo.DiscardDocumentDraft(ctx, blank.ID, ownerID, old.Seq, old.UpdatedAt); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("stale confirmation matched a recreated draft: %v", err)
	}
}
