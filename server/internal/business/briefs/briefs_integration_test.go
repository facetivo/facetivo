package briefs

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func TestBriefImportAndAccess(t *testing.T) {
	dsn := os.Getenv("BRIEFS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BRIEFS_TEST_DATABASE_URL to test workspace briefs against PostgreSQL")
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
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	user := func() *domain.User {
		id := platformdb.NewID()
		exec(`INSERT INTO users (id, username, name, role_key) VALUES ($1, $2, 'Brief editor', 'member')`, id, "brief-"+id[:8])
		return &domain.User{ID: id, Role: domain.RoleMember}
	}
	owner, reader, outsider := user(), user(), user()
	defer exec(`DELETE FROM users WHERE id IN ($1, $2, $3)`, owner.ID, reader.ID, outsider.ID)
	home := platformdb.NewID()
	exec(`INSERT INTO groups (id, name, created_by) VALUES ($1, $2, $3)`, home, "Brief test "+home, owner.ID)
	defer exec(`DELETE FROM groups WHERE id = $1`, home)
	exec(`INSERT INTO group_members (group_id, user_id, role) VALUES ($1, $2, 'manager'), ($1, $3, 'member')`, home, owner.ID, reader.ID)
	service := New(NewRepo(pool), groups.New(groups.NewRepo(pool), nil, accounts.NewRepo(pool)))

	title, body, from := "渠道调整", "第一行\r\n> 退款 100%", "2026-12-01"
	fields := Fields{Title: &title, Body: &body, EffectiveFrom: &from}
	if _, err := service.Create(ctx, reader, Input{GroupID: home, Fields: fields}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("reader created a brief: %v", err)
	}
	if _, err := service.ListPublished(ctx, outsider, home, "", 1, 20); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("outsider read the group handbook: %v", err)
	}
	otherBody, invalidDate := "独立资料，同名但不同内容", "2026-02-31"
	sameTitle := Fields{Title: &title, Body: &otherBody}
	invalid := Fields{Title: &title, Body: &otherBody, EffectiveFrom: &invalidDate}
	statuses := func(rows []ImportRow, wanted ...string) {
		t.Helper()
		if len(rows) != len(wanted) {
			t.Fatalf("got %d rows, want %d", len(rows), len(wanted))
		}
		for i, status := range wanted {
			if rows[i].Index != i || rows[i].Status != status {
				t.Fatalf("row %d = %+v, want %q", i, rows[i], status)
			}
		}
	}
	batch, err := service.Import(ctx, owner, ImportInput{GroupID: home, Rows: []Fields{fields, fields, sameTitle}, Preview: true})
	if err != nil || batch.Imported != 0 {
		t.Fatalf("preview = %+v, %v", batch, err)
	}
	statuses(batch.Rows, "ready", "duplicate", "ready")
	batch, err = service.Import(ctx, owner, ImportInput{GroupID: home, Rows: []Fields{fields, invalid}})
	if err != nil || batch.Imported != 0 || batch.Rows[1].Errors["effectiveFrom"] == "" {
		t.Fatalf("invalid batch = %+v, %v", batch, err)
	}
	statuses(batch.Rows, "ready", "invalid")
	batch, err = service.Import(ctx, owner, ImportInput{GroupID: home, Rows: []Fields{fields, fields, sameTitle}})
	if err != nil || batch.Imported != 2 {
		t.Fatalf("import = %+v, %v", batch, err)
	}
	statuses(batch.Rows, "imported", "duplicate", "imported")
	batch, err = service.Import(ctx, owner, ImportInput{GroupID: home, Rows: []Fields{fields, sameTitle}})
	if err != nil || batch.Imported != 0 {
		t.Fatalf("repeat import = %+v, %v", batch, err)
	}
	statuses(batch.Rows, "duplicate", "duplicate")

	filtered, err := service.ListPublished(ctx, reader, home, "退款 100%", 1, 10)
	if err != nil || len(filtered.Items) != 1 || filtered.Items[0].Body != "" || filtered.Items[0].EffectiveFrom != from {
		t.Fatalf("metadata search = %+v, %v", filtered, err)
	}
	id := filtered.Items[0].ID
	value, err := service.Published(ctx, reader, home, id)
	if err != nil || value.Body != "第一行\n> 退款 100%" {
		t.Fatalf("complete brief = %+v, %v", value, err)
	}
	if _, err := service.Published(ctx, reader, "", id); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("personal chat read a group brief: %v", err)
	}
	if _, err := service.Create(ctx, owner, Input{Fields: fields}); err != nil {
		t.Fatalf("deduplication must be scoped to one workspace: %v", err)
	}
	published := false
	value, err = service.Update(ctx, owner, id, Input{Fields: Fields{Published: &published}, ExpectedVersion: value.Version})
	if err != nil || value.Published || value.Version != 2 {
		t.Fatalf("unpublish = %+v, %v", value, err)
	}
	if _, err := service.Published(ctx, owner, home, id); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("draft leaked into the published reader: %v", err)
	}
	if _, err := service.Get(ctx, reader, id); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("draft leaked to a workspace reader: %v", err)
	}
	if err := service.Delete(ctx, owner, id, 1); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("stale delete = %v", err)
	}
	if err := service.Delete(ctx, owner, id, value.Version); err != nil {
		t.Fatal(err)
	}
}
