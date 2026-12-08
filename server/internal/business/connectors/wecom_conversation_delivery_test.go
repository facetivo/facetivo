package connectors

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/gorilla/websocket"
)

func TestWeComPublishesOneFinalReplyThroughItsConversationRoute(t *testing.T) {
	pool := connectorTestPool(t, 4)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	actor, err := accounts.NewRepo(pool).Create(ctx, accounts.CreateParams{
		Username: "conversation-reply", Name: "WeCom reply actor", Role: domain.RoleMember, Status: domain.StatusActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	key, err := secret.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := secret.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(ctx, NewRepo(pool), cipher)
	group, provider, agent, conversation, binding := db.NewID(), db.NewID(), db.NewID(), db.NewID(), db.NewID()
	turn, emptyTurn, inlineTurn, userMessage := db.NewID(), db.NewID(), db.NewID(), db.NewID()
	const (
		bot     = "conversation-publisher"
		chat    = "observed-origin"
		content = "结果已更新，库存还有 23 件。"
	)
	connector := domain.Connector{ID: db.NewID(), GroupID: group, Category: "im", Kind: "wecom", Name: "WeCom replies", Enabled: true,
		IM: &domain.IMConnector{BotID: bot}}
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO groups(id,name,everyone) VALUES($1,'Open space',true)`, group)
	exec(`INSERT INTO providers(id,slug,name,base_url) VALUES($1,'replies','Reply provider','http://127.0.0.1:1')`, provider)
	exec(`INSERT INTO agents(id,owner_id,group_id,provider_id,name,name_key,model_id)
 VALUES($1,$2,$3,$4,'{"en":"Replies"}','replies','model')`, agent, actor.ID, group, provider)
	exec(`INSERT INTO conversations(id,title,provider_id,model_id,created_by,agent_id,group_id,channel_private)
 VALUES($1,'Origin',$2,'model',$3,$4,$5,true)`, conversation, provider, actor.ID, agent, group)
	if err := svc.store.SaveConnector(ctx, connector, []byte("fixture credentials"), true); err != nil {
		t.Fatal(err)
	}
	readConnector := func() *domain.Connector {
		t.Helper()
		current, err := svc.store.Connector(workspace.WithGroup(ctx, group), connector.ID, actor.ID)
		if err != nil {
			t.Fatal(err)
		}
		return current
	}
	current := readConnector()
	if err := svc.store.RememberDestination(ctx, connector.ID, current.UpdatedAt, "group", chat); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO integration_bindings(id,created_by,owner_type,owner_id,kind,name,enabled,connection_id,config,group_id)
 VALUES($1,$2,'agent',$3,'wecom','WeCom replies',true,$4,'{"outboundEnabled":true}',$5)`, binding, actor.ID, agent, connector.ID, group)
	exec(`INSERT INTO messages(id,conversation_id,role,content,seq) VALUES($1,$2,'user','Check inventory',1)`, userMessage, conversation)
	exec(`INSERT INTO conversation_turns(id,conversation_id,user_message_id,client_message_id,actor_id,status,step_index,publish_reply)
 VALUES($1,$4,$5,'will-publish',$6,'completed',2,true),($2,$4,$5,'empty',$6,'completed',1,true),
       ($3,$4,$5,'inline-reply',$6,'completed',0,false)`, turn, emptyTurn, inlineTurn, conversation, userMessage, actor.ID)
	if err := svc.AuthorizeConversationReply(ctx, conversation); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("conversation without a route acquired delivery authority: %v", err)
	}
	exec(`INSERT INTO conversation_channel_routes(conversation_id,binding_id,actor_id,agent_id,connector_id,group_id,account_key,peer_type,peer_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,'group',$8)`, conversation, binding, actor.ID, agent, connector.ID, group, bot, chat)
	if err := svc.AuthorizeConversationReply(ctx, conversation); err != nil {
		t.Fatalf("legacy reply config in an everyone workspace: %v", err)
	}
	// The route format also accepts conversations for other connector kinds.
	otherConnector, otherConversation, otherTurn, otherMessage := db.NewID(), db.NewID(), db.NewID(), db.NewID()
	if err := svc.store.SaveConnector(ctx, domain.Connector{
		ID: otherConnector, GroupID: group, Category: "im", Kind: "custom_webhook", Name: "Other channel", Enabled: true,
		IM: &domain.IMConnector{SecretHint: "configured"},
	}, []byte("fixture webhook credential"), true); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO conversations(id,title,provider_id,model_id,created_by,agent_id,group_id,channel_private)
 VALUES($1,'Other channel',$2,'model',$3,$4,$5,true)`, otherConversation, provider, actor.ID, agent, group)
	exec(`INSERT INTO messages(id,conversation_id,role,content,seq) VALUES($1,$2,'user','Other channel input',1)`, otherMessage, otherConversation)
	exec(`INSERT INTO conversation_turns(id,conversation_id,user_message_id,client_message_id,actor_id,status,publish_reply)
 VALUES($1,$2,$3,'another-channel',$4,'completed',true)`, otherTurn, otherConversation, otherMessage, actor.ID)
	exec(`INSERT INTO conversation_channel_routes(conversation_id,binding_id,actor_id,agent_id,connector_id,group_id,account_key,peer_type,peer_id)
 VALUES($1,$2,$3,$4,$5,$6,'other-account','other-peer-type','other-peer')`, otherConversation, binding, actor.ID, agent, otherConnector, group)
	if err := svc.AuthorizeConversationReply(ctx, otherConversation); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("a route for another connector kind acquired WeCom delivery authority: %v", err)
	}
	finalReply := func(_ context.Context, id string, step int) (string, error) {
		switch {
		case id == turn && step == 2:
			return content, nil
		case id == emptyTurn && step == 1:
			return "", nil
		default:
			return "", errors.New("non-publishing turn or wrong final step")
		}
	}
	// Both workers are allowed to read the answer. Only one can persist it for delivery.
	results := make(chan error, 2)
	go func() { results <- svc.queueConversationReplies(ctx, finalReply) }()
	go func() { results <- svc.queueConversationReplies(ctx, finalReply) }()
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := pool.QueryRowContext(ctx, `SELECT count(*) FROM connector_socket_deliveries`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("publishing workers queued %d deliveries: %v", count, err)
	}
	var queued bool
	var sealed []byte
	if err := pool.QueryRowContext(ctx, `SELECT t.reply_queued_at IS NOT NULL,d.sealed_content FROM conversation_turns t
 JOIN connector_socket_deliveries d ON d.turn_id=t.id WHERE t.id=$1`, turn).Scan(&queued, &sealed); err != nil ||
		!queued || len(sealed) == 0 || bytes.Contains(sealed, []byte(content)) {
		t.Fatalf("queued turn and encrypted outbox entry were not persisted together: %v", err)
	}
	exec(`UPDATE connectors SET updated_at=updated_at+interval '1 second' WHERE id=$1`, connector.ID)
	if _, err := svc.store.claimSocketDelivery(ctx, *current); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("old socket revision claimed the reply: %v", err)
	}
	current = readConnector()
	delivery, err := svc.store.claimSocketDelivery(ctx, *current)
	if err != nil || delivery.turnID != turn || delivery.chatID != chat || delivery.chatType != "group" {
		t.Fatalf("wrong queued reply: %q/%q, %v", delivery.chatType, delivery.chatID, err)
	}
	closedSocket, closeSocket := context.WithCancel(ctx)
	closeSocket()
	state := svc.sendClaimedSocketDelivery(closedSocket, *current, nil, delivery)
	if state != "pending" {
		t.Fatalf("pre-write disconnect did not restore the send: %q", state)
	}
	if err := svc.store.settleSocketDelivery(ctx, delivery, state); err != nil {
		t.Fatal(err)
	}
	delivery, err = svc.store.claimSocketDelivery(ctx, *current)
	if err != nil {
		t.Fatal(err)
	}
	assertRejected := func() {
		t.Helper()
		if state := svc.sendClaimedSocketDelivery(ctx, *current, nil, delivery); state != "rejected" {
			t.Fatalf("revoked reply was not rejected: %s", state)
		}
	}
	exec(`UPDATE integration_bindings SET config='{"replyMode":"off","outboundEnabled":true}' WHERE id=$1`, binding)
	assertRejected()
	exec(`UPDATE integration_bindings SET config='{"replyMode":"assistant"}' WHERE id=$1`, binding)
	exec(`UPDATE groups SET everyone=false WHERE id=$1`, group)
	assertRejected()
	exec(`UPDATE groups SET everyone=true WHERE id=$1`, group)
	exec(`UPDATE conversation_turns SET publish_reply=false WHERE id=$1`, turn)
	assertRejected()
	exec(`UPDATE conversation_turns SET publish_reply=true WHERE id=$1`, turn)

	frames := make(chan wecomFrame, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		var frame wecomFrame
		if err := conn.ReadJSON(&frame); err != nil {
			t.Error(err)
			return
		}
		frames <- frame
		if err := conn.WriteJSON(wecomFrame{Headers: frame.Headers, ErrCode: new(int)}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	socket := &wecomSocket{conn: conn, pending: make(map[string]chan error)}
	go func() {
		var ack wecomFrame
		if err := conn.ReadJSON(&ack); err == nil {
			socket.ack(ack)
		}
	}()
	if state := svc.sendClaimedSocketDelivery(ctx, *current, socket, delivery); state != "sent" {
		t.Fatalf("valid conversation reply was not acknowledged: %s", state)
	}
	frame := <-frames
	body := frame.Body.(map[string]any)
	if frame.Cmd != "aibot_send_msg" || frame.Headers.ReqID != turn || body["chatid"] != chat || body["chat_type"] != float64(2) ||
		body["markdown"].(map[string]any)["content"] != content {
		t.Fatalf("wrong WeCom reply payload: %+v", frame)
	}
	if err := svc.store.settleSocketDelivery(ctx, delivery, "sent"); err != nil {
		t.Fatal(err)
	}
	if err := svc.queueConversationReplies(ctx, finalReply); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.store.claimSocketDelivery(ctx, *current); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("queued reply was published a second time: %v", err)
	}
	exec(`INSERT INTO connector_socket_deliveries(id,turn_id,connector_id,actor_id,binding_id,chat_type,chat_id,status,sealed_content,expires_at)
 VALUES($1,$1,$3,$4,$5,'group',$6,'pending',$7,now()-interval '10 seconds'),
       ($2,$2,$3,$4,$5,'group',$6,'sending',NULL,now()-interval '10 seconds')`, emptyTurn, inlineTurn, connector.ID, actor.ID, binding, chat, sealed)
	if err := svc.store.expireConversationDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []struct{ id, state string }{{emptyTurn, "rejected"}, {inlineTurn, "unknown"}} {
		if err := pool.QueryRowContext(ctx, `SELECT status FROM connector_socket_deliveries WHERE turn_id=$1`, expected.id).Scan(&state); err != nil || state != expected.state {
			t.Fatalf("expired delivery state %q, want %q: %v", state, expected.state, err)
		}
	}
}
