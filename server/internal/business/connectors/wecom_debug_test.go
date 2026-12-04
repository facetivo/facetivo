package connectors

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
)

func TestWeComDebugCommandNamespace(t *testing.T) {
	for _, text := range []string{
		"/debug stop",
		"/facetivo debugger stop",
		"/facetivo help",
		"How do I use /facetivo debug stop?",
	} {
		if _, recognized, _ := parseDebugCommand(text); recognized {
			t.Errorf("regular message %q was handled as platform debugging", text)
		}
	}
	if _, recognized, err := parseDebugCommand("/facetivo debug"); !recognized || err == nil {
		t.Fatal("the command without arguments should request usage help")
	}
	if cmd, recognized, err := parseDebugCommand(" /facetivo debug stop "); !recognized || err != nil || !cmd.stop {
		t.Fatalf("stop command was not parsed: %+v %v %v", cmd, recognized, err)
	}
}

func TestWeComDebugAuthorizesOneChatUntilRevoked(t *testing.T) {
	ctx := context.Background()
	pool := connectorTestPool(t, 4)
	accountsRepo := accounts.NewRepo(pool)
	user := func(name string) *domain.User {
		t.Helper()
		actor, err := accountsRepo.Create(ctx, accounts.CreateParams{Username: name, Name: name, Role: domain.RoleMember, Status: domain.StatusActive})
		if err != nil {
			t.Fatal(err)
		}
		return actor
	}
	owner, other := user("debug-manager"), user("another-manager")
	group := db.NewID()
	if _, err := pool.ExecContext(ctx, `INSERT INTO groups(id,name) VALUES($1,'Debug team')`, group); err != nil {
		t.Fatal(err)
	}
	ctx = workspace.WithAccess(ctx, group, true)
	repo := NewRepo(pool)
	issuer := New(ctx, repo, nil)
	socket := New(ctx, NewRepo(pool), nil)
	c := domain.Connector{ID: db.NewID(), GroupID: group, Category: "im", Kind: "wecom", Name: "Debug bot", Enabled: true,
		IM: &domain.IMConnector{BotID: "debug-fixture", AllowedChats: []string{"room", "other-room"}}}
	if err := repo.SaveConnector(ctx, c, []byte("fixture"), true); err != nil {
		t.Fatal(err)
	}
	created, err := issuer.StartWeComDebug(ctx, owner, c.ID, WeComDebugInput{Duration: 15})
	if err != nil {
		t.Fatal(err)
	}
	command, recognized, err := parseDebugCommand(created.Command)
	if !strings.HasPrefix(created.Command, "/facetivo debug ") || !recognized || err != nil || command.token == "" {
		t.Fatal("generated command must use the platform namespace and carry a valid token")
	}
	if _, err := issuer.WeComDebug(workspace.WithAccess(ctx, group, false), owner, c.ID, created.ID, ""); err == nil {
		t.Fatal("ordinary member read a grant")
	}
	if _, err := issuer.WeComDebug(ctx, other, c.ID, created.ID, ""); err == nil {
		t.Fatal("another manager read a grant they did not create")
	}
	current, err := repo.Connector(ctx, c.ID, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	reply := func(_ context.Context, content string, finish bool) error {
		if !finish || strings.Contains(content, command.token) {
			t.Fatal("invalid command response")
		}
		return nil
	}
	in := Inbound{ConnectorID: c.ID, GroupID: group, ChatType: "group", ChatID: "room", UserID: "member-a", revision: current.UpdatedAt,
		Content: strings.Replace(created.Command, "--no-history --ttl=15m", "--history --ttl=10m", 1)}
	if !socket.handleDebugCommand(ctx, in, reply) {
		t.Fatal("debug command went to the Agent")
	}
	grant, err := issuer.WeComDebug(ctx, owner, c.ID, created.ID, "")
	if err != nil || grant.Status != "active" || !grant.IncludeHistory || grant.Duration != 10 || grant.ChatID != "room" || grant.Command != "" {
		t.Fatalf("grant did not reflect the user's options: %+v %v", grant, err)
	}
	in.ChatID = "other-room"
	if !socket.handleDebugCommand(ctx, in, reply) {
		t.Fatal("consumed command was forwarded")
	}
	in.MsgID, in.ReqID, in.Content = "other-message", "outside-request", "Other room input"
	outside := socket.beginWeComTrace(ctx, in, "outside-stream")
	if outside != ctx {
		t.Fatal("other room was traced")
	}
	in.ChatID, in.MsgID, in.ReqID, in.Content = "room", "message", "request", "Scoped text"
	trace := socket.beginWeComTrace(ctx, in, "stream")
	DebugWeComEvent(trace, WeComDebugEvent{Stage: "stream_finish", Outcome: "rejected", VendorCode: 40097})
	grant, err = issuer.WeComDebug(ctx, owner, c.ID, created.ID, "")
	if err != nil || grant.ChatID != "room" || len(grant.Items) != 1 {
		t.Fatalf("unexpected traces: %+v %v", grant, err)
	}
	got := grant.Items[0]
	if got.Input != "Scoped text" || got.RequestID != "request" || got.StreamID != "stream" || len(got.Events) != 1 || got.Events[0].VendorCode != 40097 {
		t.Fatalf("incomplete diagnostics: %+v", got)
	}
	in.Content, in.UserID = "/facetivo debug stop", "another-member"
	if !socket.handleDebugCommand(ctx, in, reply) {
		t.Fatal("revocation command went to the Agent")
	}
	grant, err = issuer.WeComDebug(ctx, owner, c.ID, created.ID, "")
	if err != nil || grant.Status != "revoked" || grant.ChatID != "" || len(grant.Items) != 0 {
		t.Fatalf("member's revocation did not hide the grant: %+v %v", grant, err)
	}
	next, err := issuer.StartWeComDebug(ctx, owner, c.ID, WeComDebugInput{Duration: 1})
	if err != nil {
		t.Fatal(err)
	}
	in.Content = next.Command
	if _, err := pool.ExecContext(ctx, `UPDATE wecom_debug_sessions SET challenge_expires_at=now()-interval '1 second' WHERE id=$1`, next.ID); err != nil {
		t.Fatal(err)
	}
	cmd, _, _ := parseDebugCommand(in.Content)
	if _, _, err := repo.authorizeDebug(ctx, in, domain.WeComPeerKey(in.ChatType, in.ChatID), cmd); err != sql.ErrNoRows {
		t.Fatalf("expired token authorized: %v", err)
	}
}
