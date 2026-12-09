package documents

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func TestDocumentPublishedVersionHistory(t *testing.T) {
	dsn := os.Getenv("DOCUMENTS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set DOCUMENTS_TEST_DATABASE_URL to test document version history")
	}
	ctx := context.Background()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := platformdb.Open(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	owner := &domain.User{ID: platformdb.NewID(), Role: domain.RoleOwner}
	member := &domain.User{ID: platformdb.NewID(), Role: domain.RoleMember}
	for _, user := range []*domain.User{owner, member} {
		if _, err := pool.ExecContext(ctx, `INSERT INTO users (id, username, name, role_key, status)
		VALUES ($1, $2, $3, $4, 'active')`, user.ID, "doc-"+user.ID[:8], user.ID, user.Role); err != nil {
			t.Fatal(err)
		}
		defer pool.ExecContext(ctx, `DELETE FROM users WHERE id=$1`, user.ID)
	}
	service := New(NewRepo(pool), nil, groups.New(groups.NewRepo(pool), nil, nil))
	first, err := service.Create(ctx, owner, DocumentInput{Title: ptr("Original title"), Body: ptr("Original document")})
	if err != nil {
		t.Fatal(err)
	}
	versions, err := service.ListVersions(ctx, owner, first.ID, 0, 20)
	if err != nil || versions.CurrentVersion != first.Version || len(versions.Items) != 1 ||
		versions.Items[0].Version != first.Version || versions.Items[0].CreatedBy != owner.ID {
		t.Fatalf("initial history: %+v %v", versions, err)
	}
	second, err := service.Update(ctx, owner, first.ID, DocumentInput{Body: ptr("Published changes"), ExpectedVersion: first.Version})
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := service.Update(ctx, owner, first.ID, DocumentInput{Slug: ptr("renamed"), Visibility: ptr("public"), ExpectedVersion: second.Version})
	if err != nil {
		t.Fatal(err)
	}
	noop, err := service.Update(ctx, owner, first.ID, DocumentInput{Body: ptr("Published changes"), ExpectedVersion: metadata.Version})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveDraft(ctx, owner, first.ID, DocumentInput{Title: ptr("Local draft"), Body: ptr("Draft only"), ExpectedVersion: noop.Version, DraftRevision: &DocumentDraftRevision{}}); err != nil {
		t.Fatal(err)
	}
	versions, err = service.ListVersions(ctx, owner, first.ID, 0, 1)
	if err != nil || versions.CurrentVersion != noop.Version || len(versions.Items) != 1 ||
		versions.Items[0].Version != second.Version || versions.NextBefore != second.Version {
		t.Fatalf("only meaningful publications should be in paginated history: %+v %v", versions, err)
	}
	older, err := service.ListVersions(ctx, owner, first.ID, versions.NextBefore, 1)
	if err != nil || len(older.Items) != 1 || older.Items[0].Version != first.Version || older.NextBefore != 0 {
		t.Fatalf("older history: %+v %v", older, err)
	}
	if _, err := service.Get(ctx, member, first.ID); err != nil {
		t.Fatalf("public document unreadable: %v", err)
	}
	if _, err := service.ListVersions(ctx, member, first.ID, 0, 20); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("public reader could enumerate historical content: %v", err)
	}
	if _, err := service.GetVersion(ctx, member, first.ID, first.Version); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("public reader could read historical content: %v", err)
	}
	if _, err := service.RestoreVersion(ctx, member, first.ID, first.Version, noop.Version); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("public reader could restore historical content: %v", err)
	}
	if _, err := service.RestoreVersion(ctx, owner, first.ID, first.Version, second.Version); err == nil {
		t.Fatal("stale restore succeeded")
	}
	if _, err := service.RestoreVersion(ctx, owner, first.ID, metadata.Version, noop.Version); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("missing history unexpectedly restored: %v", err)
	}
	restored, err := service.RestoreVersion(ctx, owner, first.ID, first.Version, noop.Version)
	if err != nil || restored.Version != noop.Version+1 || restored.Title != first.Title || restored.Body != first.Body ||
		restored.Format != first.Format || restored.BodySHA256 != first.BodySHA256 || restored.Slug != "renamed" || restored.Visibility != domain.DocumentPublic {
		t.Fatalf("restore: %+v %v", restored, err)
	}
	draft, err := service.DraftOf(ctx, owner, first.ID)
	if err != nil || draft == nil || draft.Title != "Local draft" || draft.Body != "Draft only" || draft.BaseVersion != noop.Version {
		t.Fatalf("restore lost or changed the draft: %+v %v", draft, err)
	}
	versions, err = service.ListVersions(ctx, owner, first.ID, 0, 20)
	if err != nil || len(versions.Items) != 3 || versions.Items[0].Version != restored.Version ||
		versions.Items[0].RestoredFromVersion == nil || *versions.Items[0].RestoredFromVersion != first.Version {
		t.Fatalf("restore was not recorded as a new version: %+v %v", versions, err)
	}
	previous, err := service.GetVersion(ctx, owner, first.ID, second.Version)
	if err != nil || previous.Body != second.Body || previous.Title != second.Title {
		t.Fatalf("restore lost the previously published content: %+v %v", previous, err)
	}
	if err := service.Delete(ctx, owner, first.ID, restored.Version); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRowContext(ctx, `SELECT count(*) FROM document_versions WHERE document_id=$1`, first.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("history retained after deletion: %d %v", count, err)
	}

	home := platformdb.NewID()
	if _, err := pool.ExecContext(ctx, `INSERT INTO groups (id, name, created_by, everyone) VALUES ($1, $2, $3, true)`,
		home, "Editors "+home, owner.ID); err != nil {
		t.Fatal(err)
	}
	defer pool.ExecContext(ctx, `DELETE FROM groups WHERE id=$1`, home)
	shared, err := service.Create(ctx, owner, DocumentInput{Title: ptr("Shared title"), Body: ptr("Shared original"), GroupID: &home})
	if err != nil {
		t.Fatal(err)
	}
	changed, err := service.Update(ctx, member, shared.ID, DocumentInput{Body: ptr("Collaborator change"), ExpectedVersion: shared.Version})
	if err != nil {
		t.Fatal(err)
	}
	versions, err = service.ListVersions(ctx, member, shared.ID, 0, 20)
	if err != nil || len(versions.Items) != 2 || versions.Items[0].CreatedBy != member.ID || versions.Items[0].CreatedByName != member.ID {
		t.Fatalf("everyone workspace history: %+v %v", versions, err)
	}
	if _, err := service.SaveDraft(ctx, member, shared.ID, DocumentInput{Body: ptr("Another draft"), ExpectedVersion: changed.Version, DraftRevision: &DocumentDraftRevision{}}); err != nil {
		t.Fatal(err)
	}
	start, results := make(chan struct{}), make(chan error, 2)
	for _, editor := range []*domain.User{owner, member} {
		go func() {
			<-start
			_, err := service.RestoreVersion(ctx, editor, shared.ID, shared.Version, changed.Version)
			results <- err
		}()
	}
	close(start)
	firstResult, secondResult := <-results, <-results
	if firstResult != nil {
		firstResult, secondResult = secondResult, firstResult
	}
	var conflict *httpx.Error
	if firstResult != nil || !errors.As(secondResult, &conflict) || conflict.Status != http.StatusConflict {
		t.Fatalf("concurrent restores should allow exactly one writer: %v, %v", firstResult, secondResult)
	}
	versions, err = service.ListVersions(ctx, member, shared.ID, 0, 20)
	if err != nil || len(versions.Items) != 3 || versions.Items[0].Version != changed.Version+1 {
		t.Fatalf("concurrent restore created incorrect history: %+v %v", versions, err)
	}
	draft, err = service.DraftOf(ctx, member, shared.ID)
	if err != nil || draft == nil || draft.Body != "Another draft" {
		t.Fatalf("collaborator's draft lost: %+v %v", draft, err)
	}
	privateHome := platformdb.NewID()
	if _, err := pool.ExecContext(ctx, `INSERT INTO groups (id, name, created_by) VALUES ($1, $2, $3)`,
		privateHome, "Restricted "+privateHome, owner.ID); err != nil {
		t.Fatal(err)
	}
	defer pool.ExecContext(ctx, `DELETE FROM groups WHERE id=$1`, privateHome)
	child, err := service.Create(ctx, owner, DocumentInput{Title: ptr("Nested page"), Body: ptr("Nested content"), GroupID: &home, ParentID: &shared.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.repo.MoveDocument(ctx, shared.ID, &privateHome, nil, []string{shared.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ListVersions(ctx, member, child.ID, 0, 20); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("editor from the previous workspace could enumerate history: %v", err)
	}
	if _, err := service.GetVersion(ctx, member, child.ID, child.Version); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("editor from the previous workspace could read a version: %v", err)
	}
	if _, err := service.RestoreVersion(ctx, member, child.ID, child.Version, child.Version+1); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("editor from the previous workspace could restore a version: %v", err)
	}
	if _, err := service.RestoreVersion(ctx, owner, child.ID, child.Version, child.Version); !errors.As(err, &conflict) || conflict.Status != http.StatusConflict {
		t.Fatalf("moving a child did not invalidate the expected version: %v", err)
	}
	if _, err := service.GetVersion(ctx, owner, "invalid", child.Version); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("malformed document ID: %v", err)
	}
	if _, err := service.RestoreVersion(ctx, owner, child.ID, child.Version, 0); !errors.As(err, &conflict) || conflict.Status != http.StatusUnprocessableEntity {
		t.Fatalf("missing expected version: %v", err)
	}
}
