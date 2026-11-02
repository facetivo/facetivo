package connectors

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/gorilla/websocket"
)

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
		if got := validWecomWebhookURL(tc.raw); got != tc.valid {
			t.Errorf("validWecomWebhookURL(%q) = %v, want %v", tc.raw, got, tc.valid)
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
	if err := sendWebhookRequest(context.Background(), client, endpoint, content); err != nil {
		t.Fatal(err)
	}
	response = `{"errcode":45009,"errmsg":"contains secret ` + secret + `"}`
	if err := sendWebhookRequest(context.Background(), client, endpoint, content); err == nil || !strings.Contains(err.Error(), "45009") || strings.Contains(err.Error(), secret) {
		t.Errorf("expected sanitized WeCom error, got %v", err)
	}
	status = http.StatusFound
	if err := sendWebhookRequest(context.Background(), client, endpoint, content); err == nil || !strings.Contains(err.Error(), "302") {
		t.Errorf("redirect must not be followed, got %v", err)
	}
}

func TestWecomPushUTF8Limit(t *testing.T) {
	content := limitWecomPush(strings.Repeat("昨天的数据分析。", 1000))
	if len(content) > 4000 || !utf8.ValidString(content) || !strings.Contains(content, "内容已截断") {
		t.Fatalf("invalid WeCom push: %d bytes, validUTF8=%v", len(content), utf8.ValidString(content))
	}
}

func TestWecomResponseUTF8Limit(t *testing.T) {
	large := strings.Repeat("分析", 11000)
	got := limitWecomReply(large)
	if len(got) > 20000 || !utf8.ValidString(got) || !strings.HasSuffix(got, "[内容过长，已截断；完整结果请在工作台查看]") {
		t.Fatalf("invalid reply: %d bytes, validUTF8=%v", len(got), utf8.ValidString(got))
	}
}
