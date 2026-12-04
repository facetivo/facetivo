package connectors

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/gorilla/websocket"
)

func TestProactiveSocketDeliveryRelaysAcrossInstances(t *testing.T) {
	t.Run("personal", func(t *testing.T) { testProactiveSocketDelivery(t, false) })
	t.Run("team", func(t *testing.T) { testProactiveSocketDelivery(t, true) })
}

func testProactiveSocketDelivery(t *testing.T, team bool) {
	dsn := os.Getenv("CONNECTOR_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set CONNECTOR_TEST_DATABASE_URL to run connector integration tests")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || !strings.Contains(parsed.Path, "_test_") {
		t.Fatal("Connector integration tests require an isolated test database")
	}
	ctx := context.Background()
	root, err := db.Open(ctx, dsn, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := "socket_delivery_test_" + strings.ReplaceAll(db.NewID(), "-", "")
	if _, err := root.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	defer root.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`)
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	if err := db.Migrate(ctx, parsed.String()); err != nil {
		t.Fatal(err)
	}
	producerPool, err := db.Open(ctx, parsed.String(), 4)
	if err != nil {
		t.Fatal(err)
	}
	defer producerPool.Close()
	workerPool, err := db.Open(ctx, parsed.String(), 4)
	if err != nil {
		t.Fatal(err)
	}
	defer workerPool.Close()
	owner, err := accounts.NewRepo(producerPool).Create(ctx, accounts.CreateParams{
		Username: "socket-relay-owner", Name: "Relay owner", Role: domain.RoleOwner, Status: domain.StatusActive,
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
	producer := New(ctx, NewRepo(producerPool), cipher)
	worker := New(ctx, NewRepo(workerPool), cipher)
	connector := domain.Connector{
		ID: db.NewID(), OwnerID: owner.ID, Category: "im", Kind: "wecom", Name: "Operations", Enabled: true,
		IM: &domain.IMConnector{BotID: "relay-test-bot", AllowedChats: []string{"allowed-room"}},
	}
	agentID, sender := db.NewID(), owner.ID
	if team {
		connector.OwnerID, connector.GroupID = "", db.NewID()
		ctx = workspace.WithGroup(ctx, connector.GroupID)
		member, err := accounts.NewRepo(producerPool).Create(ctx, accounts.CreateParams{
			Username: "socket-member", Name: "Member", Role: domain.RoleMember, Status: domain.StatusActive,
		})
		if err != nil {
			t.Fatal(err)
		}
		sender = member.ID
		if _, err := producerPool.ExecContext(ctx, `INSERT INTO groups(id,name) VALUES($1,'Relay group')`, connector.GroupID); err != nil {
			t.Fatal(err)
		}
		if _, err := producerPool.ExecContext(ctx, `INSERT INTO group_members(group_id,user_id) VALUES ($1,$2),($1,$3)`, connector.GroupID, owner.ID, member.ID); err != nil {
			t.Fatal(err)
		}
		providerID := db.NewID()
		if _, err := producerPool.ExecContext(ctx, `INSERT INTO providers(id,slug,name,base_url) VALUES($1,'relay','Test provider','http://127.0.0.1:1')`, providerID); err != nil {
			t.Fatal(err)
		}
		if _, err := producerPool.ExecContext(ctx, `INSERT INTO agents(id,owner_id,group_id,provider_id,name,name_key,model_id)
 VALUES($1,$2,$3,$4,'{"en":"Dispatch"}','Dispatch','test')`, agentID, owner.ID, connector.GroupID, providerID); err != nil {
			t.Fatal(err)
		}
	}
	if err := producer.store.SaveConnector(ctx, connector, []byte("fixture credentials"), true); err != nil {
		t.Fatal(err)
	}
	current, err := worker.store.Connector(ctx, connector.ID, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.AuthorizeInbound(ctx, Inbound{ConnectorID: current.ID, OwnerID: current.OwnerID, GroupID: current.GroupID, ChatType: "single", revision: current.UpdatedAt}); err == nil {
		t.Fatal("accepted empty direct sender and chat IDs")
	}
	if team {
		in := Inbound{ConnectorID: current.ID, GroupID: current.GroupID, UserID: "approved-user", ChatType: "group",
			ChatID: "allowed-room", revision: current.UpdatedAt}
		if err := worker.AuthorizeInbound(context.Background(), in); err != nil {
			t.Fatalf("team callback lost its workspace: %v", err)
		}
		in.GroupID = db.NewID()
		if err := worker.AuthorizeInbound(ctx, in); err == nil {
			t.Fatal("callback authorized in another team")
		}
	}
	binding := OutboundBinding{ID: db.NewID(), GroupID: connector.GroupID, ConnectorID: connector.ID, ChatType: "group", ChatID: "allowed-room"}
	wireChatType := float64(2)
	if !team {
		binding.ChatType, binding.ChatID, wireChatType = "single", "approved-user", 1
	}
	if err := producer.store.RememberDestination(ctx, binding.ConnectorID, current.UpdatedAt, binding.ChatType, binding.ChatID); err != nil {
		t.Fatal(err)
	}
	if _, err := producerPool.ExecContext(ctx, `INSERT INTO integration_bindings
 (id,created_by,owner_type,owner_id,kind,name,enabled,connection_id,config,group_id)
 VALUES($1,$2,'agent',$3,'send','Incident room',true,$4,jsonb_build_object('recipient',jsonb_build_object('chatType',$6::text,'chatId',$7::text)),NULLIF($5,'')::uuid)`,
		binding.ID, owner.ID, agentID, binding.ConnectorID, binding.GroupID, binding.ChatType, binding.ChatID); err != nil {
		t.Fatal(err)
	}
	// An approved chat may be older than hundreds of other callback senders.
	if _, err := producerPool.ExecContext(ctx, `INSERT INTO im_destinations(connector_id,chat_type,chat_id,last_seen_at)
 SELECT $1,'group','discovered-'||n,now()+interval '1 hour' FROM generate_series(1,205) n`, binding.ConnectorID); err != nil {
		t.Fatal(err)
	}
	for _, view := range []struct {
		manager bool
		view    string
		count   int
	}{{true, "", 201}, {true, "available", 1}, {false, "available", 1}} {
		list, err := producer.Destinations(workspace.WithAccess(ctx, connector.GroupID, view.manager), owner, binding.ConnectorID, view.view)
		if err != nil || len(list) != view.count || !list[0].Approved || list[0].ChatID != binding.ChatID {
			t.Fatalf("recipient view %v = %d items, %v", view, len(list), err)
		}
	}
	if team {
		list, err := producer.Destinations(workspace.WithAccess(ctx, connector.GroupID, false), owner, binding.ConnectorID, "")
		if err != nil || len(list) != 1 || !list[0].Approved {
			t.Fatalf("member received unapproved chats: %v %v", list, err)
		}
	}
	release, leased, err := worker.store.ConnectorLease(ctx, binding.ConnectorID)
	if err != nil || !leased {
		t.Fatalf("socket owner could not acquire lease: %v, %v", leased, err)
	}
	defer release()
	if otherRelease, leased, err := producer.store.ConnectorLease(ctx, binding.ConnectorID); err != nil || leased {
		if otherRelease != nil {
			otherRelease()
		}
		t.Fatalf("sender unexpectedly obtained the socket lease: %v, %v", leased, err)
	}

	frames := make(chan wecomFrame, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade socket: %v", err)
			return
		}
		defer conn.Close()
		for {
			var frame wecomFrame
			if err := conn.ReadJSON(&frame); err != nil {
				return
			}
			frames <- frame
			body := frame.Body.(map[string]any)
			ack := wecomFrame{Headers: frame.Headers, ErrCode: new(int)}
			switch body["markdown"].(map[string]any)["content"] {
			case "Drop the acknowledgement.":
				continue
			case "Reject the message.":
				*ack.ErrCode = 60111
			}
			if err := conn.WriteJSON(ack); err != nil {
				t.Errorf("write socket acknowledgement: %v", err)
				return
			}
		}
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	socket := &wecomSocket{conn: conn, pending: map[string]chan error{}}
	go func() {
		for {
			var frame wecomFrame
			if err := conn.ReadJSON(&frame); err != nil {
				return
			}
			socket.ack(frame)
		}
	}()

	drain := func() func() {
		drainCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			worker.drainSocketDeliveries(drainCtx, *current, socket)
		}()
		return func() {
			cancel()
			<-done
		}
	}
	checkFrame := func(expected string) {
		t.Helper()
		select {
		case frame := <-frames:
			body := frame.Body.(map[string]any)
			if frame.Cmd != "aibot_send_msg" || frame.Headers.ReqID == "" || body["chatid"] != binding.ChatID || body["chat_type"] != wireChatType ||
				body["msgtype"] != "markdown" || body["markdown"].(map[string]any)["content"] != expected {
				t.Fatalf("unexpected proactive delivery frame: %+v", frame)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("socket never received the message")
		}
	}

	stop := drain()
	report := strings.Repeat("分析结果", 1000)
	if err := producer.deliverSocket(ctx, sender, binding, report); err != nil {
		stop()
		t.Fatal(err)
	}
	checkFrame(report)
	if err := producer.deliverSocket(ctx, sender, binding, "Reject the message."); !errors.Is(err, errSocketDeliveryRejected) {
		stop()
		t.Fatalf("an explicit WeCom rejection must be a definite failure: %v", err)
	}
	checkFrame("Reject the message.")
	stop()

	setStatus := func(status string) {
		t.Helper()
		if _, err := producerPool.ExecContext(ctx, `UPDATE connectors SET status=$2 WHERE id=$1`, binding.ConnectorID, status); err != nil {
			t.Fatal(err)
		}
	}
	for _, status := range []string{"replaced", "invalid_credentials"} {
		setStatus(status)
		start := time.Now()
		if err := producer.deliverSocket(ctx, sender, binding, "Unusable bot"); !errors.Is(err, errSocketDeliveryRejected) || time.Since(start) > time.Second {
			t.Fatalf("terminal %s rejection took %s: %v", status, time.Since(start), err)
		}
	}
	setStatus("connected")
	if err := producer.deliverSocket(ctx, db.NewID(), binding, "Wrong owner."); !errors.Is(err, errSocketDeliveryRejected) {
		t.Fatalf("wrong owner was not rejected: %v", err)
	}
	frozenContent := "Do not send after revocation."
	result := make(chan error, 1)
	go func() { result <- producer.deliverSocket(ctx, sender, binding, frozenContent) }()
	pendingCtx, pendingCancel := context.WithTimeout(ctx, 3*time.Second)
	defer pendingCancel()
	for {
		var payload []byte
		err := producerPool.QueryRowContext(pendingCtx, `SELECT sealed_content FROM connector_socket_deliveries WHERE status='pending'`).Scan(&payload)
		if err == nil {
			if bytes.Contains(payload, []byte(frozenContent)) {
				t.Fatal("pending delivery stores unsealed message content")
			}
			break
		}
		if pendingCtx.Err() != nil {
			t.Fatalf("delivery did not queue: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if team {
		_, err = producerPool.ExecContext(ctx, `DELETE FROM group_members WHERE group_id=$1 AND user_id=$2`, binding.GroupID, sender)
	} else {
		_, err = producerPool.ExecContext(ctx, `UPDATE integration_bindings SET enabled=false WHERE id=$1`, binding.ID)
	}
	if err != nil {
		t.Fatal(err)
	}
	stop = drain()
	defer stop()
	if err := <-result; !errors.Is(err, errSocketDeliveryRejected) {
		t.Fatalf("revoked binding was not rejected: %v", err)
	}
	if len(frames) != 0 {
		t.Fatal("revoked binding reached the socket")
	}
	if team {
		_, err = producerPool.ExecContext(ctx, `UPDATE groups SET everyone=true WHERE id=$1`, binding.GroupID)
	} else {
		_, err = producerPool.ExecContext(ctx, `UPDATE integration_bindings SET enabled=true WHERE id=$1`, binding.ID)
	}
	if err != nil {
		t.Fatal(err)
	}

	timeout, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := producer.deliverSocket(timeout, sender, binding, "Drop the acknowledgement."); !errors.Is(err, ErrSocketDeliveryUnconfirmed) {
		t.Fatalf("missing acknowledgement did not leave an unknown outcome: %v", err)
	}
	checkFrame("Drop the acknowledgement.")
	stop()
	stop = drain()
	defer stop()
	select {
	case frame := <-frames:
		t.Fatalf("unknown outcome was retried: %+v", frame)
	case <-time.After(600 * time.Millisecond):
	}
}
