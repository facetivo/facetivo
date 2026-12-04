package connectors

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/gorilla/websocket"
)

type subscribedSocket struct {
	conn    *websocket.Conn
	request wecomFrame
	frames  chan wecomFrame
}

func TestWeComSessionLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The only API database connection must stay available while a bot is online.
	pool := connectorTestPool(t, 1)
	owner, err := accounts.NewRepo(pool).Create(ctx, accounts.CreateParams{
		Username: "socket-owner", Name: "Socket owner", Role: domain.RoleMember, Status: domain.StatusActive,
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

	attempts := make(chan subscribedSocket, 5)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var request wecomFrame
		if conn.ReadJSON(&request) != nil {
			return
		}
		frames := make(chan wecomFrame, 16)
		defer close(frames)
		select {
		case attempts <- subscribedSocket{conn: conn, request: request, frames: frames}:
		case <-ctx.Done():
			return
		}
		for {
			var frame wecomFrame
			if conn.ReadJSON(&frame) != nil {
				return
			}
			select {
			case frames <- frame:
			case <-ctx.Done():
				return
			}
		}
	}))
	defer peer.Close()
	service := New(ctx, NewRepo(pool), cipher)
	service.socketURL = "ws" + strings.TrimPrefix(peer.URL, "http")
	service.heartbeatInterval = 100 * time.Millisecond
	defer func() {
		service.mu.Lock()
		var workers []chan struct{}
		for _, worker := range service.running {
			workers = append(workers, worker.done)
		}
		service.mu.Unlock()
		cancel()
		for _, done := range workers {
			<-done
		}
	}()
	input := ConnectorInput{Kind: "wecom", Category: "im", Name: "Live bot", Secret: "first",
		IM: &IMConnectorInput{BotID: "test-bot"}}
	var id string
	save := func() {
		t.Helper()
		result, err := service.Save(ctx, owner, id, input)
		if err != nil {
			t.Fatal(err)
		}
		id = result.ID
	}
	subscribe := func(wantSecret string) subscribedSocket {
		t.Helper()
		select {
		case socket := <-attempts:
			body, ok := socket.request.Body.(map[string]any)
			if !ok || socket.request.Cmd != "aibot_subscribe" || body["bot_id"] != input.IM.BotID || body["secret"] != wantSecret {
				t.Fatal("invalid subscription")
			}
			return socket
		case <-time.After(3 * time.Second):
			t.Fatal("no subscription")
			return subscribedSocket{}
		}
	}
	write := func(socket subscribedSocket, response any) {
		t.Helper()
		if err := socket.conn.WriteJSON(response); err != nil {
			t.Fatal(err)
		}
	}
	waitStatus := func(status string) *domain.Connector {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			read, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
			item, err := service.Get(read, owner, id)
			cancel()
			if err != nil {
				t.Fatalf("socket lease blocked the API pool: %v", err)
			}
			if item.Status == status {
				return item
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("status never became %s", status)
		return nil
	}
	confirm := func(socket subscribedSocket) {
		t.Helper()
		write(socket, wecomFrame{Headers: socket.request.Headers, ErrCode: new(int)})
		waitStatus("connected")
	}
	save()
	bad := subscribe("first")
	code := 853000
	write(bad, wecomFrame{Headers: bad.request.Headers, ErrCode: &code, ErrMsg: "private metadata from peer"})
	rejected := waitStatus("invalid_credentials")
	if !strings.Contains(rejected.LastError, "853000") || strings.Contains(rejected.LastError, "metadata") {
		t.Fatal("credential diagnosis lost its code or leaked peer metadata")
	}
	service.sync(ctx)
	candidates, err := service.store.activeWeComConnectors(ctx)
	if err != nil || len(candidates) != 0 {
		t.Fatalf("invalid bot eligible for retry after restart: %+v, %v", candidates, err)
	}

	checkField := func(name string) {
		t.Helper()
		_, err := service.Save(ctx, owner, id, input)
		var invalid *httpx.Error
		if !errors.As(err, &invalid) || invalid.Fields[name] == "" {
			t.Fatalf("expected validation on %s, got %v", name, err)
		}
	}
	input.IM.BotID = "corrected-bot"
	input.Secret = ""
	checkField("secret")
	input.Secret = "corrected"
	save()
	if err := service.store.ConnectorStatus(ctx, id, rejected.UpdatedAt, "error", "stale"); !errors.Is(err, platformdb.ErrNotFound) {
		t.Fatalf("previous worker overwrote saved credentials: %v", err)
	}
	live := subscribe("corrected")
	confirm(live)
	for _, candidate := range []string{"", "corrected", "different"} {
		status, err := service.TestWeCom(ctx, owner, id, WeComTestInput{BotID: input.IM.BotID, Secret: candidate})
		if candidate == "different" {
			var refused *httpx.Error
			if !errors.As(err, &refused) || refused.Code != "wecom_disable_before_test" {
				t.Fatalf("active credential change: %v", err)
			}
		} else if err != nil || status != "connected" {
			t.Fatalf("live check: %q, %v", status, err)
		}
	}
	select {
	case <-attempts:
		t.Fatal("testing the running bot replaced its live session")
	default:
	}

	if err := service.store.RememberDestination(ctx, id, rejected.UpdatedAt, "single", "previous-bot-user"); !errors.Is(err, platformdb.ErrNotFound) {
		t.Fatalf("previous bot could register a peer for its replacement: %v", err)
	}
	current := waitStatus("connected")
	if err := service.store.RememberDestination(ctx, id, current.UpdatedAt, "single", "receiver"); err != nil {
		t.Fatal(err)
	}
	input.IM.BotID = "other-bot"
	checkField("botId")
	input.IM.BotID = "corrected-bot"
	write(live, map[string]any{"cmd": "aibot_event_callback", "body": map[string]any{"event": map[string]any{"eventtype": "disconnected_event"}}})
	waitStatus("replaced")
	candidates, err = service.store.activeWeComConnectors(ctx)
	if err != nil || len(candidates) != 0 {
		t.Fatalf("worker would steal back a replaced socket: %+v, %v", candidates, err)
	}

	input.Secret = "" // Saving the same settings explicitly reconnects with the stored credential.
	save()
	live = subscribe("corrected")
	write(live, wecomFrame{Headers: live.request.Headers})
	malformed := waitStatus("error")
	if !strings.Contains(malformed.LastError, "incomplete") {
		t.Fatalf("missing errcode authenticated the socket: %q", malformed.LastError)
	}
	live = subscribe("corrected")
	confirm(live)
	// Two unrelated callbacks on a live TCP connection cannot acknowledge the heartbeats.
	nextFrame := func() wecomFrame {
		t.Helper()
		select {
		case frame, ok := <-live.frames:
			if !ok || frame.Cmd != "ping" {
				t.Fatal("expected heartbeat")
			}
			return frame
		case <-time.After(2 * time.Second):
			t.Fatal("heartbeat missing")
			return wecomFrame{}
		}
	}
	ping := nextFrame()
	write(live, wecomFrame{Headers: ping.Headers, ErrCode: new(int)})
	for range 2 {
		_ = nextFrame()
		write(live, map[string]any{"cmd": "aibot_event_callback", "body": map[string]any{"event": map[string]any{"eventtype": "enter_chat"}}})
	}
	if reason := waitStatus("error").LastError; reason != errWeComHeartbeat.Error() {
		t.Fatalf("lost heartbeat diagnosis: %s", reason)
	}
	live = subscribe("corrected")
	confirm(live)
	disabled := false
	input.Enabled = &disabled
	input.Secret = "rotated"
	save()
	select {
	case _, ok := <-live.frames:
		if ok {
			t.Fatal("socket sent a frame after being disabled")
		}
	case <-time.After(time.Second):
		t.Fatal("disabled bot kept its WebSocket")
	}
	waitStatus("disconnected")
	sealed, err := service.store.ConnectorSecret(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := cipher.Open(sealed); err != nil || string(raw) != "rotated" {
		t.Fatal("secret rotation failed after recipient discovery")
	}
}
