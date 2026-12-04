package connectors

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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

func TestWeComCredentialProbe(t *testing.T) {
	ctx := context.Background()
	pool := connectorTestPool(t, 3)
	repo := NewRepo(pool)
	owner, err := accounts.NewRepo(pool).Create(ctx, accounts.CreateParams{Username: "probe-manager", Name: "Probe manager", Role: domain.RoleOwner, Status: domain.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	key, err := secret.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	vault, err := secret.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	started, allow := make(chan struct{}), make(chan struct{})
	var subscriptions atomic.Int64
	var callbacks atomic.Int64
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.Close()
		var request wecomFrame
		if err := ws.ReadJSON(&request); err != nil || request.Cmd != "aibot_subscribe" || request.Headers.ReqID == "" {
			t.Errorf("invalid subscribe envelope: %v", err)
			return
		}
		body, ok := request.Body.(map[string]any)
		if !ok || body["bot_id"] != "probe" {
			t.Error("wrong bot")
			return
		}
		subscriptions.Add(1)
		code := 0
		switch body["secret"] {
		case "rejected":
			code = 853000
		case "refused":
			code = 45009
		case "hold":
			close(started)
			select {
			case <-allow:
			case <-time.After(5 * time.Second):
				return
			}
		case "timeout":
			var frame wecomFrame
			if err := ws.ReadJSON(&frame); err == nil {
				t.Error("test sent a data frame")
			}
			return
		case "good":
		default:
			t.Error("wrong secret")
			return
		}
		// Ignore unrelated callbacks and responses; only the correlated ACK is evidence.
		_ = ws.WriteJSON(wecomFrame{Cmd: "aibot_msg_callback", Headers: request.Headers})
		stale := wecomFrame{ErrCode: new(int)}
		stale.Headers.ReqID = "not-this-subscription"
		_ = ws.WriteJSON(stale)
		_ = ws.WriteJSON(wecomFrame{Headers: request.Headers, ErrCode: &code, ErrMsg: "private vendor diagnostic including the secret"})
		var outgoing wecomFrame
		if err := ws.ReadJSON(&outgoing); err == nil {
			t.Errorf("probe sent an extra %s frame", outgoing.Cmd)
		}
	}))
	defer peer.Close()
	service := New(ctx, repo, vault)
	service.socketURL = "ws" + strings.TrimPrefix(peer.URL, "http")
	service.OnMessage(func(context.Context, Inbound, Reply) error { callbacks.Add(1); return nil })
	check := func(ctx context.Context, id, credential, want string) {
		t.Helper()
		status, err := service.TestWeCom(ctx, owner, id, WeComTestInput{BotID: "probe", Secret: credential})
		switch want {
		case "verified", "connected":
			if err != nil || status != want {
				t.Fatalf("expected %s, got %s, %v", want, status, err)
			}
		default:
			var e *httpx.Error
			if !errors.As(err, &e) || e.Code != want || strings.Contains(err.Error(), "private vendor") {
				t.Fatalf("expected %s, got %s, %v", want, status, err)
			}
		}
	}
	check(ctx, "", "", "validation_failed")
	group := db.NewID()
	check(workspace.WithAccess(ctx, group, false), "", "good", "forbidden")
	check(ctx, "", "good", "verified")
	check(ctx, "", "rejected", "wecom_auth_rejected")
	check(ctx, "", "refused", "wecom_subscription_rejected")
	fast, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	check(fast, "", "timeout", "wecom_test_unavailable")
	cancel()
	result := make(chan error, 1)
	go func() {
		_, err := service.TestWeCom(ctx, owner, "", WeComTestInput{BotID: "probe", Secret: "hold"})
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("test did not subscribe")
	}
	check(ctx, "", "good", "wecom_bot_in_use")
	close(allow)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRowContext(ctx, `SELECT count(*) FROM connectors`).Scan(&count); err != nil || count != 0 || callbacks.Load() != 0 || subscriptions.Load() != 5 {
		t.Fatalf("probe persisted or routed: %d connectors, %d callbacks, %d subscriptions, %v", count, callbacks.Load(), subscriptions.Load(), err)
	}
	if _, err := pool.ExecContext(ctx, `INSERT INTO groups(id,name) VALUES($1,'Probe')`, group); err != nil {
		t.Fatal(err)
	}
	scope := workspace.WithAccess(ctx, group, true)
	id := db.NewID()
	settings := domain.Connector{ID: id, GroupID: group, Category: "im", Kind: "wecom", Name: "Saved bot", IM: &domain.IMConnector{BotID: "probe"}}
	sealed, err := vault.Seal([]byte("good"))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveConnector(scope, settings, sealed, true); err != nil {
		t.Fatal(err)
	}
	check(ctx, "", "good", "wecom_bot_in_use")
	check(ctx, id, "", "not_found")
	check(scope, id, "", "verified")
	check(workspace.WithAccess(ctx, group, false), id, "", "forbidden")
	changed := func(status string) {
		if _, err := pool.ExecContext(ctx, `UPDATE connectors SET enabled=true,status=$2 WHERE id=$1`, id, status); err != nil {
			t.Fatal(err)
		}
	}
	changed("invalid_credentials")
	check(scope, id, "good", "verified")
	changed("replaced")
	check(scope, id, "good", "wecom_session_replaced")
	changed("connected")
	// A status left behind by a dead instance is not proof of a live session.
	check(scope, id, "", "wecom_disable_before_test")
	release, ok, err := repo.ConnectorLease(ctx, id, wecomBotLease("probe"))
	if err != nil || !ok {
		t.Fatalf("worker lease: %v", err)
	}
	defer release()
	check(scope, id, "", "connected")
	check(scope, id, "good", "connected")
	check(scope, id, "rejected", "wecom_disable_before_test")
	if subscriptions.Load() != 7 {
		t.Fatalf("probes displaced an existing worker: %d subscriptions", subscriptions.Load())
	}
}
