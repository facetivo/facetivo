package integrations

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
)

type integrationRunner struct {
	submitted []conversations.IntegrationTurnInput
}

type recoveringScheduleRunner struct {
	integrationRunner
	turn *domain.Turn
}

func (r *recoveringScheduleRunner) StartIntegration(_ context.Context, _ string, in conversations.IntegrationTurnInput) (*conversations.TurnSubmission, error) {
	r.submitted = append(r.submitted, in)
	return &conversations.TurnSubmission{Turn: r.turn}, nil
}

func (r *integrationRunner) CheckIntegrationTarget(context.Context, string, string, string, string) error {
	return nil
}
func (r *integrationRunner) StartIntegration(_ context.Context, _ string, in conversations.IntegrationTurnInput) (*conversations.TurnSubmission, error) {
	r.submitted = append(r.submitted, in)
	return nil, httpx.NewError(http.StatusUnprocessableEntity, "fake_rejection", "Test endpoint accepted. Downstream target refused.")
}
func (r *integrationRunner) IntegrationRun(context.Context, string, string) (*conversations.IntegrationTurnDetail, error) {
	return nil, errors.New("unexpected turn lookup")
}

func integrationTestPool(t *testing.T) (*sql.DB, string) {
	t.Helper()
	base := os.Getenv("INTEGRATION_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set INTEGRATION_TEST_DATABASE_URL to run integrations PostgreSQL regression")
	}
	dsn, err := url.Parse(base)
	if err != nil || !strings.Contains(dsn.Path, "_test_") {
		t.Fatal("test requires an isolated database")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, base, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	schema := "integration_test_" + strings.ReplaceAll(db.NewID(), "-", "")
	if _, err = pool.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`) })
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	if err := db.Migrate(ctx, dsn.String()); err != nil {
		t.Fatal(err)
	}
	tenant, err := db.Open(ctx, dsn.String(), 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenant.Close() })
	return tenant, dsn.String()
}

func TestScheduleRecoversTurnReceiptBeforeAdvancingQueue(t *testing.T) {
	pool, _ := integrationTestPool(t)
	ctx := context.Background()
	actor, err := accounts.NewRepo(pool).Create(ctx, accountsParams("schedule-recovery"))
	if err != nil {
		t.Fatal(err)
	}
	turn := &domain.Turn{ID: db.NewID(), ConversationID: db.NewID()}
	runner := &recoveringScheduleRunner{turn: turn}
	svc := New(pool, runner, nil, nil)
	at := time.Now().UTC().Add(-time.Minute)
	binding, err := svc.SaveBinding(ctx, actor.ID, "", Binding{OwnerID: db.NewID(), OwnerType: "agent", Kind: "schedule",
		Context: "continuous", Name: "Recover receipt", Enabled: true, Schedule: &Schedule{Mode: "once", RunAt: &at, Timezone: "UTC"}})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	first, err := newRun(ctx, pool, binding, Event{EventID: "first", Payload: scheduledPayload(at)}, "schedule:first", false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := newRun(ctx, pool, binding, Event{EventID: "second", Payload: scheduledPayload(at.Add(time.Minute))}, "schedule:second", false)
	if err != nil {
		t.Fatal(err)
	}
	// The turn was accepted, but the worker stopped before attaching its receipt to the run.
	provider, input := db.NewID(), db.NewID()
	exec(`INSERT INTO providers(id,slug,name,base_url) VALUES($1,'schedule-recovery','Test provider','http://127.0.0.1:1')`, provider)
	exec(`INSERT INTO conversations(id,created_by,provider_id,title,model_id) VALUES($1,$2,$3,'Scheduled chat','offline')`, turn.ConversationID, actor.ID, provider)
	exec(`INSERT INTO messages(id,conversation_id,role,content,seq) VALUES($1,$2,'user','Scheduled input',1)`, input, turn.ConversationID)
	exec(`INSERT INTO conversation_turns(id,conversation_id,user_message_id,client_message_id,actor_id,status,source)
 VALUES($1,$2,$3,$4,$5,'queued',jsonb_build_object('kind','schedule','bindingId',$6::text,'eventId',$4::text))`,
		turn.ID, turn.ConversationID, input, first.ID, actor.ID, binding.ID)
	exec(`UPDATE integration_runs SET created_at=now()-interval '1 minute',available_at=now()-interval '1 second' WHERE id=$1`, first.ID)
	if found, err := svc.submitNext(ctx); err != nil || !found || len(runner.submitted) != 1 || runner.submitted[0].EventID != first.ID {
		t.Fatalf("worker did not recover the first run: %t %v %+v", found, err, runner.submitted)
	}
	if found, err := svc.submitNext(ctx); err != nil || found {
		t.Fatalf("worker passed the still-active turn: %t %v", found, err)
	}
	turnRepo := store.NewRepo(pool)
	if _, err := turnRepo.CancelTurn(ctx, turn); err != nil {
		t.Fatal(err)
	}
	if found, err := svc.submitNext(ctx); err != nil || !found || len(runner.submitted) != 2 || runner.submitted[1].EventID != second.ID {
		t.Fatalf("worker did not advance to the second run: %t %v %+v", found, err, runner.submitted)
	}
}

func TestPostgresScheduleAndSignedWebhooks(t *testing.T) {
	ctx := context.Background()
	tenant, dsn := integrationTestPool(t)
	users := accounts.NewRepo(tenant)
	owner, err := users.Create(ctx, accountsParams("operator"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := users.Create(ctx, accountsParams("other"))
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
	runner := &integrationRunner{}
	svc := New(tenant, runner, nil, cipher)
	endpoint, plain, err := svc.CreateEndpoint(ctx, owner.ID, "Inventory")
	if err != nil {
		t.Fatal(err)
	}
	hook, err := svc.SaveBinding(ctx, owner.ID, "", Binding{OwnerID: db.NewID(), OwnerType: "agent", Kind: "webhook", Name: "Pick shipped",
		ConnectionID: endpoint.ID, Enabled: true, Condition: &Condition{Field: "type", Equals: json.RawMessage(`"order.shipped"`)}, Input: "Inspect {{region}}."})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteBinding(ctx, other.ID, hook.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("foreign actor accessed binding: %v", err)
	}
	push := func(body string) (Receipt, error) {
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		signed := hex.EncodeToString(signWebhook([]byte(body), stamp, []byte(plain)))
		return svc.AcceptWebhook(ctx, endpoint.ID, stamp, signed, []byte(body))
	}
	accepted := `{"eventId":"one","payload":{"type":"order.shipped","region":"east"}}`
	r1, err := push(accepted)
	if err != nil || len(r1.Runs) != 1 {
		t.Fatalf("receive %+v %v", r1, err)
	}
	r2, err := push(`{"payload": {"region":"east","type":"order.shipped"},"eventId":"one"}`)
	if err != nil || len(r2.Runs) != 1 || r1.Runs[0] != r2.Runs[0] {
		t.Fatalf("replay %+v %v", r2, err)
	}
	if _, err := push(`{"eventId":"one","payload":{"type":"order.shipped","region":"west"}}`); err == nil {
		t.Fatal("different payload reused event ID")
	}
	r3, err := push(`{"eventId":"two","payload":{"type":"order.draft"}}`)
	if err != nil || len(r3.Skipped) != 1 || len(r3.Runs) != 0 {
		t.Fatalf("skipped %+v %v", r3, err)
	}
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	if _, err := svc.AcceptWebhook(ctx, endpoint.ID, stamp, strings.Repeat("0", 64), []byte(accepted)); err == nil {
		t.Fatal("accepted wrong signature")
	}
	at := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	one, err := svc.SaveBinding(ctx, owner.ID, "", Binding{OwnerID: db.NewID(), OwnerType: "agent", Kind: "schedule", Name: "One shot",
		Schedule: &Schedule{Mode: "once", RunAt: &at, Timezone: "Asia/Shanghai"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.scheduleDue(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := svc.scheduleDue(ctx, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	onceRun, err := svc.TestBinding(ctx, owner.ID, one.ID, nil)
	if err != nil || !strings.Contains(string(onceRun.Payload), at.Format(time.RFC3339)) {
		t.Fatalf("test run %+v %v", onceRun, err)
	}
	// A new process sees the previously committed jobs and original one-off time.
	svc = New(tenant, runner, nil, cipher)
	for i := 0; i < 3; i++ {
		found, err := svc.submitNext(ctx)
		if err != nil || !found {
			t.Fatalf("worker claimed %v %v", found, err)
		}
	}
	if found, err := svc.submitNext(ctx); err != nil || found {
		t.Fatalf("duplicate job found %v %v", found, err)
	}
	info, err := svc.GetRun(ctx, owner.ID, r1.Runs[0])
	if err != nil || info.Status != "failed" || info.Input != "Inspect east." || info.CanRetry {
		t.Fatalf("run %+v %v", info, err)
	}
	index, err := svc.Index(ctx, owner.ID)
	if err != nil || len(index.Runs) != 4 || len(index.Bindings) != 2 || len(index.Endpoints) != 1 {
		t.Fatalf("index %+v %v", index, err)
	}
	for _, run := range runner.submitted {
		if run.BindingID == one.ID && !strings.Contains(run.Content, at.Format(time.RFC3339)) {
			t.Errorf("wrong scheduledAt %s", run.Content)
		}
	}

	t.Run("independent workers claim each recurring slot once", func(t *testing.T) {
		anotherPool, err := db.Open(ctx, dsn, 3)
		if err != nil {
			t.Fatal(err)
		}
		defer anotherPool.Close()
		otherWorker := New(anotherPool, runner, nil, cipher)
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		event := []byte(`{"eventId":"parallel","payload":{"type":"order.shipped","region":"east"}}`)
		signature := hex.EncodeToString(signWebhook(event, stamp, []byte(plain)))
		results := make(chan Receipt, 2)
		var webhookWorkers sync.WaitGroup
		for _, service := range []*Service{svc, otherWorker} {
			webhookWorkers.Go(func() {
				receipt, err := service.AcceptWebhook(ctx, endpoint.ID, stamp, signature, event)
				if err != nil {
					t.Errorf("concurrent Webhook failed: %v", err)
				}
				results <- receipt
			})
		}
		webhookWorkers.Wait()
		first, second := <-results, <-results
		if len(first.Runs) != 1 || len(second.Runs) != 1 || first.Runs[0] != second.Runs[0] {
			t.Fatalf("concurrent Webhook produced different receipts: %+v %+v", first, second)
		}
		for _, c := range []struct {
			name, cron string
		}{{"weekly", "30 9 * * 3,5"}, {"monthly", "30 9 15 * *"}} {
			b, err := svc.SaveBinding(ctx, owner.ID, "", Binding{OwnerID: db.NewID(), OwnerType: "agent", Enabled: true,
				Kind: "schedule", Name: c.name, Schedule: &Schedule{Mode: "cron", Cron: c.cron, Timezone: "Asia/Shanghai"}})
			if err != nil || len(b.NextRuns) == 0 {
				t.Fatalf("create schedule %+v %v", b, err)
			}
			when := b.NextRuns[0]
			if err := svc.scheduleDue(ctx, when.Add(-time.Second)); err != nil {
				t.Fatal(err)
			}
			var before int
			if err := tenant.QueryRowContext(ctx, `SELECT count(*) FROM integration_runs WHERE binding_id=$1`, b.ID).Scan(&before); err != nil || before != 0 {
				t.Fatalf("%s ran early: %d %v", c.name, before, err)
			}
			triggerBoth := func(now time.Time) {
				t.Helper()
				var wait sync.WaitGroup
				for _, service := range []*Service{svc, otherWorker} {
					wait.Go(func() {
						if err := service.scheduleDue(ctx, now); err != nil {
							t.Errorf("recurring poll failed: %v", err)
						}
					})
				}
				wait.Wait()
			}
			triggerBoth(when.Add(12 * time.Second))
			triggerBoth(when.Add(40 * time.Second))
			var count, minutes int
			if err := tenant.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE payload->>'scheduledAt'=$2)
 FROM integration_runs WHERE binding_id=$1`, b.ID, when.Format(time.RFC3339)).Scan(&count, &minutes); err != nil || count != 1 || minutes != 1 {
				t.Fatalf("%s slot dedupe: count=%d scheduled=%d err=%v", c.name, count, minutes, err)
			}
			var next time.Time
			if err := tenant.QueryRowContext(ctx, `SELECT next_at FROM integration_bindings WHERE id=$1`, b.ID).Scan(&next); err != nil || !next.After(when) {
				t.Fatalf("%s restart did not advance the cursor: %v %v", c.name, next, err)
			}
		}
	})

	t.Run("inbound triggers use an Agent with a supported mode", func(t *testing.T) {
		for _, binding := range []Binding{
			{OwnerID: hook.OwnerID, OwnerType: "conversation", Kind: "webhook"},
			{OwnerID: hook.OwnerID, OwnerType: "agent", Kind: "webhook", Context: "external"},
			{OwnerID: hook.OwnerID, OwnerType: "agent", Kind: "schedule", Context: "checkpoint", CheckpointID: db.NewID()},
		} {
			binding.Name = "Unsupported mode"
			_, err := svc.SaveBinding(ctx, owner.ID, "", binding)
			var api *httpx.Error
			if !errors.As(err, &api) || api.Status != http.StatusUnprocessableEntity ||
				(api.Fields["ownerId"] == "" && api.Fields["context"] == "") {
				t.Fatalf("unsupported trigger was accepted: %+v, %v", binding, err)
			}
		}
	})
}

