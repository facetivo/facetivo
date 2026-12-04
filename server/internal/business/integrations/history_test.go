package integrations

import (
	"context"
	"errors"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func TestRunHistoryRetainsOutcomesAfterConversationDeletion(t *testing.T) {
	pool, _ := integrationTestPool(t)
	ctx := context.Background()
	users := accounts.NewRepo(pool)
	actor, err := users.Create(ctx, accountsParams("history-owner"))
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepo(pool)
	threads := conversations.New(repo, nil, nil, accounts.NewUserService(users, "", true))
	svc := New(pool, threads, nil, nil)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	provider, conversation := db.NewID(), db.NewID()
	exec(`INSERT INTO providers(id,slug,name,base_url) VALUES($1,'history','History','http://127.0.0.1:1')`, provider)
	exec(`INSERT INTO conversations(id,created_by,provider_id,title,model_id) VALUES($1,$2,$3,'Operator chat','offline')`, conversation, actor.ID, provider)
	makeTurn := func(message string, seq int, triggered bool) string {
		t.Helper()
		id, input := db.NewID(), db.NewID()
		exec(`INSERT INTO messages(id,conversation_id,role,content,seq) VALUES($1,$2,'user',$3,$4)`, input, conversation, message, seq)
		exec(`INSERT INTO conversation_turns(id,conversation_id,user_message_id,client_message_id,actor_id,status,source)
 VALUES($1,$2,$3,$4,$5,'completed',CASE WHEN $6 THEN '{"kind":"wecom"}'::jsonb END)`, id, conversation, input, message, actor.ID, triggered)
		return id
	}
	manual := makeTurn("operator message", 1, false)
	automatic := makeTurn("scheduled message", 2, true)
	runID := db.NewID()
	exec(`INSERT INTO integration_runs (id,created_by,binding_id,binding,event_id,event_key,payload,input,status,turn_id,conversation_id)
 VALUES($1,$2,$3,'{"kind":"webhook","name":"Daily report"}','report-evt','report-evt','{"text":"Original callback content"}','Agent sample input','submitted',$4,$5)`, runID, actor.ID, db.NewID(), automatic, conversation)
	call, reply := db.NewID(), db.NewID()
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT set_config('app.turn_control','1',true)`); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO messages(id,conversation_id,role,turn_id,seq,content) VALUES($1,$2,'tool_call',$3,3,''),($4,$2,'tool_call',$5,4,'')`, call, conversation, manual, reply, automatic); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO tool_calls(id,conversation_id,turn_id,name,status,error_code) VALUES
 ($1,$2,$3,'channel_send','failed','delivery_rejected'),
 ($5,$2,$4,'channel_reply','failed','delivery_unconfirmed')`, call, conversation, manual, automatic, reply); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	expect := func(search, id, delivery string, archived bool) {
		t.Helper()
		list, err := svc.ListRuns(ctx, actor.ID, search, 1, 1)
		if err != nil || len(list.Items) != 1 || list.Total != 1 {
			t.Fatalf("list %q: %+v %v", search, list, err)
		}
		run := list.Items[0]
		if run.ID != id || run.Status != "completed" || run.DeliveryStatus != delivery || run.SourceRemoved != archived || (run.ConversationID == "") != archived {
			t.Fatalf("list %q (archived %t): %+v", search, archived, run)
		}
	}
	expect("OPERATOR", manual, "failed", false)
	expect("REPORT-EVT", runID, "unknown", false)
	privateRun, dryRun := db.NewID(), db.NewID()
	exec(`INSERT INTO integration_runs (id,created_by,binding_id,binding,event_id,event_key,payload,input,status,test)
 VALUES($1,$2,$3,'{"kind":"wecom","name":"Private live message"}','private-event','private-event','{"text":"Private"}','Private','failed',false),
       ($4,$2,$3,'{"kind":"wecom","name":"Sample message"}','sample-event','sample-event','{}','Sample','skipped',true)`,
		privateRun, actor.ID, db.NewID(), dryRun)
	if hidden, err := svc.ListRuns(ctx, actor.ID, "Private live message", 1, 25); err != nil || hidden.Total != 0 {
		t.Fatalf("real WeCom run appeared in history: %+v %v", hidden, err)
	}
	if _, err := svc.GetRun(ctx, actor.ID, privateRun); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("real WeCom run link returned %v", err)
	}
	if _, err := svc.GetRun(ctx, actor.ID, dryRun); err != nil {
		t.Fatalf("sample run could not be opened: %v", err)
	}
	exec(`INSERT INTO integration_delivery_retries(tool_call_id,status,created_at) VALUES($1,'sending',now()-interval '2 minutes')`, call)
	expect("OPERATOR", manual, "unknown", false)
	exec(`UPDATE integration_delivery_retries SET status='sent' WHERE tool_call_id=$1`, call)
	expect("OPERATOR", manual, "sent", false)
	detail, err := svc.GetRun(ctx, actor.ID, manual)
	if err != nil || detail.DeliveryStatus != "sent" || detail.Input != "operator message" || detail.Payload != nil || len(detail.ToolCalls) != 1 {
		t.Fatalf("live Workbench run: %+v %v", detail, err)
	}
	thread, err := repo.GetConversation(ctx, conversation)
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.DeleteConversation(ctx, conversation, thread.Version+1); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("stale delete: %v", err)
	}
	expect("OPERATOR", manual, "sent", false)
	if err = repo.DeleteConversation(ctx, conversation, thread.Version); err != nil {
		t.Fatal(err)
	}
	expect("OPERATOR", manual, "sent", true)
	expect("REPORT-EVT", runID, "unknown", true)
	var storedInput, storedPayload string
	if err := pool.QueryRowContext(ctx, `SELECT input, payload::text FROM integration_runs WHERE id=$1`, runID).Scan(&storedInput, &storedPayload); err != nil || storedInput != "" || storedPayload != "{}" {
		t.Fatalf("archived trigger retained content: input %q, payload %q, error %v", storedInput, storedPayload, err)
	}
	for _, id := range []string{manual, runID} {
		run, err := svc.GetRun(ctx, actor.ID, id)
		if err != nil || !run.SourceRemoved || run.Status != "completed" || run.Input != "" || run.Output != "" || run.Payload != nil || len(run.ToolCalls) != 0 || run.CanRetry {
			t.Fatalf("archive %+v %v", run, err)
		}
		if _, err = svc.GetRun(ctx, db.NewID(), id); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("foreign history: %v", err)
		}
	}
	exec(`INSERT INTO integration_runs(id,created_by,binding_id,binding,event_id,event_key,payload,status,test,created_at)
 SELECT gen_random_uuid(),$1,gen_random_uuid(),jsonb_build_object('name','Archived test '||n,'kind','webhook'),n::text,n::text,'{}','skipped',true,
 now()-(n || ' days')::interval FROM generate_series(1,114) n`, actor.ID)
	page, err := svc.ListRuns(ctx, actor.ID, "Archived test", 4, 30)
	if err != nil || len(page.Items) != 24 || page.Total != 114 || page.Items[23].Name != "Archived test 114" || page.Items[23].DeliveryStatus != "test" {
		t.Fatalf("older runs: %+v %v", page, err)
	}
	page, err = svc.ListRuns(ctx, actor.ID, "Archived test", 5, 30)
	if err != nil || len(page.Items) != 0 || page.Total != 114 {
		t.Fatalf("empty page: %+v %v", page, err)
	}
	expectSearch, err := svc.ListRuns(ctx, actor.ID, "ARCHIVED TEST 114", 1, 30)
	if err != nil || len(expectSearch.Items) != 1 {
		t.Fatalf("search past first hundred rows: %+v %v", expectSearch, err)
	}
}
