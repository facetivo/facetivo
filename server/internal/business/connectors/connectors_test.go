package connectors

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestConnectorStorageUsesParentIdentity(t *testing.T) {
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
	conn, err := platformdb.Open(ctx, parsed.String(), 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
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
		IM: &domain.IMConnector{SecretHint: "configured", AllowedUsers: []string{}, AllowedChats: []string{}},
	}
	secret := []byte("sealed test credential")
	if err := repo.SaveConnector(ctx, connector, secret, true); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Connector(ctx, connector.ID, owner.ID)
	if err != nil || got.Category != "im" || got.Kind != "wecom_webhook" || got.Name != "Webhook" {
		t.Fatalf("stored connector = %+v, err = %v", got, err)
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
	if err := repo.DeleteConnector(ctx, connector.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"connectors", "im_connectors"} {
		var count int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil || count != 0 {
			t.Errorf("%s remaining rows: %d, err = %v", table, count, err)
		}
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
				t.Errorf("read frame: %v", err)
				return
			}
			frames <- frame
			if err := conn.WriteJSON(map[string]any{"headers": map[string]string{"req_id": frame.Headers.ReqID}, "errcode": 0, "errmsg": "ok"}); err != nil {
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
	for _, finish := range []bool{false, true} {
		body := map[string]any{"msgtype": "stream", "stream": map[string]any{"id": "same-stream", "content": "完整内容", "finish": finish}}
		if err := client.send(context.Background(), "aibot_respond_msg", "same-callback-req-id", body, true); err != nil {
			t.Fatalf("reply: %v", err)
		}
	}
	for i := 0; i < 2; i++ {
		frame := <-frames
		if frame.Cmd != "aibot_respond_msg" || frame.Headers.ReqID != "same-callback-req-id" {
			t.Fatalf("wire command: %+v", frame)
		}
		body := frame.Body.(map[string]any)
		stream := body["stream"].(map[string]any)
		if body["msgtype"] != "stream" || stream["id"] != "same-stream" || stream["finish"] != (i == 1) {
			t.Fatalf("stream payload: %v", body)
		}
	}
}

func TestWecomGroupQuestion(t *testing.T) {
	for _, tc := range []struct {
		content, name, want string
		ok                  bool
	}{
		{"@团队助手 今天销售如何？", "团队助手", "今天销售如何？", true},
		{" @团队助手\n今天呢？ ", "团队助手", "今天呢？", true},
		{"@团队助手", "团队助手", "", false},
		{"@团队助手A 今天销售如何？", "团队助手", "", false},
		{"@同事 今天销售如何？", "团队助手", "", false},
		{"今天销售如何？", "团队助手", "", false},
		{"@团队助手 今天销售如何？", "", "", false},
	} {
		got, ok := groupQuestion(tc.content, tc.name)
		if got != tc.want || ok != tc.ok {
			t.Errorf("groupQuestion(%q,%q)=(%q,%v), want (%q,%v)", tc.content, tc.name, got, ok, tc.want, tc.ok)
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
	if len(got) > 20000 || !utf8.ValidString(got) || !strings.HasSuffix(got, "[内容过长，已截断；完整结果请在工作台查看]") {
		t.Fatalf("invalid reply: %d bytes, validUTF8=%v", len(got), utf8.ValidString(got))
	}
}
