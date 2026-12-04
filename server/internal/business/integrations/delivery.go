package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/integrationruns"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
)

type DeliveryRetry struct {
	ToolCallID string     `json:"toolCallId"`
	Status     string     `json:"status"`
	Error      string     `json:"error,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// DeliverySender resolves the original turn's current send capability and delivers the
// frozen tool arguments. The integration service owns the manual attempt record.
type DeliverySender func(ctx context.Context, actorID, conversationID string, source *domain.TurnSource, args json.RawMessage) error

func (s *Service) WithDeliverySender(send DeliverySender) {
	s.send = send
}

func scanDelivery(row scanner) (DeliveryRetry, error) {
	var retry DeliveryRetry
	err := row.Scan(&retry.ToolCallID, &retry.Status, &retry.Error, &retry.CreatedAt, &retry.FinishedAt)
	retry.Status = integrationruns.RetryStatus(retry.Status, retry.CreatedAt, time.Now())
	return retry, err
}

func (s *Service) deliveries(ctx context.Context, turnID string) ([]DeliveryRetry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.tool_call_id::text,r.status,r.error,r.created_at,r.finished_at
 FROM integration_delivery_retries r JOIN tool_calls t ON t.id=r.tool_call_id
 WHERE t.turn_id=$1 ORDER BY r.created_at`, turnID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []DeliveryRetry
	for rows.Next() {
		item, err := scanDelivery(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// A retry must still resolve the exact channel disclosed to this turn. In particular,
// pre-versioned HTTP channels have no evidence of which URL first received the request.
func (s *Service) retryableDeliveries(ctx context.Context, actor string, run Run) ([]string, error) {
	if s.send == nil || len(run.ToolCalls) == 0 {
		return nil, nil
	}
	attempted := make(map[string]bool, len(run.DeliveryRetries))
	for _, attempt := range run.DeliveryRetries {
		attempted[attempt.ToolCallID] = true
	}
	candidates := make(map[string]string)
	for _, call := range run.ToolCalls {
		if attempted[call.ID] || call.Name != "channel_send" || call.Status != domain.ToolFailed || call.ErrorCode != domain.ToolErrorDeliveryRejected {
			continue
		}
		var args struct {
			ChannelID string `json:"channelId"`
		}
		if json.Unmarshal([]byte(call.Arguments), &args) == nil && args.ChannelID != "" {
			candidates[call.ID] = args.ChannelID
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	var agent, conversation string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(c.agent_id::text,''),COALESCE(NULLIF(t.source->>'targetConversationId',''),c.id::text)
 FROM conversation_turns t JOIN conversations c ON c.id=t.conversation_id
 WHERE t.id=$1 AND c.id=$2 AND t.actor_id=$3 AND c.created_by=$3 AND c.group_id IS NOT DISTINCT FROM NULLIF($4,'')::uuid`,
		run.TurnID, run.ConversationID, actor, workspace.Group(ctx)).Scan(&agent, &conversation)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	bindings, err := s.OutboundBindings(ctx, actor, agent, conversation)
	if err != nil {
		return nil, err
	}
	current := make(map[string]bool, len(bindings))
	for _, b := range bindings {
		current[b.ToolChannelID()] = true
	}
	var ids []string
	for _, call := range run.ToolCalls {
		if current[candidates[call.ID]] {
			ids = append(ids, call.ID)
		}
	}
	return ids, nil
}

func (s *Service) RetryDelivery(ctx context.Context, actor, runID, callID string) (DeliveryRetry, error) {
	if s.send == nil || !validateID(callID) {
		return DeliveryRetry{}, httpx.ErrNotFound
	}
	run, err := s.GetRun(ctx, actor, runID)
	if err != nil {
		return DeliveryRetry{}, err
	}
	for _, existing := range run.DeliveryRetries {
		if existing.ToolCallID == callID {
			return existing, nil
		}
	}
	if !slices.Contains(run.RetryableDeliveryIDs, callID) {
		return DeliveryRetry{}, httpx.NewError(http.StatusConflict, "delivery_not_retryable", "This message no longer has a safe delivery retry.")
	}
	var args json.RawMessage
	for _, call := range run.ToolCalls {
		if call.ID == callID {
			args = json.RawMessage(call.Arguments)
			break
		}
	}
	detail, err := s.runner.IntegrationRun(ctx, actor, run.TurnID)
	if err != nil {
		return DeliveryRetry{}, err
	}
	// A repeated click, lost HTTP response, or process restart must not replay the
	// external write. An indeterminate outcome remains visible in the existing row.
	item, err := scanDelivery(s.db.QueryRowContext(ctx, `INSERT INTO integration_delivery_retries(tool_call_id,status)
 VALUES($1,'sending') ON CONFLICT(tool_call_id) DO NOTHING
 RETURNING tool_call_id::text,status,error,created_at,finished_at`, callID))
	if errors.Is(err, sql.ErrNoRows) {
		return scanDelivery(s.db.QueryRowContext(ctx, `SELECT tool_call_id::text,status,error,created_at,finished_at
 FROM integration_delivery_retries WHERE tool_call_id=$1`, callID))
	}
	if err != nil {
		return item, err
	}
	send, stop := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer stop()
	status, message := "sent", ""
	if err = s.send(send, actor, run.ConversationID, detail.Turn.Source, args); err != nil {
		status, message = "failed", strings.TrimSpace(err.Error())
		var apiErr *httpx.Error
		if errors.As(err, &apiErr) && apiErr.Code == domain.ToolErrorDeliveryUnconfirmed {
			status = "unknown"
		}
	}
	store, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	return scanDelivery(s.db.QueryRowContext(store, `UPDATE integration_delivery_retries SET status=$2,error=$3,finished_at=now()
 WHERE tool_call_id=$1 RETURNING tool_call_id::text,status,error,created_at,finished_at`, callID, status, message))
}
