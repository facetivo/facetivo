package integrations

import (
	"context"
	"crypto/hmac"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/conversations"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/schedule"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
)

type Event struct {
	EventID   string          `json:"eventId"`
	ThreadKey string          `json:"threadKey,omitempty"`
	Payload   json.RawMessage `json:"payload"`
}

type Receipt struct {
	EventID string   `json:"eventId"`
	Runs    []string `json:"runs"`
	Skipped []string `json:"skipped"`
	Errors  []string `json:"errors"`
}

type sqlWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (s *Service) AcceptWebhook(ctx context.Context, id, stamp, signature string, raw []byte) (Receipt, error) {
	result := Receipt{Runs: []string{}, Skipped: []string{}, Errors: []string{}}
	if !validateID(id) {
		return result, httpx.ErrNotFound
	}
	timestamp, parseErr := strconv.ParseInt(stamp, 10, 64)
	when := time.Unix(timestamp, 0)
	now := time.Now()
	digest, decodeErr := hex.DecodeString(signature)
	badSignature := httpx.NewError(http.StatusUnauthorized, "invalid_event_signature", "Verify the timestamp and signature.")
	if parseErr != nil || decodeErr != nil || len(stamp) > 16 || len(digest) != 32 || when.Before(now.Add(-5*time.Minute)) || when.After(now.Add(5*time.Minute)) {
		return result, badSignature
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	var owner, group string
	var sealed []byte
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(owner_id::text,''),secret_ciphertext,COALESCE(group_id::text,'') FROM integration_endpoints WHERE id=$1 FOR UPDATE`, id).Scan(&owner, &sealed, &group)
	if err != nil {
		return result, translate(err)
	}
	secret, err := s.cipher.Open(sealed)
	if err != nil {
		return result, err
	}
	cleartextMatch := hmac.Equal(digest, signWebhook(raw, stamp, secret))
	clear(secret)
	if !cleartextMatch {
		return result, badSignature
	}
	var event Event
	if err = json.Unmarshal(raw, &event); err != nil {
		return result, httpx.ValidationError(map[string]string{"payload": "Send a JSON event object."})
	}
	event.EventID = strings.TrimSpace(event.EventID)
	if event.EventID == "" || len(event.EventID) > 200 || !isObject(event.Payload) {
		return result, httpx.ValidationError(map[string]string{"payload": "Provide an event ID and an object payload."})
	}
	event.ThreadKey = strings.TrimSpace(event.ThreadKey)
	if len(event.ThreadKey) > 200 || strings.ContainsRune(event.ThreadKey, 0) {
		return result, httpx.ValidationError(map[string]string{"threadKey": "Use a thread key of at most 200 bytes."})
	}
	result.EventID = event.EventID
	var previous []byte
	var same bool
	err = tx.QueryRowContext(ctx, `SELECT outcome,payload=$3::jsonb AND thread_key=$4 FROM integration_receipts WHERE endpoint_id=$1 AND event_id=$2`,
		id, event.EventID, event.Payload, event.ThreadKey).Scan(&previous, &same)
	if err == nil {
		if !same {
			return result, httpx.NewError(http.StatusConflict, "event_id_conflict", "This event ID was already used with a different payload or thread key.")
		}
		return result, json.Unmarshal(previous, &result)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	b, err := scanBinding(tx.QueryRowContext(ctx, `SELECT `+bindingColumns+` FROM integration_bindings b WHERE (b.created_by=NULLIF($1,'')::uuid OR b.group_id IS NOT NULL) AND b.group_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid
 AND b.connection_id=$2 AND b.enabled AND b.kind='webhook' AND b.owner_type='agent'`, owner, id, group))
	if err != nil && !errors.Is(err, httpx.ErrNotFound) {
		return result, err
	}
	if err == nil {
		run, err := newRun(ctx, tx, b, event, "webhook:"+id+":"+event.EventID, false)
		if err != nil {
			return result, err
		}
		switch run.Status {
		case "skipped":
			result.Skipped = append(result.Skipped, run.ID)
		case "failed":
			result.Errors = append(result.Errors, run.ID)
		default:
			result.Runs = append(result.Runs, run.ID)
		}
	}
	data, err := json.Marshal(result)
	if err != nil {
		return result, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO integration_receipts(endpoint_id,event_id,payload,outcome,thread_key) VALUES($1,$2,$3,$4,$5)`,
		id, event.EventID, event.Payload, data, event.ThreadKey)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func isObject(raw json.RawMessage) bool {
	var fields map[string]json.RawMessage
	return json.Unmarshal(raw, &fields) == nil && fields != nil
}

func newRun(ctx context.Context, w sqlWriter, b Binding, event Event, eventKey string, test bool) (Run, error) {
	input, matched, err := prepareInput(b, event.Payload)
	status, message := "pending", ""
	if err != nil {
		status, message = "failed", err.Error()
	} else if !matched {
		status, message = "skipped", "The event did not match the trigger condition."
	}
	run := Run{ID: platformdb.NewID(), GroupID: b.GroupID, BindingID: b.ID, OwnerType: b.OwnerType, OwnerID: b.OwnerID, Kind: b.Kind, Name: b.Name,
		EventID: event.EventID, Payload: event.Payload, Input: input, Status: status, Error: message, Test: test, CreatedAt: time.Now().UTC()}
	err = insertRun(ctx, w, b, run, eventKey, event.ThreadKey, test)
	return run, err
}

func insertRun(ctx context.Context, w sqlWriter, b Binding, run Run, eventKey, threadKey string, test bool) error {
	b.NextRuns = nil
	config, err := json.Marshal(b)
	if err != nil {
		return err
	}
	_, err = w.ExecContext(ctx, `INSERT INTO integration_runs
 (id,created_by,binding_id,binding,event_id,event_key,payload,input,status,error,turn_id,conversation_id,test,thread_key,group_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,'')::uuid,NULLIF($12,'')::uuid,$13,$14,NULLIF($15,'')::uuid)
 ON CONFLICT(binding_id,event_key) DO UPDATE SET created_by=EXCLUDED.created_by,binding=EXCLUDED.binding,
   payload=EXCLUDED.payload,input=EXCLUDED.input,status=EXCLUDED.status,error=EXCLUDED.error,
   turn_id=EXCLUDED.turn_id,conversation_id=EXCLUDED.conversation_id
 WHERE integration_runs.status='failed' AND EXCLUDED.status='submitted'
   AND integration_runs.group_id IS NOT DISTINCT FROM EXCLUDED.group_id`,
		run.ID, b.CreatedBy, b.ID, config, run.EventID, eventKey, run.Payload, run.Input, run.Status, run.Error, run.TurnID, run.ConversationID, test, threadKey, b.GroupID)
	return err
}

func (s *Service) TestBinding(ctx context.Context, actor, id string, payload json.RawMessage) (Run, error) {
	b, err := s.binding(ctx, s.db, actor, id)
	if err != nil {
		return Run{}, err
	}
	if !canManageBinding(ctx, b) {
		return Run{}, httpx.ErrForbidden
	}
	if b.Kind == "send" {
		return Run{}, httpx.ValidationError(map[string]string{"kind": "This channel has no inbound event to test."})
	}
	if b.OwnerType != "agent" {
		return Run{}, httpx.ValidationError(map[string]string{"ownerId": "Choose an Agent for this trigger."})
	}
	if (b.Kind == "webhook" || b.Kind == "wecom") && b.ConnectionID == "" {
		return Run{}, httpx.ValidationError(map[string]string{"connectionId": "Select an inbound connection for this trigger."})
	}
	if len(payload) == 0 && b.Kind == "schedule" {
		now := time.Now().UTC()
		if b.Schedule != nil && b.Schedule.RunAt != nil {
			now = *b.Schedule.RunAt
		}
		payload = scheduledPayload(now)
	}
	if !isObject(payload) {
		return Run{}, httpx.ValidationError(map[string]string{"payload": "Enter a JSON object."})
	}
	if b.Context == "external" {
		b.Context = "fresh"
	}
	if err := s.runner.CheckIntegrationTarget(ctx, actor, b.OwnerType, b.OwnerID, b.CheckpointID); err != nil {
		return Run{}, translate(err)
	}
	b.CreatedBy = actor
	eventID := platformdb.NewID()
	return newRun(ctx, s.db, b, Event{EventID: eventID, Payload: payload}, "test:"+eventID, true)
}

func (s *Service) RetryRun(ctx context.Context, actor, id string) (Run, error) {
	if !workspace.CanManage(ctx) {
		return Run{}, httpx.ErrForbidden
	}
	if _, err := s.GetRun(ctx, actor, id); err != nil {
		return Run{}, err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE integration_runs SET status='pending',retryable=false,error='',attempts=0,available_at=now()
 WHERE id=$1 AND created_by=$2 AND group_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid AND status='failed' AND turn_id IS NULL AND retryable`, id, actor, workspace.Group(ctx))
	if err != nil {
		return Run{}, err
	}
	if err = requireUpdated(result); err != nil {
		return Run{}, err
	}
	return s.GetRun(ctx, actor, id)
}

func scheduledPayload(at time.Time) json.RawMessage {
	body, _ := json.Marshal(map[string]string{"scheduledAt": at.UTC().Format(time.RFC3339Nano)})
	return body
}

func (s *Service) scheduleDue(ctx context.Context, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT config,created_by::text,COALESCE(group_id::text,''),next_at FROM integration_bindings
 WHERE enabled AND kind='schedule' AND owner_type='agent' AND next_at<=$1 ORDER BY next_at,id LIMIT 32 FOR UPDATE SKIP LOCKED`, now)
	if err != nil {
		return err
	}
	type due struct {
		binding Binding
		at      time.Time
	}
	var selected []due
	for rows.Next() {
		var data []byte
		var actor, group string
		var at time.Time
		if err := rows.Scan(&data, &actor, &group, &at); err != nil {
			rows.Close()
			return err
		}
		b, err := readBinding(data, actor, group)
		if err != nil {
			rows.Close()
			return err
		}
		selected = append(selected, due{b, at})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range selected {
		b := item.binding
		plan, err := schedule.Compile(*b.Schedule)
		if err != nil {
			return fmt.Errorf("invalid stored schedule for %s: %w", b.ID, err)
		}
		var next *time.Time
		when := item.at.UTC()
		due := true
		if plan.Once() == nil {
			// A recurring timer resumes on the current wall minute. A one-shot timer
			// keeps its original event time when a process restarts after it was due.
			when = now.UTC().Truncate(time.Minute)
			due = plan.Matches(when)
			if upcoming := plan.Next(now, 1); len(upcoming) > 0 {
				next = &upcoming[0]
			}
		}
		if due {
			eventID := when.Format(time.RFC3339Nano)
			event := Event{EventID: eventID, Payload: scheduledPayload(when)}
			if _, err := newRun(ctx, tx, b, event, "schedule:"+eventID, false); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE integration_bindings SET next_at=$2 WHERE id=$1`, b.ID, next); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) submitNext(ctx context.Context) (bool, error) {
	id, lease := "", platformdb.NewID()
	var raw []byte
	var actor, group, input string
	var attempt int
	var test bool
	// A pending run may already have a turn if the worker stopped before saving its receipt.
	// Let that run retry its submission and recover the same turn.
	err := s.db.QueryRowContext(ctx, `UPDATE integration_runs SET lease_token=$1,available_at=now()+interval '90 seconds',attempts=attempts+1
 WHERE id=(SELECT r.id FROM integration_runs r WHERE r.status='pending' AND r.available_at<=now()
   AND (r.test OR r.binding->>'kind'<>'schedule' OR NOT EXISTS (
     SELECT 1 FROM integration_runs other LEFT JOIN conversation_turns t ON t.id=other.turn_id
     WHERE other.binding_id=r.binding_id AND NOT other.test AND other.binding->>'kind'='schedule'
       AND other.status IN ('pending','submitted')
       AND (other.status='pending' AND (other.created_at,other.id)<(r.created_at,r.id)
         OR other.status='submitted' AND t.status IN ('queued','running','waiting'))))
 ORDER BY r.available_at,r.id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING id::text,binding,created_by::text,input,attempts,test,COALESCE(group_id::text,'')`, lease).Scan(&id, &raw, &actor, &input, &attempt, &test, &group)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	ctx = workspace.WithGroup(ctx, group)
	b, err := readBinding(raw, actor, group)
	if err != nil {
		return true, err
	}
	var turn *conversations.TurnSubmission
	if !test || b.Kind == "wecom" || b.Kind == "webhook" {
		current, checkErr := s.binding(ctx, s.db, actor, b.ID)
		if checkErr != nil && !errors.Is(checkErr, httpx.ErrNotFound) {
			return true, checkErr
		}
		if checkErr != nil || current.OwnerType != "agent" || !test && !current.Enabled || current.ConnectionID != b.ConnectionID {
			_, err = s.db.ExecContext(ctx, `UPDATE integration_runs SET status='skipped',error='The trigger was disabled, removed, or assigned to another connection.',lease_token=NULL
 WHERE id=$1 AND lease_token=$2`, id, lease)
			return true, err
		}
	}
	mode := "fresh"
	if b.Kind == "schedule" && b.Context == "continuous" {
		mode = b.Context
	}
	turn, err = s.runner.StartIntegration(ctx, actor, conversations.IntegrationTurnInput{
		TargetType: "agent", TargetID: b.OwnerID, Context: mode, EventID: id, Content: input,
		Name: b.Name, Kind: b.Kind, BindingID: b.ID, ConnectionID: b.ConnectionID, Instructions: b.Instructions, Test: test,
	})
	if err == nil {
		_, err = s.db.ExecContext(ctx, `UPDATE integration_runs SET status='submitted',retryable=false,turn_id=$3,conversation_id=$4,lease_token=NULL,error=''
 WHERE id=$1 AND lease_token=$2`, id, lease, turn.Turn.ID, turn.Turn.ConversationID)
		return true, err
	}
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	busy := errors.Is(err, conversations.ErrIntegrationBusy)
	var public *httpx.Error
	transient := !errors.As(err, &public) || public.Status >= 500
	if busy && (b.Kind == "schedule" || attempt < 80) || transient && !busy && attempt < 5 {
		_, err = s.db.ExecContext(ctx, `UPDATE integration_runs SET available_at=now()+interval '5 seconds',lease_token=NULL WHERE id=$1 AND lease_token=$2`, id, lease)
		return true, err
	}
	if transient && !busy {
		slog.Warn("integration submission failed", "runId", id, "error", err)
	}
	_, err = s.db.ExecContext(ctx, `UPDATE integration_runs SET status='failed',retryable=$3,error=$4,lease_token=NULL
 WHERE id=$1 AND lease_token=$2`, id, lease, busy || transient, failureMessage(err))
	return true, err
}

func (s *Service) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			if err := s.scheduleDue(ctx, time.Now()); err != nil && ctx.Err() == nil {
				slog.Warn("could not schedule integrations", "error", err)
			}
			for n := 0; n < 16; n++ {
				submitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
				found, err := s.submitNext(submitCtx)
				cancel()
				if err != nil && ctx.Err() == nil {
					slog.Warn("could not process integration", "error", err)
				}
				if !found || err != nil {
					break
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
