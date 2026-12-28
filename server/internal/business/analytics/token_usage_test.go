package analytics

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

func TestTokenUsageAccessAndBounds(t *testing.T) {
	actor := &domain.User{Role: domain.RoleMember}
	req := func(access grants, params string) int {
		r := httptest.NewRequest(http.MethodGet, "/analytics/tokens?"+params, nil)
		w := httptest.NewRecorder()
		NewHandler(New(nil, access)).TokenUsage(w, r.WithContext(httpx.WithActor(r.Context(), actor)))
		return w.Code
	}
	for _, query := range []string{"", "actor=" + uuid.NewString()} {
		if got := req(grants{domain.PermAnalyticsRead: true, domain.PermAnalyticsSessions: true}, query); got != 403 {
			t.Fatalf("aggregate permissions exposed individual usage: %d", got)
		}
	}
	for _, query := range []string{"actor=bad", "from=invalid", "tz=Nowhere", "from=2026-01-01T00:00:00Z&to=2026-05-01T00:00:00Z",
		"sort=other", "dir=other", "q=%00", "q=" + strings.Repeat("x", 129), "actor=" + uuid.NewString() + "&q=user", "path=dataset"} {
		if got := req(grants{domain.PermAnalyticsPeople: true}, query); got != 422 {
			t.Fatalf("invalid query %q: %d", query, got)
		}
	}
}

