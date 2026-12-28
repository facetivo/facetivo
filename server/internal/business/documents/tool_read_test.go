package documents

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestReadDocumentCharactersAndSearch(t *testing.T) {
	body := "标题🌍<b>98</b>\r\n你好🌍结束"
	read := func(raw string) map[string]any {
		t.Helper()
		var in documentReadIn
		if err := json.Unmarshal([]byte(raw), &in); err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		if err := in.excerpt(out, body, true); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := read(`{}`); out["body"] != body || out["length"] != len([]rune(body)) {
		t.Fatal(out)
	}
	if out := read(`{"overview":true}`); out["body"] != nil {
		t.Fatal(out)
	}
	if out := read(`{"offset":2,"limit":4}`); out["body"] != "🌍<b>" || out["nextOffset"] != 6 || out["partial"] != true {
		t.Fatal(out)
	}
	if out := read(`{"offset":12,"limit":4}`); out["body"] != "\r\n你好" {
		t.Fatal(out)
	}
	first := read(`{"search":"🌍","limit":5}`)
	if first["matchOffset"] != 2 || first["matches"] != 2 || first["body"] != "标题🌍<b" || first["nextOffset"] != 3 {
		t.Fatal(first)
	}
	last := read(`{"search":"🌍","limit":5,"offset":3}`)
	if last["matchOffset"] != 16 || last["body"] != "你好🌍结束" || last["nextOffset"] != nil {
		t.Fatal(last)
	}
	if out := read(`{"search":"nothing"}`); out["found"] != false || out["matches"] != 0 || out["body"] != nil {
		t.Fatal(out)
	}
	if out := read(`{"offset":19}`); out["body"] != "" || out["nextOffset"] != nil {
		t.Fatal(out)
	}
	for _, raw := range []string{`{"offset":-1}`, `{"offset":20}`, `{"limit":0}`, `{"limit":8193}`, `{"search":""}`, `{"search":"world","limit":4}`, `{"overview":true,"offset":0}`, `{"full":true,"search":"hello"}`, `{"full":true,"overview":true}`} {
		var in documentReadIn
		if json.Unmarshal([]byte(raw), &in) != nil || in.excerpt(map[string]any{}, body, true) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestDocumentDefaultsKeepExplicitFullReadsAndMCP(t *testing.T) {
	body := strings.Repeat("🌍<b>1</b>", 1100)
	for _, c := range []struct{ native, full, partial bool }{{false, false, false}, {true, true, false}, {true, false, true}} {
		out := map[string]any{}
		in := documentReadIn{Full: c.full}
		if err := in.excerpt(out, body, c.native); err != nil {
			t.Fatal(err)
		}
		if c.partial {
			if out["partial"] != true || out["nextOffset"] != 1200 || out["body"] != string([]rune(body)[:1200]) {
				t.Error("not paged")
			}
		} else if out["body"] != body {
			t.Error("lost full body")
		}
	}
}

func TestDocumentRevisionIsBoundToDocumentAndDraftGeneration(t *testing.T) {
	w := WorkingCopy{Version: 3, Seq: 1, UpdatedAt: time.Now()}
	key := documentRevision("first", &w)
	if key == documentRevision("second", &w) {
		t.Error("different documents")
	}
	w.UpdatedAt = w.UpdatedAt.Add(time.Microsecond)
	if key == documentRevision("first", &w) {
		t.Error("discard and recreate")
	}
	w.UpdatedAt = w.UpdatedAt.Add(-time.Microsecond)
	w.Version++
	if key == documentRevision("first", &w) {
		t.Error("publication")
	}
}

func TestDocumentToolEditsUseTheRevisionThatWasRead(t *testing.T) {
	dsn := os.Getenv("DOCUMENTS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set DOCUMENTS_TEST_DATABASE_URL to a test database")
	}
	ctx := t.Context()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := platformdb.Open(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	owner := &domain.User{ID: platformdb.NewID(), Role: domain.RoleOwner}
	if _, err = pool.ExecContext(ctx, `INSERT INTO users (id,username,name,role_key,status) VALUES ($1,$2,'Owner','owner','active')`, owner.ID, "copy-"+owner.ID[:8]); err != nil {
		t.Fatal(err)
	}
	service := New(NewRepo(pool), nil, groups.New(groups.NewRepo(pool), nil, nil))
	native := tooling.WithRuntime(ctx, tooling.Runtime{Actor: owner, ToolCallID: "call"})
	call := func(tool tooling.Tool, args map[string]any, want error) map[string]any {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		v, err := tool.Invoke(native, raw)
		if want != nil {
			if !errors.Is(err, want) {
				t.Fatalf("%s got %v, want %v", tool.Name(), err, want)
			}
			return nil
		}
		if err != nil {
			t.Fatal(tool.Name(), err)
		}
		return v.(map[string]any)
	}
	write, read, edit, insert := NewDocumentWriteTool(service), NewDocumentReadTool(service), NewDocumentEditTool(service), NewDocumentInsertTool(service)
	body := "甲\r\n" + strings.Repeat("keep ", 1000) + "<span>旧</span>🌍"
	first := call(write, map[string]any{"body": body, "title": "Weekly report", "format": "html"}, nil)
	slug, rev := first["slug"], first["revision"]
	if first["length"] != len([]rune(body)) || first["body"] != nil || first["state"] != "draft" {
		t.Fatal("save receipt should confirm the full draft without echoing it")
	}
	found := call(read, map[string]any{"slug": slug, "search": "旧", "limit": 8}, nil)
	if rev == nil || found["revision"] != rev || found["partial"] != true || !strings.Contains(found["body"].(string), "旧") {
		t.Fatal(found)
	}
	second := call(edit, map[string]any{"slug": slug, "expectedRevision": rev, "find": "旧", "replace": "新", "title": "本周报告"}, nil)
	if second["revision"] == rev || second["replaced"] != 1 {
		t.Fatal(second)
	}
	for _, pair := range []struct {
		tool tooling.Tool
		args string
	}{
		{read, `{"offset":0}`}, {write, `{"body":"stale"}`}, {insert, `{"text":"stale"}`}, {edit, `{"find":"甲","replace":"乙"}`},
	} {
		var args map[string]any
		if err := json.Unmarshal([]byte(pair.args), &args); err != nil {
			t.Fatal(err)
		}
		args["slug"], args["expectedRevision"] = slug, rev
		call(pair.tool, args, httpx.ErrConflict)
	}
	for _, args := range []map[string]any{{"slug": slug, "find": "甲", "replace": "乙"}, {"slug": slug, "find": "甲", "expectedRevision": second["revision"]}, {"slug": slug, "find": "keep", "replace": "go", "expectedRevision": second["revision"]}} {
		raw, _ := json.Marshal(args)
		if _, err := edit.Invoke(native, raw); err == nil {
			t.Fatal("unguarded, incomplete or ambiguous edit", args)
		}
	}
	last := call(insert, map[string]any{"slug": slug, "expectedRevision": second["revision"], "after": "</span>", "text": "123"}, nil)
	renamed := call(edit, map[string]any{"slug": slug, "expectedRevision": last["revision"], "title": "终稿"}, nil)
	if renamed["replaced"] != 0 {
		t.Error(renamed)
	}
	full := call(read, map[string]any{"slug": slug, "full": true}, nil)
	if full["body"] != strings.Replace(body, "旧</span>", "新</span>123", 1) || full["title"] != "终稿" || full["state"] != "draft" {
		t.Fatal("unrelated content changed")
	}
	mcp := tooling.WithRuntime(ctx, tooling.Runtime{Actor: owner})
	raw, _ := json.Marshal(map[string]any{"slug": slug, "find": "123", "replace": "", "expectedRevision": rev})
	if _, err := edit.Invoke(mcp, raw); !errors.Is(err, httpx.ErrConflict) {
		t.Fatal("MCP ignored an explicit revision", err)
	}
	raw, _ = json.Marshal(map[string]any{"slug": slug, "find": "123", "replace": ""})
	if _, err := edit.Invoke(mcp, raw); err != nil {
		t.Fatal(err)
	}
}
