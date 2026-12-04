package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/integrationruns"
	"github.com/facetivo/facetivo/server/internal/domain"
)

type archivedRun struct {
	ID             string            `json:"id"`
	CreatedBy      string            `json:"created_by"`
	GroupID        *string           `json:"group_id"`
	Binding        json.RawMessage   `json:"binding"`
	EventID        string            `json:"event_id"`
	FinalStatus    domain.TurnStatus `json:"final_status"`
	DeliveryStatus string            `json:"final_delivery_status"`
	CreatedAt      time.Time         `json:"created_at"`
	Error          string            `json:"error"`
	turnID         string
}

// Ordinary sends have no separate run row until the conversation goes away.
// Capture the outcomes before the same transaction deletes their tool calls.
func archiveIntegrationRuns(ctx context.Context, tx *sql.Tx, cid string) error {
	rows, err := tx.QueryContext(ctx, `WITH history AS (`+integrationruns.History+`)
 SELECT id,created_by,group_id,binding,event_id,status,created_at,error,turn_id
 FROM history WHERE conversation_id=$1 AND turn_id IS NOT NULL`, cid)
	if err != nil {
		return err
	}
	defer rows.Close()
	var runs []archivedRun
	var turnIDs []string
	for rows.Next() {
		var run archivedRun
		if err := rows.Scan(&run.ID, &run.CreatedBy, &run.GroupID, &run.Binding, &run.EventID,
			&run.FinalStatus, &run.CreatedAt, &run.Error, &run.turnID); err != nil {
			return err
		}
		turnIDs = append(turnIDs, run.turnID)
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil || len(runs) == 0 {
		return err
	}
	statuses, err := integrationruns.DeliveryStatuses(ctx, tx, turnIDs)
	if err != nil {
		return err
	}
	for i := range runs {
		run := &runs[i]
		switch run.FinalStatus {
		case domain.TurnQueued, domain.TurnRunning, domain.TurnWaiting:
			run.FinalStatus = domain.TurnInterrupted
		}
		run.DeliveryStatus = integrationruns.DeliveryStatus(statuses, run.turnID)
		if run.DeliveryStatus == "sending" {
			run.DeliveryStatus = "unknown"
		}
	}
	payload, err := json.Marshal(runs)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO integration_runs
 (id,created_by,group_id,binding,event_id,event_key,payload,status,final_status,final_delivery_status,created_at,error)
 SELECT a.id,a.created_by,a.group_id,a.binding,a.event_id,'archived:' || a.id::text,'{}'::jsonb,
 'submitted',a.final_status,a.final_delivery_status,a.created_at,a.error
 FROM jsonb_to_recordset($1::jsonb) AS a(
    id uuid,created_by uuid,group_id uuid,binding jsonb,event_id text,
    final_status text,final_delivery_status text,created_at timestamptz,error text)
 ON CONFLICT(id) DO UPDATE SET final_status=EXCLUDED.final_status,final_delivery_status=EXCLUDED.final_delivery_status,
    error=EXCLUDED.error,retryable=false,input='',payload='{}'::jsonb`, payload)
	return err
}
