package connectors

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/gorilla/websocket"
)

func TestWeComSocketOrdersCallbacksPerChatAndDiscoversGroups(t *testing.T) {
	pool := connectorTestPool(t, 6)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	owner, err := accounts.NewRepo(pool).Create(ctx, accounts.CreateParams{Username: "wecom", Name: "Owner", Role: domain.RoleOwner, Status: domain.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	s := New(ctx, NewRepo(pool), nil)
	c := domain.Connector{ID: db.NewID(), OwnerID: owner.ID, Category: "im", Kind: "wecom", Name: "Agent", Enabled: true,
		IM: &domain.IMConnector{BotID: "bot", AllowedChats: []string{"approved", "other-approved"}}}
	if err := s.store.SaveConnector(ctx, c, []byte("fixture"), true); err != nil {
		t.Fatal(err)
	}
	connector, err := s.store.Connector(ctx, c.ID, c.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	callback := func(id, room, user, text string) wecomFrame {
		f := wecomFrame{Cmd: "aibot_msg_callback", Body: map[string]any{
			"msgid": id, "aibotid": "bot", "chatid": room, "chattype": "group", "msgtype": "text",
			"from": map[string]string{"userid": user}, "text": map[string]string{"content": text},
		}}
		f.Headers.ReqID = "callback-" + id
		return f
	}
	special := callback("assistant", "other-assistant", "a", "@Robot ignored")
	special.Body.(map[string]any)["compat_info"] = map[string]string{"source": "ai_assistant"}
	direct := callback("direct", "ignored-in-direct-chat", "new-contact", "Private question")
	direct.Body.(map[string]any)["chattype"] = "single"
	frames := []wecomFrame{callback("hello", "new-group", "a", "@Robot"), callback("unapproved", "private", "stranger", "@Robot hello"), special,
		callback("plain", "approved", "new-user", "A message without a mention"),
		callback("missing-sender", "malformed", "", "@Robot hello"), direct,
		callback("a1", "approved", "a", "@Robot first"), callback("a2", "approved", "b", "@Robot second"),
		callback("a2", "approved", "b", "@Robot second"), callback("a3", "approved", "a", "@Robot third"),
		callback("b1", "other-approved", "b", "Independent question without a mention")}
	replies := make(chan wecomFrame, 16)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		var sub wecomFrame
		if err := conn.ReadJSON(&sub); err != nil || sub.Cmd != "aibot_subscribe" {
			t.Errorf("subscribe = %+v, %v", sub, err)
			return
		}
		if err := conn.WriteJSON(wecomFrame{Headers: sub.Headers, ErrCode: new(int)}); err != nil {
			t.Error(err)
			return
		}
		for _, f := range frames {
			if err := conn.WriteJSON(f); err != nil {
				t.Error(err)
				return
			}
		}
		for {
			var f wecomFrame
			if err := conn.ReadJSON(&f); err != nil {
				return
			}
			replies <- f
			if err := conn.WriteJSON(wecomFrame{Headers: f.Headers, ErrCode: new(int)}); err != nil {
				return
			}
		}
	}))
	defer peer.Close()
	s.socketURL = "ws" + strings.TrimPrefix(peer.URL, "http")
	started := make(chan string, 16)
	release := make(chan struct{})
	replied := make(chan error, 1)
	s.OnMessage(func(ctx context.Context, msg Inbound, reply Reply) error {
		if err := s.AuthorizeInbound(ctx, msg); err != nil {
			t.Errorf("admitted callback failed reauthorization: %v", err)
			return err
		}
		if msg.MsgID == "direct" && (msg.ChatID != "new-contact" || msg.ChatType != "single" || msg.UserID != "new-contact") {
			t.Errorf("unexpected direct chat: %+v", msg)
		}
		started <- msg.MsgID
		switch msg.MsgID {
		case "a1":
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
			}
		case "b1":
			if msg.Content != "Independent question without a mention" {
				t.Errorf("group body without an @ prefix was changed: %q", msg.Content)
			}
			replied <- reply(ctx, "reply from the Agent", true)
		}
		return nil
	})
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = s.connect(ctx, *connector, "fixture", func() {}) }()
	defer func() { cancel(); <-stopped }()
	next := func() string {
		t.Helper()
		select {
		case id := <-started:
			return id
		case <-ctx.Done():
			t.Fatal("expected a callback while the socket remained open")
			return ""
		}
	}
	received := map[string]bool{}
	for range 4 {
		received[next()] = true
	}
	if !received["plain"] || !received["a1"] || !received["b1"] || !received["direct"] {
		t.Fatalf("admitted callbacks while the first group was active: %v", received)
	}
	select {
	case err := <-replied:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("independent group's reply never received its acknowledgement")
	}
	close(release)
	if second, third := next(), next(); second != "a2" || third != "a3" {
		t.Fatalf("queued callbacks must run in order with duplicates removed: %s, %s", second, third)
	}
	if n := len(replies); n != 1 {
		t.Fatalf("the single Agent reply produced %d wire replies", n)
	}
	if f := <-replies; f.Cmd != "aibot_respond_msg" || f.Headers.ReqID != "callback-b1" {
		t.Fatalf("unexpected reply: %+v", f)
	}
	for _, room := range []string{"new-group", "private"} {
		for {
			got, err := s.store.KnownDestination(ctx, c.ID, "group", room)
			if err != nil {
				t.Fatal(err)
			}
			if got {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	for _, room := range []string{"other-assistant", "malformed"} {
		if got, err := s.store.KnownDestination(ctx, c.ID, "group", room); err != nil || got {
			t.Fatalf("unexpected group discovery for %s: %t, %v", room, got, err)
		}
	}
	available, err := s.store.Destinations(ctx, c.ID, c.OwnerID, true)
	if err != nil {
		t.Fatal(err)
	}
	choices := map[[2]string]bool{}
	for _, dest := range available {
		choices[[2]string{dest.ChatType, dest.ChatID}] = dest.Approved
	}
	if len(choices) != 3 || !choices[[2]string{"single", "new-contact"}] ||
		!choices[[2]string{"group", "approved"}] || !choices[[2]string{"group", "other-approved"}] {
		t.Fatalf("available destinations include an unseen contact or unapproved room: %+v", available)
	}
	for _, id := range []string{"unapproved", "missing-sender", "assistant"} {
		var handled bool
		if err := pool.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM im_messages WHERE connector_id=$1 AND msg_id=$2)`, c.ID, id).Scan(&handled); err != nil || handled {
			t.Fatalf("unexpected accepted callback %s: %t %v", id, handled, err)
		}
	}
}
