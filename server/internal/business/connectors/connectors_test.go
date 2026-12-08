package connectors

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/connectors/im"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/gorilla/websocket"
)

func TestConnectorCategoryRequired(t *testing.T) {
	for _, category := range []string{"", "unsupported"} {
		service := &ConnectorService{}
		_, err := service.Save(context.Background(), nil, "", ConnectorInput{Category: category, Kind: "wecom"})
		if err == nil || !strings.Contains(err.Error(), "category") {
			t.Errorf("category %q: got %v, want validation error", category, err)
		}
	}
}

func TestWeComSaveIgnoresLegacyGroupSettings(t *testing.T) {
	pool := connectorTestPool(t, 4)
	ctx := context.Background()
	owner, err := accounts.NewRepo(pool).Create(ctx, accounts.CreateParams{
		Username: "wecom-legacy", Name: "WeCom owner", Role: domain.RoleOwner, Status: domain.StatusActive,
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
	service := New(ctx, NewRepo(pool), cipher)
	var input ConnectorInput
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"category":"im","kind":"wecom","name":"WeCom",
 "enabled":false,"secret":"fixture-secret","im":{"botId":"old-client-bot","allowedChats":["any-room"]}}`))
	if err := httpx.DecodeJSON(request, &input); err != nil {
		t.Fatalf("legacy client request could not be decoded: %v", err)
	}
	connector, err := service.Save(ctx, owner, "", input)
	if err != nil {
		t.Fatalf("legacy client could not save its connector: %v", err)
	}
	assertStored := func(want string) {
		t.Helper()
		var value string
		if err := pool.QueryRowContext(ctx, `SELECT allowed_chats::text FROM im_connectors WHERE connector_id=$1`, connector.ID).Scan(&value); err != nil || value != want {
			t.Fatalf("legacy column = %q, want %q: %v", value, want, err)
		}
	}
	assertStored(`[]`)
	if _, err := pool.ExecContext(ctx, `UPDATE im_connectors SET allowed_chats='["historical-room"]' WHERE connector_id=$1`, connector.ID); err != nil {
		t.Fatal(err)
	}
	updated, err := service.Save(ctx, owner, connector.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	assertStored(`["historical-room"]`)
	response, err := json.Marshal(updated)
	if err != nil || bytes.Contains(response, []byte(`"allowedChats"`)) {
		t.Fatalf("connector response exposes legacy approval settings: %s, %v", response, err)
	}
}

func connectorTestPool(t *testing.T, maxConns int) *sql.DB {
	t.Helper()
	dsn := os.Getenv("CONNECTOR_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set CONNECTOR_TEST_DATABASE_URL to run connector integration tests")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || !strings.Contains(parsed.Path, "_test_") {
		t.Fatal("Connector integration tests require an isolated test database")
	}
	ctx := context.Background()
	root, err := platformdb.Open(ctx, dsn, 1)
	if err != nil {
		t.Fatal(err)
	}
	schema := "connector_test_" + strings.ReplaceAll(platformdb.NewID(), "-", "")
	if _, err := root.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		root.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = root.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`)
		_ = root.Close()
	})
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	if err := platformdb.Migrate(ctx, parsed.String()); err != nil {
		t.Fatal(err)
	}
	conn, err := platformdb.Open(ctx, parsed.String(), maxConns)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestConnectorStorageUsesParentIdentity(t *testing.T) {
	ctx := context.Background()
	conn := connectorTestPool(t, 4)
	owner, err := accounts.NewRepo(conn).Create(ctx, accounts.CreateParams{
		Username: "connector-owner", Name: "Connector owner", Role: domain.RoleOwner, Status: domain.StatusActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(conn)
	connector := domain.Connector{
		ID: platformdb.NewID(), OwnerID: owner.ID, Category: "im", Kind: "wecom_webhook",
		Name: "Webhook", Enabled: true,
		IM: &domain.IMConnector{SecretHint: "configured"},
	}
	secret := []byte("sealed test credential")
	if err := repo.SaveConnector(ctx, connector, secret, true); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Connector(ctx, connector.ID, owner.ID)
	if err != nil || got.Category != "im" || got.Kind != "wecom_webhook" || got.Name != "Webhook" {
		t.Fatalf("stored connector = %+v, err = %v", got, err)
	}
	service := &ConnectorService{store: repo}
	if tools := service.BoundOutboundTools(owner.ID, nil, nil); len(tools) != 0 {
		t.Fatalf("actor without declarations received tools: %v", tools)
	}
	items, err := repo.Connectors(ctx, owner.ID)
	if err != nil || len(items) != 1 || items[0].Category != "im" {
		t.Fatalf("listed connectors = %+v, err = %v", items, err)
	}
	got.Name = "Updated webhook"
	if err := repo.SaveConnector(ctx, *got, nil, false); err != nil {
		t.Fatal(err)
	}
	keptSecret, err := repo.ConnectorSecret(ctx, connector.ID)
	if err != nil || !bytes.Equal(keptSecret, secret) {
		t.Fatalf("updated credential lost: %v", err)
	}
	toolCtx := tooling.WithRuntime(ctx, tooling.Runtime{Actor: owner})
	binding := OutboundBinding{ID: platformdb.NewID(), ConnectorID: connector.ID, Name: "Conversation alerts", Instructions: "Send final alerts."}
	revoked := false
	boundTools := service.BoundOutboundTools(owner.ID, []OutboundBinding{binding}, func(_ context.Context, current OutboundBinding) error {
		if revoked || current != binding {
			return errors.New("revoked")
		}
		t.Fatal("test must revoke before invoking the tool")
		return nil
	})
	if len(boundTools) != 1 {
		t.Fatalf("conversation without an agent did not get the bound tool: %v", boundTools)
	}
	modelDescription := boundTools[0].Description()
	if !strings.Contains(modelDescription, binding.ID) || strings.Contains(modelDescription, connector.ID) || !strings.Contains(modelDescription, binding.Instructions) {
		t.Fatalf("model received the wrong destination information: %s", modelDescription)
	}
	args, _ := json.Marshal(channelSendInput{ChannelID: binding.ID, Content: "Do not send after channel revocation."})
	revoked = true
	if _, err := boundTools[0].Invoke(toolCtx, args); err == nil || !strings.Contains(err.Error(), "binding is no longer available") {
		t.Fatalf("model sent through a revoked conversation binding: %v", err)
	}
	if _, _, err := repo.outboundCredential(ctx, connector.ID, platformdb.NewID(), fmt.Sprintf("%x", sha256.Sum256(secret))); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("outbound binding could read a different owner's credential: %v", err)
	}

	previous := fmt.Sprintf("%x", sha256.Sum256(secret))
	binding.CredentialFingerprint = previous
	concurrentEdit := service.BoundOutboundTools(owner.ID, []OutboundBinding{binding}, func(ctx context.Context, _ OutboundBinding) error {
		// The connector changes after resolving this turn's grants and before fetching the secret.
		return repo.SaveConnector(ctx, *got, []byte("a new receiver"), false)
	})
	if _, err := concurrentEdit[0].Invoke(toolCtx, args); err == nil || !strings.Contains(err.Error(), "destination changed") {
		t.Fatalf("a concurrent target edit was not rejected: %v", err)
	}
	if _, _, err := repo.outboundCredential(ctx, connector.ID, owner.ID, previous); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("old request could load modified HTTP destination: %v", err)
	}
	if err := repo.DeleteConnector(ctx, connector.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"connectors", "im_connectors"} {
		var count int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil || count != 0 {
			t.Errorf("%s remaining rows: %d, err = %v", table, count, err)
		}
	}
	t.Run("team connector belongs to the group", func(t *testing.T) {
		group := platformdb.NewID()
		if _, err := conn.ExecContext(ctx, `INSERT INTO groups(id,name) VALUES($1,'Operations')`, group); err != nil {
			t.Fatal(err)
		}
		mgr := workspace.WithAccess(ctx, group, true)
		reader := workspace.WithAccess(ctx, group, false)
		team := connector
		team.ID, team.OwnerID, team.GroupID = platformdb.NewID(), "", group
		if err := repo.SaveConnector(mgr, team, secret, true); err != nil {
			t.Fatal(err)
		}
		list, err := service.List(reader, owner)
		if err != nil || len(list) != 1 || list[0].GroupID != group || list[0].OwnerID != "" {
			t.Fatalf("team catalog = %+v, %v", list, err)
		}
		for _, other := range []context.Context{ctx, workspace.WithAccess(ctx, platformdb.NewID(), true)} {
			list, err := service.List(other, owner)
			if err != nil || len(list) != 0 {
				t.Fatalf("other catalog = %+v, %v", list, err)
			}
			if _, err := service.Get(other, owner, team.ID); err == nil {
				t.Fatal("team connector read from another workspace")
			}
		}
		edit := ConnectorInput{Category: "im", Kind: team.Kind, Name: "Updated team connection"}
		if _, err := service.Save(reader, owner, team.ID, edit); err == nil {
			t.Fatal("reader updated team connector")
		}
		if _, err := service.Save(mgr, owner, team.ID, edit); err != nil {
			t.Fatal(err)
		}
		if _, _, err := repo.outboundCredential(reader, team.ID, owner.ID, fmt.Sprintf("%x", sha256.Sum256(secret))); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("non-member read a private team's credential: %v", err)
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO group_members(group_id,user_id) VALUES($1,$2)`, group, owner.ID); err != nil {
			t.Fatal(err)
		}
		_, kept, err := repo.outboundCredential(reader, team.ID, owner.ID, fmt.Sprintf("%x", sha256.Sum256(secret)))
		if err != nil || !bytes.Equal(kept, secret) {
			t.Fatalf("team edit failed to keep credential: %v", err)
		}
		if err := service.Delete(reader, owner, team.ID); err == nil {
			t.Fatal("reader removed team connector")
		}
		if err := service.Delete(mgr, owner, team.ID); err != nil {
			t.Fatal(err)
		}
	})
}

func TestChannelReplyUsesOnlyTheCurrentCallback(t *testing.T) {
	ctx := context.Background()
	authorized := false
	var texts []string
	reply := newReplyTool("Support bot", func(context.Context) error {
		if !authorized {
			return errors.New("revoked")
		}
		return nil
	}, func(_ context.Context, text string, finish bool) error {
		if !finish {
			t.Fatal("the explicit reply tool opened a stream")
		}
		texts = append(texts, text)
		return errors.New("ambiguous acknowledgement")
	})
	for _, args := range []string{`{"content":"text","chatId":"any"}`, `{"content":"text"}`, `{"content":" "}`} {
		if _, err := reply.Invoke(ctx, json.RawMessage(args)); err == nil {
			t.Fatalf("unexpected success with %s", args)
		}
	}
	authorized = true
	for range 2 {
		if _, err := reply.Invoke(ctx, json.RawMessage(`{"content":" 给原会话的答复。 "}`)); err == nil {
			t.Fatal("callback should report failure and cannot be attempted again")
		}
	}
	if len(texts) != 1 || texts[0] != " 给原会话的答复。 " {
		t.Fatalf("actual delivery content = %#v", texts)
	}
}

func TestParseWecomTextMessage(t *testing.T) {
	body := map[string]any{
		"msgid": "event1", "aibotid": "bot1", "chattype": "single", "msgtype": "text",
		"from": map[string]any{"userid": "employee1"}, "text": map[string]any{"content": "今天销售如何？"},
	}
	got, err := parseWecomMessage(body)
	if err != nil || got.MsgID != "event1" || got.BotID != "bot1" || got.From.UserID != "employee1" || got.Text.Content != "今天销售如何？" {
		t.Fatalf("callback=%+v error=%v", got, err)
	}
}

func TestWecomSocketStreamReplyKeepsReqID(t *testing.T) {
	frames := make(chan wecomFrame, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		var frame wecomFrame
		if err := conn.ReadJSON(&frame); err != nil {
			t.Errorf("read frame: %v", err)
			return
		}
		frames <- frame
		if err := conn.WriteJSON(map[string]any{"headers": map[string]string{"req_id": frame.Headers.ReqID}, "errcode": 0, "errmsg": "ok"}); err != nil {
			t.Errorf("ack: %v", err)
		}
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := &wecomSocket{conn: conn, pending: map[string]chan error{}}
	go func() {
		var ack wecomFrame
		if err := conn.ReadJSON(&ack); err == nil {
			client.ack(ack)
		}
	}()
	service := &ConnectorService{}
	connector := domain.Connector{
		ID: "channel-a", Name: "Agent bot", OwnerID: "owner", IM: &domain.IMConnector{},
	}
	var callback wecomFrame
	callback.Headers.ReqID = "same-callback-req-id"
	msg := wecomMessage{ChatType: "group", MsgID: "event", ChatID: "approved-group"}
	msg.Text.Content = "问题内容"
	msg.From.UserID = "allowed-user"
	ctx := context.Background()
	service.OnMessage(func(ctx context.Context, incoming Inbound, reply Reply) error {
		if incoming.ChatID != "approved-group" || incoming.Content != "问题内容" {
			t.Fatalf("incorrect inbound event: %+v", incoming)
		}
		tool := newReplyTool(incoming.ConnectorName, func(context.Context) error { return nil }, reply)
		if _, err := tool.Invoke(ctx, json.RawMessage(`{"content":"完整内容"}`)); err != nil {
			t.Fatalf("reply: %v", err)
		}
		return nil
	})
	service.dispatch(ctx, connector, client, wecomCallback{reqID: callback.Headers.ReqID, msg: msg})
	var frame wecomFrame
	select {
	case frame = <-frames:
	default:
		t.Fatal("the reply tool sent no frame")
	}
	if frame.Cmd != "aibot_respond_msg" || frame.Headers.ReqID != "same-callback-req-id" {
		t.Fatalf("wire command: %+v", frame)
	}
	body := frame.Body.(map[string]any)
	stream := body["stream"].(map[string]any)
	if body["msgtype"] != "stream" || stream["id"] == "" || stream["content"] != "完整内容" || stream["finish"] != true {
		t.Fatalf("stream payload: %v", body)
	}
}

func TestWeComGroupText(t *testing.T) {
	for _, tc := range []struct {
		content, want string
	}{
		{"@团队助手 今天销售如何？", "今天销售如何？"},
		{" @团队助手\n今天呢？ ", "今天呢？"},
		{"@团队助手", "@团队助手"},
		{"@改名后的机器人 今天销售如何？", "今天销售如何？"},
		{"今天销售如何？", "今天销售如何？"},
		{"@Team Bot\u2005/facetivo debug stop", "/facetivo debug stop"},
		{"@Robot 怎么使用 /facetivo debug stop", "怎么使用 /facetivo debug stop"},
		{"/facetivo debug stop", "/facetivo debug stop"},
	} {
		if got := weComGroupText(tc.content); got != tc.want {
			t.Errorf("weComGroupText(%q)=%q, want %q", tc.content, got, tc.want)
		}
	}
	body := map[string]any{"msgid": "g1", "aibotid": "bot1", "chattype": "group", "chatid": "group-23", "msgtype": "text", "from": map[string]any{"userid": "employee1"}, "text": map[string]any{"content": "@团队助手 昨日统计"}}
	msg, err := parseWecomMessage(body)
	if err != nil || msg.ChatType != "group" || msg.ChatID != "group-23" {
		t.Fatalf("group callback=%+v error=%v", msg, err)
	}
}

func TestWecomActivePushWireFormat(t *testing.T) {
	frames := make(chan wecomFrame, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		for i := 0; i < 2; i++ {
			var frame wecomFrame
			if err := conn.ReadJSON(&frame); err != nil {
				t.Errorf("read: %v", err)
				return
			}
			frames <- frame
			if err := conn.WriteJSON(map[string]any{"headers": map[string]string{"req_id": frame.Headers.ReqID}, "errcode": 0}); err != nil {
				t.Errorf("ack: %v", err)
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
	client := &wecomSocket{conn: conn, pending: map[string]chan error{}}
	go func() {
		for i := 0; i < 2; i++ {
			var ack wecomFrame
			if err := conn.ReadJSON(&ack); err != nil {
				return
			}
			client.ack(ack)
		}
	}()
	for _, chatType := range []int{1, 2} {
		body := map[string]any{"chatid": "some-chat", "chat_type": chatType, "msgtype": "markdown", "markdown": map[string]string{"content": "**日报**\\n分析结果"}}
		if err := client.send(context.Background(), "aibot_send_msg", "push-"+string(rune('0'+chatType)), body, true); err != nil {
			t.Fatal(err)
		}
	}
	for want := 1; want <= 2; want++ {
		frame := <-frames
		body := frame.Body.(map[string]any)
		if frame.Cmd != "aibot_send_msg" || body["chatid"] != "some-chat" || body["chat_type"] != float64(want) || body["msgtype"] != "markdown" {
			t.Fatalf("push frame=%+v", frame)
		}
	}
}

func TestWecomWebhookURLValidation(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		valid bool
	}{
		{"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=12345678-1234", true},
		{"http://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=12345678-1234", false},
		{"https://qyapi.weixin.qq.com:443/cgi-bin/webhook/send?key=12345678-1234", false},
		{"https://qyapi.weixin.qq.com.attacker.test/cgi-bin/webhook/send?key=12345678-1234", false},
		{"https://qyapi.weixin.qq.com@attacker.test/cgi-bin/webhook/send?key=12345678-1234", false},
		{"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=12345678&other=1", false},
		{"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=12345678#fragment", false},
		{"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=short", false},
		{"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=one&key=two", false},
	} {
		if got := im.ValidWecomWebhookURL(tc.raw); got != tc.valid {
			t.Errorf("im.ValidWecomWebhookURL(%q) = %v, want %v", tc.raw, got, tc.valid)
		}
	}
}

func TestWecomWebhookRequest(t *testing.T) {
	secret := "not-a-real-webhook-key"
	response := `{"errcode":0,"errmsg":"ok"}`
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/cgi-bin/webhook/send" || r.URL.Query().Get("key") != secret {
			t.Error("wrong webhook request")
		}
		var payload struct {
			Msgtype  string `json:"msgtype"`
			Markdown struct {
				Content string `json:"content"`
			} `json:"markdown"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload.Msgtype != "markdown" || payload.Markdown.Content != "**日报**\n结果" {
			t.Errorf("unexpected payload: %+v", payload)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	defer server.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	endpoint := server.URL + "/cgi-bin/webhook/send?key=" + secret
	content := "**日报**\n结果"
	if err := im.SendWebhookRequest(context.Background(), client, endpoint, content); err != nil {
		t.Fatal(err)
	}
	response = `{"errcode":45009,"errmsg":"contains secret ` + secret + `"}`
	if err := im.SendWebhookRequest(context.Background(), client, endpoint, content); err == nil || !strings.Contains(err.Error(), "45009") || strings.Contains(err.Error(), secret) {
		t.Errorf("expected sanitized WeCom error, got %v", err)
	}
	status = http.StatusFound
	if err := im.SendWebhookRequest(context.Background(), client, endpoint, content); err == nil || !strings.Contains(err.Error(), "302") {
		t.Errorf("redirect must not be followed, got %v", err)
	}
}

func TestWecomPushSplitsWithoutLosingContent(t *testing.T) {
	for _, content := range []string{
		strings.Repeat("x", 4000),
		strings.Repeat("x", 4001),
		strings.Repeat("昨天的数据分析。", 1000),
	} {
		parts := im.SplitWecomPush(content)
		if len(parts) != 1 && len(content) <= 4000 || len(parts) < 2 && len(content) > 4000 {
			t.Fatalf("wrong number of WeCom messages: %d for %d bytes", len(parts), len(content))
		}
		for _, part := range parts {
			if len(part) == 0 || len(part) > 4000 || !utf8.ValidString(part) {
				t.Fatalf("invalid WeCom message: %d bytes, validUTF8=%v", len(part), utf8.ValidString(part))
			}
		}
		if strings.Join(parts, "") != content {
			t.Fatal("WeCom messages lost or changed content")
		}
	}
}

func TestWecomResponseUTF8Limit(t *testing.T) {
	large := strings.Repeat("分析", 11000)
	got := limitWecomReply(large)
	if len(got) > maxWecomSocketMessageBytes || !utf8.ValidString(got) || !strings.HasSuffix(got, "[内容过长，已截断]") {
		t.Fatalf("invalid reply: %d bytes, validUTF8=%v", len(got), utf8.ValidString(got))
	}
}

func TestChannelSendUsesTheSelectedDestinationLimit(t *testing.T) {
	var sent []string
	tool := newChannelSendTool([]OutboundBinding{{ID: "socket", ChatID: "room"}, {ID: "webhook"}},
		func(_ context.Context, id, text string) error {
			sent = append(sent, id)
			return nil
		})
	invoke := func(id string, size int) error {
		args, err := json.Marshal(channelSendInput{ChannelID: id, Content: strings.Repeat("x", size)})
		if err != nil {
			t.Fatal(err)
		}
		_, err = tool.Invoke(context.Background(), args)
		return err
	}
	if err := invoke("socket", 20480); err != nil {
		t.Fatal(err)
	}
	if err := invoke("webhook", 4001); err == nil {
		t.Fatal("webhook used the socket's limit")
	}
	if err := invoke("socket", 20481); err == nil {
		t.Fatal("oversized WebSocket message was sent")
	}
	if len(sent) != 1 || sent[0] != "socket" {
		t.Fatalf("destinations called: %v", sent)
	}
}

func TestUnconfirmedChannelMessageCannotBeSentAgainInTurn(t *testing.T) {
	calls := 0
	tool := newChannelSendTool([]OutboundBinding{{ID: "out"}}, func(ctx context.Context, id, content string) error {
		calls++
		return httpx.NewError(http.StatusConflict, domain.ToolErrorDeliveryUnconfirmed, "unknown receipt")
	})
	for range 2 {
		_, err := tool.Invoke(context.Background(), json.RawMessage(`{"channelId":"out","content":"report"}`))
		var receipt *httpx.Error
		if !errors.As(err, &receipt) || receipt.Code != domain.ToolErrorDeliveryUnconfirmed {
			t.Fatalf("lost uncertain receipt: %v", err)
		}
	}
	if calls != 1 {
		t.Fatalf("unconfirmed message sent %d times", calls)
	}
}
