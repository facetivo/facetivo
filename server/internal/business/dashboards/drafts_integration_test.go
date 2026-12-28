package dashboards

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestDashboardDraftCollaboration(t *testing.T) {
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
	member := &domain.User{ID: platformdb.NewID(), Role: domain.RoleMember}
	reader := &domain.User{ID: platformdb.NewID(), Role: domain.RoleMember}
	home := platformdb.NewID()
	exec(`INSERT INTO users (id, username, name, role_key, status) VALUES
		($1,'draft-owner','Owner','owner','active'), ($2,'draft-member','Member','member','active'),
		($3,'draft-reader','Reader','member','active')`, owner.ID, member.ID, reader.ID)
	exec(`INSERT INTO groups (id, name, everyone, created_by) VALUES ($1, 'Team charts', false, $2)`, home, owner.ID)
	exec(`INSERT INTO group_members (group_id, user_id) VALUES ($1,$2), ($1,$3)`, home, owner.ID, member.ID)
	service := New(NewRepo(pool), groups.New(groups.NewRepo(pool), nil, nil), nil, nil)
	body := domain.DashboardBody{Panels: []domain.DashboardPanel{{
		ID: "summary", W: 6, H: 8, Viz: json.RawMessage(`{"kind":"text","text":"Team notes"}`),
	}}}
	input := DashboardInput{Name: "Initial draft", GroupID: &home, Description: "Draft detail", Body: body}
	if _, _, err := service.CreateDraft(ctx, reader, input); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("a non-member created a draft: %v", err)
	}
	abandoned, abandonedDraft, err := service.CreateDraft(ctx, owner, DashboardInput{Name: "Abandoned", GroupID: &home, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.DiscardDraft(ctx, owner, abandoned.ID, abandonedDraft.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Get(ctx, owner, abandoned.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("the discarded first draft left its dashboard behind: %v", err)
	}
	board, draft, err := service.CreateDraft(ctx, owner, input)
	if err != nil || board.Published || !board.CanEdit || board.Description != "" || len(board.Body.Panels) != 0 ||
		draft.Version <= 0 || draft.BaseVersion != board.Version || len(draft.Body.Panels) != 1 {
		t.Fatalf("draft is not separate from the canonical dashboard: board=%+v draft=%+v error=%v", board, draft, err)
	}
	if _, err := service.Get(ctx, reader, board.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("a user outside the restricted workspace saw the unpublished dashboard: %v", err)
	}
	readList, err := service.List(ctx, reader, &home, "", 1, 10)
	if err != nil || readList.Total != 0 {
		t.Fatalf("unpublished dashboard listed to a reader: %+v %v", readList, err)
	}
	editList, err := service.List(ctx, member, &home, "", 1, 10)
	if err != nil || editList.Total != 1 || editList.Items[0].Published {
		t.Fatalf("collaborator cannot discover the unpublished dashboard: %+v %v", editList, err)
	}
	if _, err := service.Update(ctx, owner, board.ID, DashboardInput{Name: "Bypassed publish", Body: body}); err == nil {
		t.Fatal("direct PUT published a draft")
	}
	if shared, err := service.Draft(ctx, member, board.ID); err != nil || shared == nil || shared.Version != draft.Version {
		t.Fatalf("the other workspace member did not see the same draft: %+v %v", shared, err)
	}
	save := DashboardDraftInput{
		DashboardInput:       DashboardInput{Name: "Editor changes", Description: "Prepared for review", Body: body},
		ExpectedDraftVersion: draft.Version,
		BaseVersion:          board.Version,
	}
	next, err := service.SaveDraft(ctx, member, board.ID, save)
	if err != nil || next.Version <= draft.Version || next.Name != "Editor changes" {
		t.Fatalf("workspace member could not revise the shared draft: %+v %v", next, err)
	}
	for _, term := range []string{"Editor changes", "for review"} {
		found, err := service.List(ctx, member, &home, term, 1, 10)
		if err != nil || found.Total != 1 || found.Items[0].Name != next.Name || found.Items[0].Description != next.Description ||
			found.Items[0].PanelCount != 1 || !found.Items[0].UpdatedAt.Equal(next.UpdatedAt) || found.Items[0].Published {
			t.Fatalf("directory did not find the renamed draft by %q: %+v %v", term, found, err)
		}
	}
	if found, err := service.List(ctx, member, &home, "Initial draft", 1, 10); err != nil || found.Total != 0 {
		t.Fatalf("directory matched the unpublished shell name: %+v %v", found, err)
	}
	if found, err := service.List(ctx, reader, &home, next.Name, 1, 10); err != nil || found.Total != 0 {
		t.Fatalf("draft metadata listed to a reader: %+v %v", found, err)
	}
	if _, err := service.SaveDraft(ctx, owner, board.ID, save); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("a stale edit overwrote the draft: %v", err)
	}
	if _, err := service.PublishDraft(ctx, owner, board.ID, draft.Version); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("a stale editor published a newer draft: %v", err)
	}
	published, err := service.PublishDraft(ctx, member, board.ID, next.Version)
	if err != nil || !published.Published || published.Name != next.Name || len(published.Body.Panels) != 1 || published.Version != board.Version+1 {
		t.Fatalf("publish did not apply the exact draft: %+v %v", published, err)
	}
	if old, err := service.Draft(ctx, owner, board.ID); err != nil || old != nil {
		t.Fatalf("published draft was not cleared: %+v %v", old, err)
	}
	if _, err := service.Get(ctx, reader, board.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("a published dashboard escaped its restricted workspace: %v", err)
	}
	if _, err := service.Draft(ctx, reader, board.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("a user outside the restricted workspace entered the draft editor: %v", err)
	}
	if _, err := service.Update(ctx, reader, board.ID, DashboardInput{Name: "Unauthorized", Body: body}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("a user outside the restricted workspace wrote canonical content: %v", err)
	}

	save.ExpectedDraftVersion = 0
	save.BaseVersion = published.Version
	save.Name = "Next draft"
	staged, err := service.SaveDraft(ctx, owner, board.ID, save)
	if err != nil || staged.Version <= next.Version {
		t.Fatalf("draft revision was reused after publication: %+v %v", staged, err)
	}
	if read, err := service.Get(ctx, member, board.ID); err != nil || read.Name != next.Name || read.Version != published.Version {
		t.Fatalf("staging changed the published dashboard: %+v %v", read, err)
	}
	if found, err := service.List(ctx, member, &home, next.Name, 1, 10); err != nil || found.Total != 1 ||
		found.Items[0].Name != next.Name || !found.Items[0].Published || !found.Items[0].UpdatedAt.Equal(published.UpdatedAt) {
		t.Fatalf("directory showed staged changes as published: %+v %v", found, err)
	}
	if found, err := service.List(ctx, member, &home, staged.Name, 1, 10); err != nil || found.Total != 0 {
		t.Fatalf("directory search exposed a new draft title for a published dashboard: %+v %v", found, err)
	}
	updated, err := service.Update(ctx, owner, board.ID, DashboardInput{Name: "Legacy update", Body: body, ExpectedVersion: published.Version})
	if err != nil || updated.Version != published.Version+1 {
		t.Fatalf("compatible direct update failed: %+v %v", updated, err)
	}
	if _, err := service.PublishDraft(ctx, owner, board.ID, staged.Version); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("draft overwrote the changed canonical dashboard: %v", err)
	}
	if err := service.DiscardDraft(ctx, member, board.ID, staged.Version); err != nil {
		t.Fatal(err)
	}

	save.BaseVersion = updated.Version
	save.Body.Panels[0].Title = json.RawMessage(`{"en":"Draft title"}`)
	recreated, err := service.SaveDraft(ctx, owner, board.ID, save)
	if err != nil || recreated.Version <= staged.Version {
		t.Fatalf("draft revision was reused after discard: %+v %v", recreated, err)
	}
	if err := service.DiscardDraft(ctx, owner, board.ID, staged.Version); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("stale discard removed newly created draft: %v", err)
	}
	exec(`UPDATE settings SET value = '{"locale":"zh"}' WHERE key='content.language'`)
	if _, err := service.PublishDraft(ctx, owner, board.ID, recreated.Version); err == nil {
		t.Fatal("published a draft missing the required translation")
	}
	if remaining, err := service.Draft(ctx, owner, board.ID); err != nil || remaining == nil || remaining.Version != recreated.Version {
		t.Fatalf("failed publication did not preserve the draft: %+v %v", remaining, err)
	}
	if read, err := service.Get(ctx, member, board.ID); err != nil || read.Version != updated.Version || read.Name != updated.Name {
		t.Fatalf("failed publication changed the published dashboard: %+v %v", read, err)
	}

	t.Run("Agent editing uses the same draft and workspace", func(t *testing.T) {
		run := func(actor *domain.User, workspace string) context.Context {
			return tooling.WithRuntime(ctx, tooling.Runtime{Actor: actor, GroupID: workspace})
		}
		created, err := NewDashboardCreateTool(service).Invoke(run(owner, home), json.RawMessage(`{
			"name":"Agent draft", "panels":[
				{"id":"keep","x":0,"y":0,"w":6,"h":3,"viz":{"kind":"text","text":"Keep this"}},
				{"id":"update","x":6,"y":0,"w":6,"h":3,"viz":{"kind":"text","text":"Old"}}
			]
		}`))
		if err != nil {
			t.Fatal(err)
		}
		made := created.(dashboardToolResult)
		if !made.Draft || made.Artifact == nil || made.Artifact.DashboardID != made.DashboardID {
			t.Fatalf("no draft artifact was returned: %+v", made)
		}
		read := json.RawMessage(fmt.Sprintf(`{"dashboardId":%q}`, made.DashboardID))
		if _, err := NewDashboardReadTool(service).Invoke(run(owner, ""), read); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("an Agent read a draft outside its workspace: %v", err)
		}
		visible, err := NewDashboardReadTool(service).Invoke(run(member, home), read)
		if err != nil || len(visible.(dashboardReadOut).Panels) != 2 {
			t.Fatalf("another member could not read the draft: %+v, %v", visible, err)
		}
		change := json.RawMessage(fmt.Sprintf(`{
			"dashboardId":%q,"expectedVersion":%d,"baseVersion":%d,
			"panels":[{"id":"update","x":6,"y":0,"w":6,"h":3,"viz":{"kind":"text","text":"Agent change"}}]
		}`, made.DashboardID, made.Version, made.BaseVersion))
		if _, err := NewDashboardUpdateTool(service).Invoke(run(owner, ""), change); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("an Agent edited a draft outside its workspace: %v", err)
		}
		if _, err := NewDashboardUpdateTool(service).Invoke(run(member, home), change); err != nil {
			t.Fatal(err)
		}
		if _, err := NewDashboardUpdateTool(service).Invoke(run(member, home), change); !errors.Is(err, httpx.ErrConflict) {
			t.Fatalf("replaying an Agent write replaced the draft: %v", err)
		}
		shared, err := service.Draft(ctx, owner, made.DashboardID)
		if err != nil || len(shared.Body.Panels) != 2 || shared.Body.Panels[0].ID != "keep" ||
			shared.Body.Panels[1].ID != "update" || !strings.Contains(string(shared.Body.Panels[1].Viz), "Agent change") {
			t.Fatalf("Agent patch differed from the shared editor draft: %+v, %v", shared, err)
		}
		// A field patch still goes through the shared draft, validation
		// and the version fence. Failed edits must not advance that fence.
		patch := func(panel string) json.RawMessage {
			return json.RawMessage(fmt.Sprintf(`{"dashboardId":%q,"expectedVersion":%d,"baseVersion":%d,"panelPatches":[%s]}`, made.DashboardID, shared.Version, shared.BaseVersion, panel))
		}
		update := NewDashboardUpdateTool(service)
		for _, invalid := range []string{
			`{"id":"update","x":0}`,
			`{"id":"update","viz":{"kind":"unsupported"}}`,
			`{"id":"unknown","title":"new"}`,
			`{"id":"update","question":{},"title":"bad"}`,
		} {
			if _, err := update.Invoke(run(member, home), patch(invalid)); err == nil {
				t.Errorf("saved invalid patch %s", invalid)
			}
		}
		part := json.RawMessage(fmt.Sprintf(`{"dashboardId":%q,"panelIds":["update"]}`, made.DashboardID))
		if _, err := NewDashboardReadTool(service).Invoke(run(owner, ""), part); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("selected panel escaped scope %v", err)
		}
		if _, err := update.Invoke(run(owner, ""), patch(`{"id":"update","title":"no"}`)); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("patch escaped scope %v", err)
		}
		edit := patch(`{"id":"update","title":"new"}`)
		if _, err := update.Invoke(run(member, home), edit); err != nil {
			t.Fatal(err)
		}
		if _, err := update.Invoke(run(owner, home), edit); !errors.Is(err, httpx.ErrConflict) {
			t.Errorf("stale patch: %v", err)
		}
		readOne, err := NewDashboardReadTool(service).Invoke(run(owner, home), part)
		if err != nil {
			t.Fatal(err)
		}
		latest := readOne.(dashboardReadOut)
		if !latest.Partial || len(latest.Panels) != 1 || string(latest.Panels[0].Title) != `"new"` || string(latest.Panels[0].Viz) != string(shared.Body.Panels[1].Viz) || latest.Version <= shared.Version {
			t.Fatal("targeted edit lost content or did not save", latest)
		}

		if _, err = service.Get(ctx, reader, made.DashboardID); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("an Agent edited the published dashboard: %v", err)
		}
	})

	t.Run("everyone can collaborate without being added to the roster", func(t *testing.T) {
		open := platformdb.NewID()
		exec(`INSERT INTO groups (id, name, everyone, created_by) VALUES ($1, 'Everyone', true, $2)`, open, owner.ID)
		folder, err := service.CreateFolder(ctx, owner, FolderInput{Name: "Reports", GroupID: &open})
		if err != nil {
			t.Fatal(err)
		}
		folders, err := service.Folders(ctx, reader, &open)
		if err != nil || len(folders.Items) != 1 || folders.Items[0].ID != folder.ID {
			t.Fatalf("open workspace folder missing from the directory: %+v, %v", folders, err)
		}
		board, draft, err := service.CreateDraft(ctx, reader, DashboardInput{Name: "New report", GroupID: &open, FolderID: &folder.ID})
		if err != nil || !board.CanEdit || board.FolderID == nil || *board.FolderID != folder.ID {
			t.Fatalf("could not create a draft in an open workspace folder: %+v, %v", board, err)
		}
		listed, err := service.List(ctx, member, &open, "New report", 1, 10)
		if err != nil || len(listed.Items) != 1 || listed.Items[0].ID != board.ID || listed.Items[0].Published {
			t.Fatalf("another account could not find the unpublished draft: %+v, %v", listed, err)
		}
		if item, err := service.Get(ctx, member, board.ID); err != nil || !item.CanEdit {
			t.Fatalf("another account could not open the unpublished dashboard: %+v, %v", item, err)
		}
		shared, err := service.Draft(ctx, member, board.ID)
		if err != nil || shared == nil || shared.Version != draft.Version {
			t.Fatalf("another account could not open the shared draft: %+v, %v", shared, err)
		}
		update := DashboardDraftInput{DashboardInput: DashboardInput{Name: "Revised report", Body: shared.Body},
			ExpectedDraftVersion: shared.Version, BaseVersion: board.Version}
		revision, err := service.SaveDraft(ctx, member, board.ID, update)
		if err != nil {
			t.Fatal(err)
		}
		published, err := service.PublishDraft(ctx, member, board.ID, revision.Version)
		if err != nil || !published.Published || published.Name != update.Name {
			t.Fatalf("another account could not publish the draft: %+v, %v", published, err)
		}
		if moved, err := service.Move(ctx, member, board.ID, nil); err != nil || moved.FolderID != nil {
			t.Fatalf("another account could not move the dashboard: %+v, %v", moved, err)
		}
		if renamed, err := service.RenameFolder(ctx, member, folder.ID, FolderInput{Name: "Published reports"}); err != nil || renamed.Name != "Published reports" {
			t.Fatalf("another account could not rename the folder: %+v, %v", renamed, err)
		}
		if err := service.DeleteFolder(ctx, member, folder.ID); err != nil {
			t.Fatalf("another account could not delete the folder: %v", err)
		}
		var refused *httpx.Error
		if err := service.Delete(ctx, member, board.ID, published.Version); !errors.As(err, &refused) || refused.Status != http.StatusForbidden {
			t.Fatalf("a collaborator could delete a dashboard they did not create: %v", err)
		}
		exec(`UPDATE groups SET everyone = false WHERE id = $1`, open)
		if _, err := service.Get(ctx, member, board.ID); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("an account outside the workspace retained access after closing it: %v", err)
		}
	})
}
