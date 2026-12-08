package connectors

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/business/reminders"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/schedule"
)

func TestWeComConversationKeepsItsRouteAndRecordsEachInboundSender(t *testing.T) {
	ctx := context.Background()
	pool := connectorTestPool(t, 4)
	actor, err := accounts.NewRepo(pool).Create(ctx, accounts.CreateParams{
		Username: "route-owner", Name: "Route owner", Role: domain.RoleOwner, Status: domain.StatusActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	peer := WeComConversationPeer{
		BindingID: platformdb.NewID(), ActorID: actor.ID, AgentID: platformdb.NewID(), ConnectorID: platformdb.NewID(),
		BotID: "fixture-bot", ChatType: "group", ChatID: "original-room", SenderID: "original-sender",
	}
	provider, conversation := platformdb.NewID(), platformdb.NewID()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO providers(id,slug,name,base_url) VALUES($1,'route','Test provider','http://127.0.0.1:1')`, provider)
	exec(`INSERT INTO agents(id,owner_id,provider_id,name,name_key,model_id) VALUES($1,$2,$3,'{"en":"Agent"}','agent','test')`,
		peer.AgentID, peer.ActorID, provider)
	exec(`INSERT INTO conversations(id,created_by,provider_id,title,model_id,agent_id,channel_private) VALUES($1,$2,$3,'Private','test',$4,true)`,
		conversation, peer.ActorID, provider, peer.AgentID)
	repo := NewRepo(pool)
	if err := repo.SaveConnector(ctx, domain.Connector{
		ID: peer.ConnectorID, OwnerID: actor.ID, Category: "im", Kind: "wecom", Name: "Fixture", Enabled: true,
		IM: &domain.IMConnector{BotID: peer.BotID},
	}, []byte("sealed"), true); err != nil {
		t.Fatal(err)
	}
	connector, err := repo.Connector(ctx, peer.ConnectorID, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, room := range []string{peer.ChatID, "other-room"} {
		if err := repo.RememberDestination(ctx, peer.ConnectorID, connector.UpdatedAt, peer.ChatType, room); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO integration_bindings(id,created_by,owner_type,owner_id,kind,name,enabled,connection_id,config)
		VALUES($1,$2,'agent',$3,'wecom','Test binding',true,$4,'{"replyMode":"assistant","allowRecurringReminders":true}')`,
		peer.BindingID, peer.ActorID, peer.AgentID, peer.ConnectorID)

	conversations := store.NewRepo(pool)
	submit := func(p WeComConversationPeer, event string) (Inbound, *domain.Turn) {
		t.Helper()
		in := Inbound{ConnectorID: p.ConnectorID, OwnerID: p.ActorID, BotID: p.BotID, ChatType: p.ChatType, ChatID: p.ChatID,
			UserID: p.SenderID, MsgID: event, revision: connector.UpdatedAt}
		turn, _, err := conversations.SubmitChannelInbound(ctx, conversation, actor.ID, "fixture:"+event, "Schedule a report.", "en", "",
			domain.TurnSource{Kind: "wecom", BindingID: p.BindingID, ConnectorID: p.ConnectorID, ChatType: p.ChatType,
				PeerKey: domain.WeComPeerKey(p.ChatType, p.ChatID), EventID: event}, "")
		if err != nil {
			t.Fatal(err)
		}
		return in, turn
	}
	finish := func(turn *domain.Turn) {
		t.Helper()
		if err := conversations.FinishTurn(ctx, turn, domain.TurnCompleted, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	service := New(ctx, repo, nil)
	tasks := &reminders.Service{}
	in, origin := submit(peer, "first")
	fenced := store.WithTurnLease(ctx, origin)
	call, err := conversations.RecordToolCall(fenced, conversation, "schedule_routine", "{}")
	if err != nil {
		t.Fatal(err)
	}
	task := reminders.Reminder{ConversationID: conversation, OriginTurnID: origin.ID, ToolCallID: call.ID, Task: "Report the new total"}
	spec := schedule.Spec{Mode: "cron", Timezone: "UTC", Cron: "0 9 * * *"}
	if _, err := service.ProposeRoutineInWeComConversation(fenced, tasks, peer, task, spec); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("task admission without an existing route: %v", err)
	}
	stale := in
	stale.revision = stale.revision.Add(-time.Second)
	if err := service.BindWeComConversation(ctx, stale, peer, origin); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("stale socket revision bound a route: %v", err)
	}
	wrongEvent := in
	wrongEvent.MsgID = "wrong-event"
	if err := service.BindWeComConversation(ctx, wrongEvent, peer, origin); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("wrong inbound event bound a route: %v", err)
	}
	for range 2 {
		if err := service.BindWeComConversation(ctx, in, peer, origin); err != nil {
			t.Fatal(err)
		}
	}
	otherSender := peer
	otherSender.SenderID = "other-sender"
	if _, err := service.ProposeRoutineInWeComConversation(fenced, tasks, otherSender, task, spec); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("another sender reused the original sender's tool call: %v", err)
	}
	id, err := service.ProposeRoutineInWeComConversation(fenced, tasks, peer, task, spec)
	if err != nil {
		t.Fatal(err)
	}
	finish(origin)
	otherInbound, otherTurn := submit(otherSender, "second")
	if err := service.BindWeComConversation(ctx, otherInbound, otherSender, otherTurn); err != nil {
		t.Fatalf("another sender could not use the continuing conversation: %v", err)
	}
	if _, err := service.ManageRoutineInWeComConversation(ctx, tasks, otherSender, "confirm", id); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("another sender confirmed the original routine: %v", err)
	}
	if routine, err := service.ManageRoutineInWeComConversation(ctx, tasks, peer, "confirm", id); err != nil || routine.Status != "active" {
		t.Fatalf("original sender could not confirm: %+v %v", routine, err)
	}
	finish(otherTurn)
	otherRoom := peer
	otherRoom.ChatID = "other-room"
	roomInbound, roomTurn := submit(otherRoom, "third")
	if err := service.BindWeComConversation(ctx, roomInbound, otherRoom, roomTurn); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("a different room replaced the conversation route: %v", err)
	}

	var storedRoom, firstSender, secondSender string
	if err := pool.QueryRowContext(ctx, `SELECT r.peer_id,first.sender_id,second.sender_id FROM conversation_channel_routes r
		JOIN conversation_channel_participants first ON first.turn_id=$2
		JOIN conversation_channel_participants second ON second.turn_id=$3 WHERE r.conversation_id=$1`, conversation, origin.ID, otherTurn.ID).
		Scan(&storedRoom, &firstSender, &secondSender); err != nil || storedRoom != peer.ChatID ||
		firstSender != peer.SenderID || secondSender != otherSender.SenderID {
		t.Fatalf("stored route or senders changed: %q %q %q %v", storedRoom, firstSender, secondSender, err)
	}
}
