package dashboards

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/business/promquery"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func TestDashboardVersionHistory(t *testing.T) {
	dsn := os.Getenv("DASHBOARDS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set DASHBOARDS_TEST_DATABASE_URL to an empty PostgreSQL test database")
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
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	owner := &domain.User{ID: platformdb.NewID(), Role: domain.RoleOwner}
	editor := &domain.User{ID: platformdb.NewID(), Role: domain.RoleMember}
	outsider := &domain.User{ID: platformdb.NewID(), Role: domain.RoleMember}
	home := platformdb.NewID()
	exec(`INSERT INTO users (id, username, name, role_key, status) VALUES
		($1,'history-owner','Owner','owner','active'), ($2,'history-editor','Editor','member','active'),
		($3,'history-outsider','Outsider','member','active')`, owner.ID, editor.ID, outsider.ID)
	exec(`INSERT INTO groups (id, name, everyone, created_by) VALUES ($1,'History workspace',false,$2)`, home, owner.ID)
	exec(`INSERT INTO group_members(group_id,user_id) VALUES ($1,$2), ($1,$3)`, home, owner.ID, editor.ID)
	service := New(NewRepo(pool), groups.New(groups.NewRepo(pool), nil, nil), nil, nil)

	first := DashboardInput{
		Name: "Original title", Description: "Original description", GroupID: &home,
		Body: domain.DashboardBody{Panels: []domain.DashboardPanel{
			{ID: "original", X: 2, Y: 3, W: 4, H: 6, Viz: json.RawMessage(`{"kind":"text","text":"First notes"}`)},
		}},
	}
	shell, draft, err := service.CreateDraft(ctx, owner, first)
	if err != nil {
		t.Fatal(err)
	}
	id := shell.ID
	history, err := service.ListVersions(ctx, editor, id, 0, 20)
	if err != nil || len(history.Items) != 0 {
		t.Fatalf("unpublished draft leaked into version history: %+v %v", history, err)
	}
	published, err := service.PublishDraft(ctx, editor, id, draft.Version)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := service.GetVersion(ctx, owner, id, published.Version)
	if err != nil || snapshot.CreatedBy != editor.ID || snapshot.CreatedByName != "Editor" ||
		snapshot.Name != first.Name || snapshot.Description != first.Description || !reflect.DeepEqual(snapshot.Body, published.Body) {
		t.Fatalf("first publication not captured with the publishing editor: %+v %v", snapshot, err)
	}

	write := DashboardInput{Name: "Second title", Description: "Second description", ExpectedVersion: published.Version}
	second, err := service.Update(ctx, owner, id, write)
	if err != nil {
		t.Fatal(err)
	}
	write.ExpectedVersion = second.Version
	unchanged, err := service.Update(ctx, owner, id, write)
	if err != nil {
		t.Fatal(err)
	}
	history, err = service.ListVersions(ctx, editor, id, 0, 1)
	if err != nil || len(history.Items) != 1 || history.Items[0].Version != second.Version ||
		history.CurrentVersion != unchanged.Version || history.NextBefore != second.Version {
		t.Fatalf("expected one changed version with an exclusive cursor: %+v %v", history, err)
	}
	older, err := service.ListVersions(ctx, owner, id, history.NextBefore, 1)
	if err != nil || len(older.Items) != 1 || older.Items[0].Version != published.Version || older.NextBefore != 0 {
		t.Fatalf("original page of history: %+v %v", older, err)
	}
	if _, err := service.ListVersions(ctx, outsider, id, 0, 20); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("outsider could list versions: %v", err)
	}
	if _, err := service.GetVersion(ctx, outsider, id, published.Version); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("outsider could read a version: %v", err)
	}
	if _, err := service.RestoreVersion(ctx, outsider, id, published.Version, unchanged.Version); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("outsider could restore a version: %v", err)
	}
	if _, err := service.GetVersion(ctx, owner, "invalid-id", published.Version); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("malformed dashboard ID did not return not found: %v", err)
	}

	folder, err := service.CreateFolder(ctx, owner, FolderInput{Name: "Current folder", GroupID: &home})
	if err != nil {
		t.Fatal(err)
	}
	moved, err := service.Move(ctx, editor, id, &folder.ID)
	if err != nil {
		t.Fatal(err)
	}
	staged, err := service.SaveDraft(ctx, owner, id, DashboardDraftInput{
		DashboardInput: DashboardInput{Name: "Independent draft"}, BaseVersion: moved.Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	restored, err := service.RestoreVersion(ctx, editor, id, published.Version, moved.Version)
	if err != nil || restored.Version != moved.Version+1 || restored.ID != id || restored.CreatedBy != owner.ID ||
		restored.GroupID == nil || *restored.GroupID != home || restored.FolderID == nil || *restored.FolderID != folder.ID ||
		restored.Name != snapshot.Name || restored.Description != snapshot.Description || !reflect.DeepEqual(restored.Body, snapshot.Body) {
		t.Fatalf("restore did not copy historical content onto the current dashboard: %+v %v", restored, err)
	}
	if pending, err := service.Draft(ctx, owner, id); err != nil || !reflect.DeepEqual(pending, staged) {
		t.Fatalf("restore changed the pending draft: %+v %v", pending, err)
	}
	if _, err := service.PublishDraft(ctx, owner, id, staged.Version); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("stale draft replaced the restored version: %v", err)
	}
	if _, err := service.RestoreVersion(ctx, owner, id, second.Version, moved.Version); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("stale restore replaced the newer version: %v", err)
	}

	history, err = service.ListVersions(ctx, owner, id, 0, 20)
	if err != nil || len(history.Items) != 3 || history.CurrentVersion != restored.Version ||
		history.Items[0].RestoredFromVersion == nil || *history.Items[0].RestoredFromVersion != published.Version ||
		history.Items[0].CreatedBy != editor.ID || history.Items[1].Version != second.Version {
		t.Fatalf("restore should record its source and leave the previous version recoverable: %+v %v", history, err)
	}
	recovered, err := service.RestoreVersion(ctx, owner, id, second.Version, restored.Version)
	if err != nil || recovered.Name != second.Name || recovered.Description != second.Description ||
		!reflect.DeepEqual(recovered.Body, second.Body) {
		t.Fatalf("previous version could not be recovered after restore: %+v %v", recovered, err)
	}

	t.Run("concurrent restores share one head", func(t *testing.T) {
		start, results := make(chan struct{}), make(chan error, 2)
		for _, version := range []int64{second.Version, published.Version} {
			go func() {
				<-start
				_, err := service.RestoreVersion(ctx, owner, id, version, recovered.Version)
				results <- err
			}()
		}
		close(start)
		first, last := <-results, <-results
		if first != nil {
			first, last = last, first
		}
		if first != nil || !errors.Is(last, httpx.ErrConflict) {
			t.Fatalf("one restore should succeed and the other should conflict: %v, %v", first, last)
		}
		history, err := service.ListVersions(ctx, owner, id, 0, 20)
		if err != nil || history.CurrentVersion != recovered.Version+1 || len(history.Items) != 5 {
			t.Fatalf("concurrent restores committed more than one revision: %+v %v", history, err)
		}
	})

	t.Run("removed sources are checked again", func(t *testing.T) {
		connection := platformdb.NewID()
		exec(`INSERT INTO prometheus_connections(id,name,base_url,auth,allow_personal) VALUES
			($1,'History connection','http://127.0.0.1:9090','{"kind":"none"}',false)`, connection)
		service.prometheus = promquery.New(pool, nil, nil, service.spaces.CanSee)
		initial, err := service.Create(ctx, owner, DashboardInput{
			Name: "With metrics", GroupID: &home, Body: domain.DashboardBody{Panels: []domain.DashboardPanel{{
				ID: "metrics", W: 6, H: 6, Viz: json.RawMessage(`{"kind":"line"}`),
				Prometheus: &domain.DashboardPrometheusSource{
					ConnectionID: connection, Queries: []domain.DashboardPrometheusQuery{{ID: "A", Expression: "up"}}, RangeSeconds: 300,
				},
			}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		revision, err := service.GetVersion(ctx, owner, initial.ID, initial.Version)
		if err != nil || revision.CreatedBy != owner.ID || !revision.CreatedAt.Equal(initial.CreatedAt) || !reflect.DeepEqual(revision.Body, initial.Body) {
			t.Fatalf("direct creation did not capture its published snapshot: %+v %v", revision, err)
		}
		updated, err := service.Update(ctx, owner, initial.ID, DashboardInput{Name: "Without metrics", ExpectedVersion: initial.Version})
		if err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE prometheus_connections SET restricted = true WHERE id = $1`, connection)
		_, err = service.RestoreVersion(ctx, editor, initial.ID, initial.Version, updated.Version)
		var validation *httpx.Error
		if !errors.As(err, &validation) || validation.Fields["body.panels[0].prometheus.connectionId"] == "" {
			t.Fatalf("restore should respect the active connection grants: %v", err)
		}
		current, err := service.Get(ctx, owner, initial.ID)
		if err != nil || current.Version != updated.Version || len(current.Body.Panels) != 0 {
			t.Fatalf("failed restore changed the dashboard: %+v %v", current, err)
		}
	})

	t.Run("restore keeps the saved body and uses the current locale", func(t *testing.T) {
		var locale string
		if err := pool.QueryRowContext(ctx, `SELECT value ->> 'locale' FROM settings WHERE key = 'content.language'`).Scan(&locale); err != nil {
			t.Fatal(err)
		}
		legacyID := platformdb.NewID()
		exec(`INSERT INTO dashboards(id,name,body,created_by)
			VALUES ($1,'Legacy representation','{"theme":{"palette":"warm"},"panels":[{"id":"text","w":4,"h":4,
				"viz":{"kind":"text"},"title":{"en":"Title","zh":"标题"},"defaultLocale":"old",
				"futureOption":"keep"}],"futureLayout":"kept"}',$2)`, legacyID, owner.ID)
		exec(`INSERT INTO dashboard_versions (dashboard_id, version, name, description, body, created_at, created_by)
			SELECT id, version, name, description, body, created_at, created_by FROM dashboards WHERE id = $1`, legacyID)
		current, err := service.Update(ctx, owner, legacyID, DashboardInput{Name: "New layout", ExpectedVersion: 1})
		if err != nil {
			t.Fatal(err)
		}
		restored, err := service.RestoreVersion(ctx, owner, legacyID, 1, current.Version)
		if err != nil || len(restored.Body.Panels) != 1 || restored.Body.Panels[0].DefaultLocale != locale ||
			restored.Body.Theme == nil || restored.Body.Theme.Palette != "warm" {
			t.Fatalf("saved representation was not restored under locale %q: %+v %v", locale, restored, err)
		}
		var layout, panel string
		if err := pool.QueryRowContext(ctx, `SELECT body ->> 'futureLayout', body #>> '{panels,0,futureOption}'
			FROM dashboards WHERE id = $1`, legacyID).Scan(&layout, &panel); err != nil || layout != "kept" || panel != "keep" {
			t.Fatalf("restore lost unmodeled layout fields: %q %q %v", layout, panel, err)
		}
	})
}
