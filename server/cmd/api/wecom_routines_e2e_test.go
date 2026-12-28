package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/agents"
	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/business/data"
	"github.com/facetivo/facetivo/server/internal/business/documents"
	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/business/integrations"
	"github.com/facetivo/facetivo/server/internal/business/providers"
	"github.com/facetivo/facetivo/server/internal/business/reminders"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/gorilla/websocket"
)

func TestWeComRoutineThroughGroupWebSocket(t *testing.T) {
	pool := weComRoutineTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	const (
		botID       = "e2e-routine-bot"
		chatID      = "routine-group"
		sender      = "original-group-member"
		task        = "重新查询华东库存并向本群报告。"
		editRequest = "把每小时的华东库存报告改为只查上海库存。"
		editedTask  = "重新查询上海库存并向本群报告。"
		finalAnswer = "本次查询结果：上海库存 37 件。"
		recurTool   = "schedule_routine"
		listTool    = "list_routines"
		slowRequest = "等待模型回复"
		nextRequest = "继续处理下一条"
		nextAnswer  = "这条已处理。"
	)
	// Leave time for confirmation before forcing the first slot to be due.
	cron := fmt.Sprintf("%d * * * *", time.Now().UTC().Add(6*time.Minute).Minute())
	request := "按 UTC 的 " + cron + " 每小时重新查华东库存并发到本群。"
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []provider.ChatMessage
			Tools    []struct{ Function domain.ToolSpec }
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Messages) == 0 {
			t.Errorf("invalid model input: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		system := input.Messages[0]
		_, afterDatasetHeading, hasDatasets := strings.Cut(system.Content, "## Dataset SQL\n")
		datasetPrompt, documentPrompt, hasDocuments := strings.Cut(afterDatasetHeading, "## Pages\n")
		if system.Role != "system" || !hasDatasets ||
			!strings.Contains(system.Content, "- dataset_ask — ") {
			t.Error("WeCom model prompt is missing dataset instructions or tools")
		}
		if strings.Contains(datasetPrompt, "```chart") {
			t.Error("WeCom model prompt teaches charts in chat replies")
		}
		if !hasDocuments || !strings.Contains(documentPrompt, "facetivo.ask") ||
			!strings.Contains(documentPrompt, "```chart\n") || !strings.Contains(documentPrompt, "expectedRevision") {
			t.Error("WeCom model prompt is missing document edit guidance or the document chart example")
		}
		last := input.Messages[len(input.Messages)-1]
		toolIndex := func(name string) int {
			return slices.IndexFunc(input.Tools, func(tool struct{ Function domain.ToolSpec }) bool {
				return tool.Function.Name == name
			})
		}
		toolCall := func(name, arguments string) {
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":%q,"type":"function","function":{"name":%q,"arguments":%q}}]}}]}`+"\n\n", name, name, arguments)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch {
		case last.Role == "user" && last.Content == request:
			routineTool := toolIndex(recurTool)
			if routineTool < 0 {
				t.Error("live group callback was not offered the recurring tool")
			} else {
				var schema struct{ Properties map[string]json.RawMessage }
				if err := json.Unmarshal(input.Tools[routineTool].Function.Parameters, &schema); err != nil || schema.Properties["cron"] == nil {
					t.Errorf("recurring tool schema did not offer cron: %s, %v", input.Tools[routineTool].Function.Parameters, err)
				}
			}
			toolCall(recurTool, fmt.Sprintf(`{"task":%q,"cron":%q,"timeZone":"UTC"}`, task, cron))
		case last.Role == "user" && last.Content == editRequest:
			if toolIndex(listTool) < 0 || toolIndex(reminders.RoutineEditToolName) < 0 || !strings.Contains(system.Content, "If the target is unclear, ask the requester to choose") {
				t.Error("live group callback cannot find and edit an existing routine")
			}
			toolCall(listTool, "{}")
		case last.Role == "tool" && strings.HasPrefix(last.Content, "["):
			var items []reminders.Routine
			if err := json.Unmarshal([]byte(last.Content), &items); err != nil || len(items) != 1 || items[0].Task != task || items[0].Schedule.Cron != cron || items[0].ID == "" {
				t.Errorf("editing did not discover the original routine: %s, %v", last.Content, err)
				break
			}
			toolCall(reminders.RoutineEditToolName, fmt.Sprintf(`{"routineId":%q,"task":%q}`, items[0].ID, editedTask))
		case last.Role == "tool":
			var result struct{ ConfirmationCommand string }
			if err := json.Unmarshal([]byte(last.Content), &result); err != nil || result.ConfirmationCommand == "" {
				t.Errorf("proposal tool did not return a confirmation command: %s, %v", last.Content, err)
			}
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":%q}}]}`+"\n\n", "待确认。请发送 "+result.ConfirmationCommand)
		case last.Role == "user" && last.Content == editedTask:
			if toolIndex(recurTool) >= 0 || toolIndex(reminders.RoutineEditToolName) >= 0 || !slices.ContainsFunc(input.Messages, func(message provider.ChatMessage) bool {
				return message.Role == "user" && message.Content == request
			}) {
				t.Error("scheduled model turn lost the original conversation or could schedule another routine")
			}
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":%q}}]}`+"\n\n", finalAnswer)
		case last.Role == "user" && last.Content == slowRequest:
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		case last.Role == "user" && last.Content == nextRequest:
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":%q}}]}`+"\n\n", nextAnswer)
		default:
			t.Errorf("unexpected last model message: %s %q", last.Role, last.Content)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer model.Close()

	accountsRepo := accounts.NewRepo(pool)
	users := accounts.NewUserService(accountsRepo, "", true)
	actor, err := accountsRepo.Create(ctx, accounts.CreateParams{
		Username: "routine-e2e", Name: "Routine e2e owner", Role: domain.RoleOwner, Status: domain.StatusActive,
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
	providerRepo := providers.NewRepo(pool)
	p, err := providerRepo.CreateProvider(ctx, providers.Write{
		Slug: "routine-e2e", Name: "Fake model", Kind: domain.ProviderOpenAI, BaseURL: model.URL, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	groupID, agentID, connectorID := db.NewID(), db.NewID(), db.NewID()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO groups(id,name,everyone) VALUES($1,'Routine space',true)`, groupID)
	exec(`INSERT INTO agents(id,owner_id,group_id,provider_id,name,name_key,model_id)
 VALUES($1,$2,$3,$4,'{"en":"Routine"}','routine','mock')`, agentID, actor.ID, groupID, p.ID)
	connectorRepo := connectors.NewRepo(pool)
	credential, err := cipher.Seal([]byte("fixture-secret"))
	if err != nil {
		t.Fatal(err)
	}
	if err := connectorRepo.SaveConnector(ctx, domain.Connector{
		ID: connectorID, GroupID: groupID, Category: "im", Kind: "wecom", Name: "Routine bot", Enabled: true,
		IM: &domain.IMConnector{BotID: botID},
	}, credential, true); err != nil {
		t.Fatal(err)
	}
	providersService := providers.NewService(providerRepo, accountsRepo, cipher)
	groupsService := groups.New(groups.NewRepo(pool), users, accountsRepo)
	tools := tooling.NewToolRegistry(harness.HarnessTools(), data.DatasetTools(nil), documents.DocumentTools(documents.New(nil, nil, nil)))
	threads := conversations.New(store.NewRepo(pool), providersService, tools, users).WithSpaces(groupsService).
		WithAgents(agents.New(agents.NewRepo(pool), providersService, tools, users, groupsService, accountsRepo))
	conns := connectors.New(ctx, connectorRepo, cipher)
	channels := integrations.New(pool, threads, func(ctx context.Context, actorID, id string) (*domain.Connector, error) {
		return connectorRepo.Connector(ctx, id, actorID)
	}, cipher)
	manager := workspace.WithAccess(ctx, groupID, true)
	binding, err := channels.SaveBinding(manager, actor.ID, "", integrations.Binding{
		OwnerType: "agent", OwnerID: agentID, Kind: "wecom", Name: "Routine trigger", Enabled: true, ConnectionID: connectorID,
		ReplyMode: integrations.WeComReplyAssistant, Context: "fresh", Input: "{{text}}",
	})
	if err != nil {
		t.Fatal(err)
	}
	reminders := newConversationReminders(pool, threads)
	wireIntegrations(threads, conns, channels, reminders, users)
	connected, frames, send := weComRoutineTestSocket(t, ctx, cancel, botID)
	executorDone := make(chan struct{})
	go func() {
		defer close(executorDone)
		threads.RunExecutor(ctx)
	}()
	defer func() { cancel(); <-executorDone }()
	conns.Start()
	conns.StartConversationReplies(ctx, threads.ChannelFinalReply)
	reminders.Start(ctx)

	var socket *websocket.Conn
	select {
	case socket = <-connected:
	case <-ctx.Done():
		t.Fatal("WeCom bot never connected to the fixture")
	}
	callbackIn := func(reqID, room, userID, text string) {
		t.Helper()
		err := send(socket, weComRoutineTestFrame{
			Cmd: "aibot_msg_callback", Headers: map[string]string{"req_id": reqID},
			Body: map[string]any{"msgid": reqID, "aibotid": botID, "chattype": "group", "chatid": room,
				"from": map[string]string{"userid": userID}, "msgtype": "text", "text": map[string]string{"content": "@Routine bot\u2005" + text}},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	callback := func(reqID, userID, text string) {
		t.Helper()
		callbackIn(reqID, chatID, userID, text)
	}
	read := func(command, reqID string, finished bool) weComRoutineTestFrame {
		t.Helper()
		for {
			select {
			case frame := <-frames:
				if frame.Cmd != command || (reqID != "" && frame.Headers["req_id"] != reqID) {
					t.Fatalf("expected %s for %s, got %+v", command, reqID, frame)
				}
				if !finished || frame.Body["stream"].(map[string]any)["finish"] == true {
					return frame
				}
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %s for %s", command, reqID)
			}
		}
	}
	response := func(reqID string) string {
		return read("aibot_respond_msg", reqID, true).Body["stream"].(map[string]any)["content"].(string)
	}
	callback("propose", sender, request)
	proposal := response("propose")
	var routineID, originConversation, status, savedCron string
	if err := pool.QueryRowContext(ctx, `SELECT id::text,conversation_id::text,status,schedule->>'cron' FROM conversation_reminder_series`).
		Scan(&routineID, &originConversation, &status, &savedCron); err != nil {
		t.Fatal(err)
	}
	confirm := "/facetivo routine confirm " + routineID
	if status != "pending_confirmation" || savedCron != cron || !strings.Contains(proposal, confirm) {
		t.Fatalf("unexpected proposal %q, status %s, cron %q", proposal, status, savedCron)
	}
	callback("wrong-sender", "another-group-member", confirm)
	if got := response("wrong-sender"); !strings.Contains(got, "不可操作") {
		t.Fatalf("another sender could confirm the routine: %q", got)
	}
	if err := pool.QueryRowContext(ctx, `SELECT status FROM conversation_reminder_series WHERE id=$1`, routineID).Scan(&status); err != nil || status != "pending_confirmation" {
		t.Fatalf("wrong sender changed proposal status to %q: %v", status, err)
	}
	callback("right-sender", sender, confirm)
	if got := response("right-sender"); !strings.Contains(got, "已启用") {
		t.Fatalf("original sender did not activate the routine: %q", got)
	}
	var oldNextAt time.Time
	if err := pool.QueryRowContext(ctx, `SELECT next_at FROM conversation_reminder_series WHERE id=$1`, routineID).Scan(&oldNextAt); err != nil {
		t.Fatal(err)
	}
	callback("propose-edit", sender, editRequest)
	editReply := response("propose-edit")
	var editID string
	if err := pool.QueryRowContext(ctx, `SELECT id::text FROM conversation_routine_edits WHERE routine_id=$1 AND status='pending_confirmation' AND task=$2`,
		routineID, editedTask).Scan(&editID); err != nil {
		t.Fatalf("edit was not proposed: %q, %v", editReply, err)
	}
	confirmEdit := "/facetivo routine confirm-edit " + editID
	if !strings.Contains(editReply, confirmEdit) {
		t.Fatalf("edit proposal did not return the edit confirmation: %q", editReply)
	}
	callback("wrong-edit-sender", "another-group-member", confirmEdit)
	if got := response("wrong-edit-sender"); !strings.Contains(got, "不可操作") {
		t.Fatalf("another member could confirm the edit: %q", got)
	}
	callbackIn("wrong-edit-group", "another-group", sender, confirmEdit)
	if got := response("wrong-edit-group"); !strings.Contains(got, "不可操作") {
		t.Fatalf("the sender could confirm the edit in another group: %q", got)
	}
	var savedTask string
	if err := pool.QueryRowContext(ctx, `SELECT task FROM conversation_reminder_series WHERE id=$1`, routineID).Scan(&savedTask); err != nil || savedTask != task {
		t.Fatalf("the task changed before confirmation: %q, %v", savedTask, err)
	}
	callback("confirm-edit", sender, confirmEdit)
	if got := response("confirm-edit"); !strings.Contains(got, "已更新任务内容") || !strings.Contains(got, routineID) || !strings.Contains(got, editedTask) {
		t.Fatalf("original sender could not update the routine: %q", got)
	}
	var newNextAt time.Time
	var count int
	if err := pool.QueryRowContext(ctx, `SELECT task, next_at, schedule->>'cron', (SELECT count(*) FROM conversation_reminder_series)
 FROM conversation_reminder_series WHERE id=$1`, routineID).Scan(&savedTask, &newNextAt, &savedCron, &count); err != nil ||
		savedTask != editedTask || !newNextAt.Equal(oldNextAt) || savedCron != cron || count != 1 {
		t.Fatalf("edit changed more than the task: %q, %s, %q, %d, %v", savedTask, newNextAt, savedCron, count, err)
	}
	// An occurrence is only materialized within its due minute. Keep the forced slot away from the boundary.
	due := time.Now().Add(2 * time.Second)
	if due.Second() >= 58 {
		due = due.Truncate(time.Minute).Add(time.Minute)
	}
	exec(`UPDATE conversation_reminder_series SET next_at=$2 WHERE id=$1 AND status='active'`, routineID, due)
	push := read("aibot_send_msg", "", false)
	if push.Body["chatid"] != chatID || push.Body["chat_type"] != float64(2) ||
		push.Body["markdown"].(map[string]any)["content"] != finalAnswer {
		t.Fatalf("wrong proactive group delivery: %+v", push)
	}
	var turnID, scheduledConversation, turnConversation string
	if err := pool.QueryRowContext(ctx, `SELECT t.id::text,r.conversation_id::text,t.conversation_id::text FROM conversation_reminders r
 JOIN conversation_turns t ON t.id=r.turn_id WHERE r.routine_id=$1`, routineID).Scan(&turnID, &scheduledConversation, &turnConversation); err != nil {
		t.Fatal(err)
	}
	if push.Headers["req_id"] != turnID || scheduledConversation != originConversation || turnConversation != originConversation {
		t.Fatalf("routine did not run and send from %s: occurrence=%s turn=%s frame=%s", originConversation, scheduledConversation, turnConversation, push.Headers["req_id"])
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := pool.QueryRowContext(ctx, `SELECT status FROM connector_socket_deliveries WHERE turn_id=$1`, turnID).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status == "sent" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("proactive delivery did not record the socket acknowledgement: %s", status)
		case <-ticker.C:
		}
	}
	binding.Enabled = false
	if _, err := channels.SaveBinding(manager, actor.ID, binding.ID, binding); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRowContext(ctx, `SELECT status FROM conversation_reminder_series WHERE id=$1`, routineID).Scan(&status); err != nil || status != "active" {
		t.Fatalf("disabling the inbound trigger changed the routine to %q: %v", status, err)
	}
	binding.Enabled = true
	if _, err := channels.SaveBinding(manager, actor.ID, binding.ID, binding); err != nil {
		t.Fatal(err)
	}
	callback("cancel-routine", sender, "/facetivo routine cancel "+routineID)
	if got := response("cancel-routine"); !strings.Contains(got, "已取消") {
		t.Fatalf("original sender could not cancel the routine: %q", got)
	}

	callback("slow-reply", sender, slowRequest)
	open := read("aibot_respond_msg", "slow-reply", false).Body["stream"].(map[string]any)
	if open["finish"] != false || open["content"] != "正在处理…" {
		t.Fatalf("the blocked model did not open a processing reply: %+v", open)
	}
	callback("queued-reply", sender, nextRequest)
	callback("other-sender-stop", "another-group-member", "/facetivo stop")
	if got := response("other-sender-stop"); !strings.Contains(got, "没有你发起的") {
		t.Fatalf("another sender could stop the waiting turn: %q", got)
	}
	callbackIn("other-group-stop", "another-group", sender, "/facetivo stop")
	if got := response("other-group-stop"); !strings.Contains(got, "没有你发起的") {
		t.Fatalf("a stop in another group affected the waiting turn: %q", got)
	}
	callback("owner-stop", sender, "/facetivo stop")
	want := map[string]string{
		"owner-stop":   "已请求停止",
		"slow-reply":   "已停止处理这条消息。",
		"queued-reply": nextAnswer,
	}
	for len(want) > 0 {
		frame := read("aibot_respond_msg", "", true)
		id := frame.Headers["req_id"]
		stream := frame.Body["stream"].(map[string]any)
		body := stream["content"].(string)
		if want[id] == "" || !strings.Contains(body, want[id]) {
			t.Fatalf("unexpected final WeCom reply for %s: %q", id, body)
		}
		if id == "slow-reply" && stream["id"] != open["id"] {
			t.Fatalf("cancellation did not close the original reply: %+v", stream)
		}
		delete(want, id)
	}
	if err := pool.QueryRowContext(ctx, `SELECT status FROM conversation_turns WHERE source->>'eventId'='slow-reply'`).Scan(&status); err != nil || status != "cancelled" {
		t.Fatalf("stopped turn has status %q: %v", status, err)
	}
	callback("idle-stop", sender, "/facetivo stop")
	if got := response("idle-stop"); !strings.Contains(got, "没有你发起的") {
		t.Fatalf("idle stop reported a cancellation: %q", got)
	}
}

func weComRoutineTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("INTEGRATION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set INTEGRATION_TEST_DATABASE_URL to run WeCom integration tests")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || !strings.Contains(parsed.Path, "_test_") {
		t.Fatal("WeCom integration tests require an isolated test database")
	}
	ctx := context.Background()
	root, err := db.Open(ctx, dsn, 1)
	if err != nil {
		t.Fatal(err)
	}
	schema := "wecom_routine_e2e_" + strings.ReplaceAll(db.NewID(), "-", "")
	t.Cleanup(func() {
		_, _ = root.ExecContext(ctx, `DROP SCHEMA IF EXISTS `+schema+` CASCADE`)
		_ = root.Close()
	})
	if _, err := root.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	if err := db.Migrate(ctx, parsed.String()); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, parsed.String(), 12)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	return pool
}

type weComRoutineTestFrame struct {
	Cmd     string            `json:"cmd,omitempty"`
	Headers map[string]string `json:"headers"`
	Body    map[string]any    `json:"body,omitempty"`
	ErrCode *int              `json:"errcode,omitempty"`
}

func weComRoutineTestSocket(t *testing.T, ctx context.Context, cancel context.CancelFunc, botID string) (<-chan *websocket.Conn, <-chan weComRoutineTestFrame, func(*websocket.Conn, weComRoutineTestFrame) error) {
	t.Helper()
	connected := make(chan *websocket.Conn, 1)
	frames := make(chan weComRoutineTestFrame, 16)
	done := make(chan struct{})
	var writes sync.Mutex
	var accepted atomic.Bool
	send := func(conn *websocket.Conn, frame weComRoutineTestFrame) error {
		writes.Lock()
		defer writes.Unlock()
		return conn.WriteJSON(frame)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !accepted.CompareAndSwap(false, true) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		defer close(done)
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		var auth weComRoutineTestFrame
		if err := conn.ReadJSON(&auth); err != nil || auth.Cmd != "aibot_subscribe" || auth.Body["bot_id"] != botID {
			t.Errorf("bad WeCom subscription: %s, %v", auth.Cmd, err)
			return
		}
		if err := send(conn, weComRoutineTestFrame{Headers: auth.Headers, ErrCode: new(int)}); err != nil {
			t.Error(err)
			return
		}
		connected <- conn
		for {
			var frame weComRoutineTestFrame
			if err := conn.ReadJSON(&frame); err != nil {
				return
			}
			if err := send(conn, weComRoutineTestFrame{Headers: frame.Headers, ErrCode: new(int)}); err != nil {
				return
			}
			if frame.Cmd != "ping" {
				select {
				case frames <- frame:
				case <-ctx.Done():
					return
				}
			}
		}
	}))
	previous := websocket.DefaultDialer
	dialer := *previous
	dialer.Proxy = nil
	dialer.NetDialContext = func(_ context.Context, _, address string) (net.Conn, error) {
		return nil, fmt.Errorf("unexpected plain WebSocket address %s", address)
	}
	dialer.NetDialTLSContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "openws.work.weixin.qq.com:443" {
			return nil, fmt.Errorf("unexpected WebSocket address %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	websocket.DefaultDialer = &dialer
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
		}
		server.Close()
		websocket.DefaultDialer = previous
	})
	return connected, frames, send
}