// Use a fresh schema so the pruning assertion can never trim unrelated data.
func usageDatabase(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("ANALYTICS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set ANALYTICS_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	root, err := platformdb.Open(t.Context(), dsn, 1)
	if err != nil {
		t.Fatal(err)
	}
	schema := "usage_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = root.ExecContext(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		root.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer root.Close()
		if _, err := root.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	if err = platformdb.Migrate(t.Context(), u.String()); err != nil {
		t.Fatal(err)
	}
	db, err := platformdb.Open(t.Context(), u.String(), 3)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestTokenUsageReports(t *testing.T) {
	db := usageDatabase(t)
	ctx := t.Context()
	repo := NewRepo(db)
	s := New(repo, grants{domain.PermAnalyticsPeople: true})
	user := &domain.User{ID: uuid.NewString(), Role: domain.RoleMember}
	a, b, id, provider, turn, question := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	from := time.Date(2025, 3, 9, 5, 0, 0, 0, time.UTC)
	next := from.Add(23 * time.Hour) // Start of the next calendar day after the DST change.
	win := Window{From: from, To: next.Add(time.Hour), Zone: "America/New_York", Limit: 1}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	write := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	write(`SELECT set_config('app.turn_control','1',true)`)
	write(`INSERT INTO users(id,username,name,role_key,status) VALUES
		($1,'delta','运营一组','member','active'),($2,'bravo','运营二组','member','suspended'),($3,'viewer','Viewer','member','active')`, a, b, user.ID)
	write(`INSERT INTO providers(id,slug,name,base_url) VALUES ($1,'demo','demo','http://127.0.0.1:1')`, provider)
	write(`INSERT INTO conversations(id,provider_id,model_id,created_by,title) VALUES ($1,$2,'new-model',$3,'Private conversation')`, id, provider, a)
	write(`INSERT INTO messages(id,conversation_id,role,seq,content,status,prompt_tokens,created_at)
		VALUES($1,$2,'user',1,'Private question','complete',700,$3)`, question, id, from)
	write(`INSERT INTO conversation_turns(id,conversation_id,user_message_id,client_message_id,actor_id,status)
		VALUES($1,$2,$3,'first',$4,'completed')`, turn, id, question, b)
	write(`INSERT INTO messages(id,conversation_id,turn_id,role,seq,content,status,model_id,created_at)
		VALUES(gen_random_uuid(),$1,$2,'assistant',2,'','streaming','chat',$3)`, id, turn, from)
	write(`UPDATE messages SET status='complete',prompt_tokens=80,completion_tokens=45,cached_tokens=22 WHERE seq=2`)
	write(`UPDATE messages SET status='complete' WHERE seq=2`)
	write(`INSERT INTO messages(id,conversation_id,role,seq,content,status,model_id,created_at,prompt_tokens,completion_tokens,cached_tokens,cache_write_tokens,replaces_through)
		VALUES
		(gen_random_uuid(),$1,'assistant',3,'Private reply','complete','chat',$2,200,30,125,40,0),
		(gen_random_uuid(),$1,'reasoning',4,'Private thought','partial','chat',$2,10,1,0,0,0),
		(gen_random_uuid(),$1,'user',5,'Private summary','complete','small',$3,12,2,0,0,3),
		(gen_random_uuid(),$1,'assistant',6,'missing usage','complete','chat',$2,0,0,0,0,0),
		(gen_random_uuid(),$1,'assistant',7,'past end','complete','chat',$4,999,1,0,0,0),
		(gen_random_uuid(),$1,'assistant',8,'before start','complete','chat',$5,999,1,0,0,0),
		(gen_random_uuid(),$1,'assistant',9,'not finished','streaming','chat',$2,400,0,0,0,0)`, id, from, next, win.To, from.Add(-time.Second))
	write(`INSERT INTO model_token_usage(id,actor_id,occurred_at,model_id,kind,prompt_tokens,completion_tokens,cached_tokens,cache_write_tokens)
		VALUES(gen_random_uuid(),$1,$2,'small','title',5,1,0,0)`, a, next)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	load := func(scope Window, q, sort string) TokenReport {
		t.Helper()
		report, err := s.TokenUsage(ctx, user, scope, q, sort, "")
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	report := load(win, "", "")
	want := TokenCounts{Requests: 5, TotalTokens: 386, PromptTokens: 307, CompletionTokens: 79, CachedTokens: 147, CacheWriteTokens: 40, SummaryTokens: 14, TitleTokens: 6}
	if report.Totals != want || report.Total != 2 || len(report.Items) != 1 || report.Items[0].Account.ActorID != a || report.Items[0].TotalTokens != 261 || report.Actor != nil {
		t.Fatalf("incorrect totals or pagination %+v", report)
	}
	if len(report.Days) != 2 || report.Days[0].Date != "2025-03-09" || report.Days[0].TotalTokens != 366 || report.Days[1].Date != "2025-03-10" || report.Days[1].TotalTokens != 20 {
		t.Fatalf("wrong day boundary %+v", report.Days)
	}
	raw, _ := json.Marshal(report)
	for _, s := range []string{"Private", id, turn, question, provider, b, "new-model"} {
		if strings.Contains(string(raw), s) {
			t.Fatalf("unexpected disclosure of %q in %s", s, raw)
		}
	}
	win.Offset = 1
	second := load(win, "", "total")
	if second.Items[0].Account.ActorID != b || second.Totals != want || second.Items[0].Requests != 1 {
		t.Fatalf("turn actor or page %+v", second)
	}
	win.Offset = 45
	if empty := load(win, "", ""); empty.Total != 2 || len(empty.Items) != 0 || empty.Totals != want {
		t.Fatalf("stale page %+v", empty)
	}
	win.Offset = 0
	if asc, err := s.TokenUsage(ctx, user, win, "", "total", "asc"); err != nil || asc.Items[0].Account.ActorID != b || asc.Totals != want {
		t.Fatalf("ascending %+v: %v", asc, err)
	}
	if byOutput := load(win, "", "output"); byOutput.Items[0].Account.ActorID != b {
		t.Fatalf("order %+v", byOutput)
	}
	for _, q := range []string{" BrA ", "二组"} {
		matched := load(win, q, "requests")
		if matched.Total != 1 || matched.Items[0].Account.Username != "bravo" || matched.Totals.TotalTokens != 125 || len(matched.Days) != 1 {
			t.Fatalf("search %+v", matched)
		}
	}
	empty := load(win, "%", "")
	if empty.Total != 0 || empty.Totals != (TokenCounts{}) || empty.Items == nil || empty.Days == nil {
		t.Fatalf("empty search %+v", empty)
	}
	win.Actor = a
	win.Limit = 15
	detail := load(win, "", "input")
	if detail.Actor.Username != "delta" || detail.Total != 2 || detail.Totals != report.Items[0].TokenCounts || detail.Items[0].Account != nil || detail.Items[0].ModelID != "chat" || detail.Items[0].TotalTokens != 241 || detail.Items[1].ModelID != "small" || detail.Items[1].TotalTokens != 20 {
		t.Fatalf("model breakdown %+v", detail)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM conversations WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if after := load(win, "", ""); after.Totals != detail.Totals {
		t.Fatalf("deleted chat erased usage: %+v", after)
	}
	if n, err := repo.PruneTokenUsage(ctx, next); err != nil || n != 4 {
		t.Fatalf("prune %d: %v", n, err)
	}
	if remaining := load(win, "", ""); remaining.Totals.TotalTokens != 20 {
		t.Fatalf("retention %+v", remaining)
	}
	win.Actor = user.ID
	if idle := load(win, "", ""); idle.Actor.Username != "viewer" || idle.Total != 0 {
		t.Fatalf("unused account %+v", idle)
	}
	// Each counter fits a message column. A model total, the period total
	// and even the sum within the summary filter can all exceed int32.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO model_token_usage(id,actor_id,occurred_at,model_id,kind,prompt_tokens,completion_tokens,cached_tokens,cache_write_tokens)
		SELECT gen_random_uuid(),$1,$2,'large','summary',1600000000,600000000,1200000000,0
		FROM generate_series(1,2)`, user.ID, next); err != nil {
		t.Fatal(err)
	}
	large := load(win, "", "cached")
	big := TokenCounts{Requests: 2, PromptTokens: 3_200_000_000, CompletionTokens: 1_200_000_000,
		TotalTokens: 4_400_000_000, SummaryTokens: 4_400_000_000, CachedTokens: 2_400_000_000}
	if large.Totals != big || len(large.Items) != 1 || large.Items[0].TokenCounts != big || len(large.Days) != 1 || large.Days[0].TokenCounts != big {
		t.Fatalf("large totals %+v", large)
	}
	win.Actor = uuid.NewString()
	if _, err := s.TokenUsage(ctx, user, win, "", "", ""); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
}