func TestPostgresTriggerVariablesComeFromTheSource(t *testing.T) {
	ctx := context.Background()
	tenant, _ := integrationTestPool(t)
	owner, err := accounts.NewRepo(tenant).Create(ctx, accountsParams("variable-owner"))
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
	svc := New(tenant, &integrationRunner{}, nil, cipher)
	checkField := func(binding Binding, field string) {
		t.Helper()
		_, err := svc.SaveBinding(ctx, owner.ID, "", binding)
		var invalid *httpx.Error
		if !errors.As(err, &invalid) || invalid.Fields[field] == "" {
			t.Fatalf("expected an error on %s, got %v", field, err)
		}
	}
	schedule := Binding{Kind: "schedule", OwnerType: "agent", OwnerID: db.NewID(), Name: "Schedule",
		Schedule: &Schedule{Mode: "cron", Cron: "0 8 * * *", Timezone: "Asia/Shanghai"},
		Schema:   json.RawMessage(`{"type":"object","properties":{"madeUp":{"type":"string"}}}`),
		Input:    "Report for {{madeUp}}",
	}
	checkField(schedule, "input")
	schedule.Input = "Report for {{scheduledAt}}."
	schedule.Condition = &Condition{Field: "madeUp", Equals: json.RawMessage(`"any"`)}
	checkField(schedule, "condition")
	schedule.Condition = &Condition{Field: "scheduledAt", Equals: json.RawMessage(`42`)}
	checkField(schedule, "conditionValue")
	schedule.Condition = nil
	saved, err := svc.SaveBinding(ctx, owner.ID, "", schedule)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	out, matched, err := prepareInput(saved, scheduledPayload(at))
	if err != nil || !matched || out != "Report for 2026-12-04T00:00:00Z." {
		t.Fatalf("generated schedule variables rendered %q, matched %v, err %v", out, matched, err)
	}

	endpoint, _, err := svc.CreateEndpoint(ctx, owner.ID, "Orders")
	if err != nil {
		t.Fatal(err)
	}
	hook := Binding{Kind: "webhook", OwnerType: "agent", OwnerID: schedule.OwnerID, Name: "Webhook",
		ConnectionID: endpoint.ID, Input: "Region {{order.region}}.", Schema: schedule.Schema}
	saved, err = svc.SaveBinding(ctx, owner.ID, "", hook)
	if err != nil {
		t.Fatal(err)
	}
	out, matched, err = prepareInput(saved, json.RawMessage(`{"order":{"region":"east"}}`))
	if err != nil || !matched || out != "Region east." {
		t.Fatalf("provider payload rendered %q, matched %v, err %v", out, matched, err)
	}
	if _, _, err := prepareInput(saved, json.RawMessage(`{"order":{}}`)); err == nil || !strings.Contains(err.Error(), "order.region") {
		t.Fatalf("missing provider variable should be reported: %v", err)
	}

	// An older saved Webhook can still enforce its original payload contract.
	if _, err := tenant.ExecContext(ctx, `UPDATE integration_bindings SET config=jsonb_set(config,'{schema}',
 '{"type":"object","required":["legacyKey"]}') WHERE id=$1`, saved.ID); err != nil {
		t.Fatal(err)
	}
	hook.Name = "Renamed"
	saved, err = svc.SaveBinding(ctx, owner.ID, saved.ID, hook)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := prepareInput(saved, json.RawMessage(`{"order":{"region":"east"}}`)); err == nil || !strings.Contains(err.Error(), "legacyKey") {
		t.Fatalf("editing the binding changed its stored validation: %v", err)
	}
}

