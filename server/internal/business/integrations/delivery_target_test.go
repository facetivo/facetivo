package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func TestRetryUsesOriginalDestinationAndDefiniteReceipt(t *testing.T) {
	ctx := context.Background()
	pool, _ := integrationTestPool(t)
	repo := accounts.NewRepo(pool)
	owner, err := repo.Create(ctx, accountsParams("receipt"))
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	provider, chat, turn, msg := db.NewID(), db.NewID(), db.NewID(), db.NewID()
	exec(`INSERT INTO providers(id,slug,name,base_url) VALUES($1,'receipt','Local test','http://127.0.0.1:1')`, provider)
	exec(`INSERT INTO conversations(id,created_by,provider_id,title,model_id) VALUES($1,$2,$3,'History','test')`, chat, owner.ID, provider)
	exec(`INSERT INTO messages(id,conversation_id,role,content,seq) VALUES($1,$2,'user','notify',1)`, msg, chat)
	exec(`INSERT INTO conversation_turns(id,conversation_id,user_message_id,client_message_id,actor_id,status) VALUES($1,$2,$3,'turn',$4,'completed')`, turn, chat, msg, owner.ID)
	threads := conversations.New(store.NewRepo(pool), nil, nil, accounts.NewUserService(repo, "", true))
	connRepo := connectors.NewRepo(pool)
	route := domain.Connector{ID: db.NewID(), OwnerID: owner.ID, Category: "im", Kind: "custom_webhook", Name: "Endpoint", Enabled: true, IM: &domain.IMConnector{SecretHint: "configured", AllowedChats: []string{}}}
	if err := connRepo.SaveConnector(ctx, route, []byte("first destination"), true); err != nil {
		t.Fatal(err)
	}
	svc := New(pool, threads, func(ctx context.Context, actor, id string) (*domain.Connector, error) {
		return connRepo.Connector(ctx, id, actor)
	}, nil)
	original, err := svc.SaveBinding(ctx, owner.ID, "", Binding{Kind: "send", OwnerType: "conversation", OwnerID: chat, Name: "Alerts", ConnectionID: route.ID, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	bindings, err := svc.OutboundBindings(ctx, owner.ID, "", chat)
	if err != nil || len(bindings) != 1 || bindings[0].ToolChannelID() == original.ID {
		t.Fatalf("HTTP channel not frozen: %+v %v", bindings, err)
	}
	ch := bindings[0].ToolChannelID()
	seq := 1
	add := func(channel, code string) string {
		seq++
		id := db.NewID()
		args, _ := json.Marshal(map[string]string{"channelId": channel, "content": "original message"})
		tx, err := pool.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `SELECT set_config('app.turn_control','1',true)`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO messages(id,conversation_id,role,turn_id,seq,content) VALUES($1,$2,'tool_call',$3,$4,'')`, id, chat, turn, seq); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO tool_calls(id,turn_id,conversation_id,name,arguments,status,error_code) VALUES($1,$2,$3,'channel_send',$4,'failed',$5)`, id, turn, chat, string(args), code); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return id
	}
	rejected := add(ch, domain.ToolErrorDeliveryRejected)
	unconfirmed := add(ch, domain.ToolErrorDeliveryUnconfirmed)
	legacy := add(original.ID, "tool_error")
	sends := 0
	svc.WithDeliverySender(func(_ context.Context, actor, conversation string, _ *domain.TurnSource, args json.RawMessage) error {
		sends++
		var in map[string]string
		if err := json.Unmarshal(args, &in); err != nil || in["channelId"] != ch || in["content"] != "original message" {
			t.Fatalf("retry changed the message: %s", args)
		}
		return nil
	})
	check := func(ids ...string) {
		t.Helper()
		run, err := svc.GetRun(ctx, owner.ID, turn)
		if err != nil || !slices.Equal(run.RetryableDeliveryIDs, ids) {
			t.Fatalf("retryable=%v want=%v err=%v", run.RetryableDeliveryIDs, ids, err)
		}
	}
	deny := func(id string) {
		t.Helper()
		_, err := svc.RetryDelivery(ctx, owner.ID, turn, id)
		var api *httpx.Error
		if !errors.As(err, &api) || api.Code != "delivery_not_retryable" {
			t.Fatalf("unexpected retry result for %s: %v", id, err)
		}
	}
	check(rejected)
	deny(unconfirmed)
	deny(legacy)
	route.Name = "Renamed"
	if err := connRepo.SaveConnector(ctx, route, nil, false); err != nil {
		t.Fatal(err)
	}
	check(rejected)
	for i := 0; i < 2; i++ {
		retry, err := svc.RetryDelivery(ctx, owner.ID, turn, rejected)
		if err != nil || retry.Status != "sent" || sends != 1 {
			t.Fatalf("duplicate retry: %+v sends=%d err=%v", retry, sends, err)
		}
	}
	rejected = add(ch, domain.ToolErrorDeliveryRejected)
	check(rejected)
	if err := connRepo.SaveConnector(ctx, route, []byte("replacement destination"), false); err != nil {
		t.Fatal(err)
	}
	check()
	deny(rejected)
	if sends != 1 {
		t.Fatalf("replayed to a different destination (%d sends)", sends)
	}
	if err := connRepo.DeleteConnector(ctx, route.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.binding(ctx, pool, owner.ID, original.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("deleted connector left a send declaration: %v", err)
	}
	check()
}
