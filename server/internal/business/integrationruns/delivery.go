package integrationruns

import (
	"context"
	"database/sql"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func RetryStatus(status string, started, now time.Time) string {
	if status == "sending" && now.Sub(started) > time.Minute {
		return "unknown"
	}
	return status
}

func DeliveryStatus(statuses map[string]string, turnID string) string {
	if status := statuses[turnID]; status != "" {
		return status
	}
	return "not_sent"
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// DeliveryStatuses reads attempts for the selected turns and summarizes each turn once.
func DeliveryStatuses(ctx context.Context, db queryer, turnIDs []string) (map[string]string, error) {
	result := make(map[string]string, len(turnIDs))
	if len(turnIDs) == 0 {
		return result, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT t.turn_id,t.status,t.error_code,r.status,r.created_at
 FROM tool_calls t LEFT JOIN integration_delivery_retries r ON r.tool_call_id=t.id
 WHERE t.turn_id=ANY($1::uuid[]) AND t.name IN ('channel_reply','channel_send')`, turnIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now()
	for rows.Next() {
		var turnID, errorCode string
		var status domain.ToolStatus
		var retry sql.NullString
		var started sql.NullTime
		if err := rows.Scan(&turnID, &status, &errorCode, &retry, &started); err != nil {
			return nil, err
		}
		outcome := toolDeliveryStatus(status, errorCode)
		if retry.Valid {
			outcome = RetryStatus(retry.String, started.Time, now)
		}
		if prior := result[turnID]; prior != "" && prior != outcome {
			outcome = "mixed"
		}
		result[turnID] = outcome
	}
	return result, rows.Err()
}

func toolDeliveryStatus(status domain.ToolStatus, errorCode string) string {
	switch {
	case status == domain.ToolOK:
		return "sent"
	case errorCode == domain.ToolErrorDeliveryUnconfirmed || status == domain.ToolInterrupted:
		return "unknown"
	case status == domain.ToolPending:
		return "sending"
	default:
		return "failed"
	}
}