func TestPostgresResolvesDeclaredOutboundDestinations(t *testing.T) {
	ctx := context.Background()
	tenant, _ := integrationTestPool(t)
	users := accounts.NewRepo(tenant)
	owner, err := users.Create(ctx, accountsParams("outbound-owner"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := users.Create(ctx, accountsParams("other-user"))
	if err != nil {
		t.Fatal(err)
	}
	connectorRepo := connectors.NewRepo(tenant)
	svc := New(tenant, &integrationRunner{}, func(ctx context.Context, actor, id string) (*domain.Connector, error) {
		return connectorRepo.Connector(ctx, id, actor)
	}, nil)
	addConnector := func(ownerID, kind, name string, settings domain.IMConnector) string {
		t.Helper()
		id := db.NewID()
		c := domain.Connector{ID: id, OwnerID: ownerID, Kind: kind, Name: name, Category: "im", Enabled: true, IM: &settings}
		if err := connectorRepo.SaveConnector(ctx, c, []byte("test credential"), true); err != nil {
			t.Fatal(err)
		}
		return id
	}
	webhookSettings := domain.IMConnector{AllowedChats: []string{}}
	webhook := addConnector(owner.ID, "wecom_webhook", "Status webhook", webhookSettings)
	replacement := addConnector(owner.ID, "wecom_webhook", "Replacement webhook", webhookSettings)
	foreign := addConnector(other.ID, "wecom_webhook", "Other user's webhook", webhookSettings)
	bot := addConnector(owner.ID, "wecom", "Operations bot", domain.IMConnector{
		BotID: "test-outbound-bot", AllowedChats: []string{"incidents", "unseen"},
	})
	operator := &Recipient{ChatType: "single", ChatID: "operator"}
	incidents := &Recipient{ChatType: "group", ChatID: "incidents"}
	unseen := &Recipient{ChatType: "group", ChatID: "unseen"}
	forbidden := &Recipient{ChatType: "group", ChatID: "forbidden"}
	socketConnection, err := connectorRepo.Connector(ctx, bot, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, peer := range []*Recipient{operator, incidents, forbidden} {
		if err := connectorRepo.RememberDestination(ctx, bot, socketConnection.UpdatedAt, peer.ChatType, peer.ChatID); err != nil {
			t.Fatal(err)
		}
	}
	agentID, conversationID, unrelatedID := db.NewID(), db.NewID(), db.NewID()
	save := func(id string, b Binding) Binding {
		t.Helper()
		saved, err := svc.SaveBinding(ctx, owner.ID, id, b)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	checkField := func(id string, b Binding, field string) {
		t.Helper()
		_, err := svc.SaveBinding(ctx, owner.ID, id, b)
		var invalid *httpx.Error
		if !errors.As(err, &invalid) || invalid.Code != "validation_failed" || invalid.Fields[field] == "" {
			t.Fatalf("expected invalid %s, got %v", field, err)
		}
	}
	expectBindings := func(actor, agent, conversation string, want ...Binding) {
		t.Helper()
		got, err := svc.OutboundBindings(ctx, actor, agent, conversation)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(got))
		for _, b := range got {
			if b.CreatedBy != actor || !b.Enabled {
				t.Fatalf("unexpected binding outside actor's enabled declarations: %+v", b)
			}
			ids = append(ids, b.ID)
		}
		wantIDs := make([]string, 0, len(want))
		for _, b := range want {
			wantIDs = append(wantIDs, b.ID)
		}
		slices.Sort(ids)
		slices.Sort(wantIDs)
		if !slices.Equal(ids, wantIDs) {
			t.Fatalf("outbound binding IDs %v, want %v", ids, wantIDs)
		}
	}

	agentDefault := save("", Binding{Kind: "send", OwnerType: "agent", OwnerID: agentID, Name: "Status reports",
		ConnectionID: webhook, Enabled: true, OutboundInstructions: "When operations receives a status request."})
	duplicate := agentDefault
	duplicate.Name, duplicate.Enabled = "Another status rule", false
	checkField("", duplicate, "connectionId")
	agentBot := save("", Binding{Kind: "send", OwnerType: "agent", OwnerID: agentID, Name: "Incidents",
		ConnectionID: bot, Recipient: incidents, Enabled: true})
	override := save("", Binding{Kind: "send", OwnerType: "conversation", OwnerID: conversationID, Name: "Incident status",
		ConnectionID: webhook, Enabled: true, OutboundInstructions: "When the incident is resolved."})
	conversationBot := save("", Binding{Kind: "send", OwnerType: "conversation", OwnerID: conversationID, Name: "Brief the operator",
		ConnectionID: bot, Recipient: operator, Enabled: true})

	expectBindings(owner.ID, agentID, conversationID, override, agentBot, conversationBot)
	expectBindings(owner.ID, agentID, unrelatedID, agentDefault, agentBot)
	expectBindings(owner.ID, "", conversationID, override, conversationBot)
	expectBindings(other.ID, agentID, conversationID)

	for _, status := range []string{"invalid_credentials", "replaced"} {
		if _, err := tenant.ExecContext(ctx, `UPDATE connectors SET status=$2 WHERE id=$1`, bot, status); err != nil {
			t.Fatal(err)
		}
		expectBindings(owner.ID, agentID, conversationID, override)
	}
	if _, err := tenant.ExecContext(ctx, `UPDATE connectors SET status='connected' WHERE id=$1`, bot); err != nil {
		t.Fatal(err)
	}
	override.Enabled = false
	override = save(override.ID, override)
	expectBindings(owner.ID, agentID, conversationID, agentBot, conversationBot)
	expectBindings(owner.ID, agentID, unrelatedID, agentDefault, agentBot)
	if err := svc.DeleteBinding(ctx, owner.ID, override.ID); err != nil {
		t.Fatal(err)
	}
	expectBindings(owner.ID, agentID, conversationID, agentDefault, agentBot, conversationBot)

	input := agentBot
	input.Recipient = &Recipient{ChatType: "single", ChatID: "group-member-without-direct-chat"}
	checkField("", input, "recipient")
	input.Recipient = unseen
	checkField("", input, "recipient")
	input.Recipient = forbidden
	checkField("", input, "recipient")
	input.Recipient = operator
	checkField(agentBot.ID, input, "recipient")
	input = agentDefault
	input.ConnectionID = replacement
	checkField(agentDefault.ID, input, "connectionId")
	input.ConnectionID = foreign
	if _, err := svc.SaveBinding(ctx, owner.ID, "", input); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("foreign connection could be used in a declaration: %v", err)
	}
	expectBindings(owner.ID, agentID, conversationID, agentDefault, agentBot, conversationBot)

	if _, err := tenant.ExecContext(ctx, `UPDATE im_connectors SET allowed_chats='[]' WHERE connector_id=$1`, bot); err != nil {
		t.Fatal(err)
	}
	expectBindings(owner.ID, agentID, conversationID, agentDefault, conversationBot)
	if _, err := tenant.ExecContext(ctx, `DELETE FROM im_destinations WHERE connector_id=$1 AND chat_type='single'`, bot); err != nil {
		t.Fatal(err)
	}
	expectBindings(owner.ID, agentID, conversationID, agentDefault)
}

func accountsParams(name string) accounts.CreateParams {
	return accounts.CreateParams{Username: name, Name: name, Role: domain.RoleOwner, Status: domain.StatusActive}
}

type scopedIntegrationRunner struct {
	integrationRunner
	actor, group string
}

func (r *scopedIntegrationRunner) StartIntegration(ctx context.Context, actor string, input conversations.IntegrationTurnInput) (*conversations.TurnSubmission, error) {
	r.actor, r.group = actor, workspace.Group(ctx)
	return r.integrationRunner.StartIntegration(ctx, actor, input)
}

func TestTeamIntegrationsSeparateResourcesFromExecutionIdentity(t *testing.T) {
	pool, _ := integrationTestPool(t)
	ctx := context.Background()
	users := accounts.NewRepo(pool)
	user := func(name string) string {
		t.Helper()
		u, err := users.Create(ctx, accountsParams(name))
		if err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	one, two, member := user("first-manager"), user("second-manager"), user("chat-member")
	group := db.NewID()
	if _, err := pool.ExecContext(ctx, `INSERT INTO groups(id,name,created_by) VALUES($1,'Operations',$2)`, group, one); err != nil {
		t.Fatal(err)
	}
	manage := workspace.WithAccess(ctx, group, true)
	use := workspace.WithAccess(ctx, group, false)
	otherSpace := workspace.WithAccess(ctx, db.NewID(), true)
	key, err := secret.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := secret.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	conns := connectors.NewRepo(pool)
	runner := &scopedIntegrationRunner{}
	svc := New(pool, runner, func(ctx context.Context, actor, id string) (*domain.Connector, error) {
		return conns.Connector(ctx, id, actor)
	}, cipher)
	endpoint, plain, err := svc.CreateEndpoint(manage, one, "Orders")
	if err != nil || endpoint.GroupID != group {
		t.Fatalf("team endpoint %+v: %v", endpoint, err)
	}
	if _, _, err := svc.CreateEndpoint(use, member, "Orders"); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("member created endpoint: %v", err)
	}
	var personalOwner sql.NullString
	if err := pool.QueryRowContext(ctx, `SELECT owner_id FROM integration_endpoints WHERE id=$1`, endpoint.ID).Scan(&personalOwner); err != nil || personalOwner.Valid {
		t.Fatalf("shared endpoint with personal owner: %v %v", personalOwner, err)
	}
	agentID := db.NewID()
	hook := Binding{Kind: "webhook", OwnerType: "agent", OwnerID: agentID, Name: "Track order", ConnectionID: endpoint.ID, Input: "{{order}}", Enabled: true}
	if _, err := svc.SaveBinding(ctx, two, "", hook); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("personal scope accessed team endpoint: %v", err)
	}
	if _, err := svc.SaveBinding(use, member, "", hook); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("member created team trigger: %v", err)
	}
	hook, err = svc.SaveBinding(manage, two, "", hook)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteBinding(use, member, hook.ID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("member removed team trigger: %v", err)
	}
	if err := svc.DeleteBinding(otherSpace, two, hook.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("other space removed team trigger: %v", err)
	}
	body := []byte(`{"eventId":"shipment","payload":{"order":"3401"}}`)
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	receipt, err := svc.AcceptWebhook(ctx, endpoint.ID, stamp, hex.EncodeToString(signWebhook(body, stamp, []byte(plain))), body)
	if err != nil || len(receipt.Runs) != 1 {
		t.Fatalf("team webhook receipt %+v: %v", receipt, err)
	}
	if _, err := svc.GetRun(manage, one, receipt.Runs[0]); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("manager can see another person's run: %v", err)
	}
	if _, err := svc.GetRun(ctx, two, receipt.Runs[0]); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("run leaked to personal space: %v", err)
	}
	run, err := svc.GetRun(manage, two, receipt.Runs[0])
	if err != nil || run.GroupID != group {
		t.Fatalf("team run %+v: %v", run, err)
	}
	if found, err := svc.submitNext(ctx); err != nil || !found || runner.actor != two || runner.group != group {
		t.Fatalf("worker ran with actor=%s group=%s found=%t err=%v", runner.actor, runner.group, found, err)
	}
	// A team test belongs to the person who initiated it, even when another manager configured the trigger.
	test, err := svc.TestBinding(manage, one, hook.ID, json.RawMessage(`{"order":"9"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetRun(manage, two, test.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("test exposed to original author: %v", err)
	}
	if found, err := svc.submitNext(ctx); err != nil || !found || runner.actor != one || runner.group != group {
		t.Fatalf("wrong actor or space for manual test: %v", err)
	}

	connector := domain.Connector{ID: db.NewID(), GroupID: group, Kind: "custom_webhook", Name: "Operations", Category: "im", Enabled: true, IM: &domain.IMConnector{AllowedChats: []string{}}}
	if err := conns.SaveConnector(manage, connector, []byte("local fixture"), true); err != nil {
		t.Fatal(err)
	}
	shared := Binding{Kind: "send", OwnerType: "agent", OwnerID: agentID, Name: "Daily operations", ConnectionID: connector.ID, Enabled: true}
	shared, err = svc.SaveBinding(manage, one, "", shared)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveBinding(use, member, shared.ID, shared); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("member edited Agent declaration: %v", err)
	}
	if _, err := svc.SaveBinding(manage, two, "", shared); err == nil {
		t.Fatal("created duplicate team destination from another manager")
	}
	conversationID := db.NewID()
	declarations, err := svc.OutboundBindings(use, member, agentID, conversationID)
	if err != nil || len(declarations) != 1 || declarations[0].ID != shared.ID {
		t.Fatalf("inherited team channel: %+v %v", declarations, err)
	}
	own, err := svc.SaveBinding(use, member, "", Binding{Kind: "send", OwnerType: "conversation", OwnerID: conversationID, Name: "Suppress", ConnectionID: connector.ID, Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	declarations, err = svc.OutboundBindings(use, member, agentID, conversationID)
	if err != nil || len(declarations) != 0 {
		t.Fatalf("team channel escaped conversation override: %+v, %v", declarations, err)
	}
	index, err := svc.Index(manage, one)
	if err != nil || len(index.Endpoints) != 1 || len(index.Runs) != 1 || index.Runs[0].ID != test.ID {
		t.Fatalf("manager index %+v: %v", index, err)
	}
	for _, rule := range index.Bindings {
		if rule.ID == own.ID {
			t.Fatal("another person's conversation appeared in manager index")
		}
	}
	personal, err := svc.Index(ctx, one)
	if err != nil || len(personal.Bindings)+len(personal.Runs)+len(personal.Endpoints) != 0 {
		t.Fatalf("team resources leaked to personal index: %+v %v", personal, err)
	}
	if err := svc.DeleteEndpoint(manage, two, endpoint.ID); err != nil {
		t.Fatalf("another manager could not delete team endpoint: %v", err)
	}
	if detached, err := svc.binding(manage, pool, two, hook.ID); err != nil || detached.Enabled || detached.ConnectionID != "" {
		t.Fatalf("deleted endpoint did not detach its inbound trigger: %+v %v", detached, err)
	}
}
