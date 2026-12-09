package connectors

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/reminders"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/schedule"
)

const wecomTaskPeerLimit = 20

func (s *ConnectorService) beginWeComTask(ctx context.Context, peer WeComConversationPeer, job *reminders.Reminder,
	tool string) (_ *sql.Tx, err error) {
	lease, fenced := platformdb.LeaseOf(ctx)
	if job.OriginTurnID == "" {
		job.OriginTurnID = lease.ID
	}
	if !fenced || lease.ID != job.OriginTurnID || !validWeComID(lease.ID) ||
		!validWeComID(job.ToolCallID) || !validWeComID(job.ConversationID) || !peer.valid() {
		return nil, httpx.ErrForbidden
	}
	tx, err := platformdb.Fenced(s.store.db).BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	peerKey := domain.WeComPeerKey(peer.ChatType, peer.ChatID)
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('wecom-conversation-tasks:' || $1 || ':' || $2, 0))`,
		peer.ConnectorID, peerKey); err != nil {
		return nil, err
	}
	if err := authorizeWeComConversationPeer(ctx, tx, peer, nil, tool != "schedule_reminder"); err != nil {
		return nil, err
	}
	err = tx.QueryRowContext(ctx, `SELECT origin.locale FROM conversation_channel_routes p
 JOIN conversations c ON c.id=p.conversation_id AND c.created_by=p.actor_id AND c.agent_id=p.agent_id
  AND c.group_id IS NOT DISTINCT FROM p.group_id AND c.channel_private
 JOIN conversation_turns origin ON origin.conversation_id=c.id AND origin.actor_id=p.actor_id
 JOIN conversation_channel_participants sender ON sender.turn_id=origin.id
 JOIN tool_calls call ON call.turn_id=origin.id AND call.conversation_id=c.id
 WHERE `+wecomConversationRouteMatch+` AND sender.sender_id=$9 AND origin.id=$10
 AND call.id=$11 AND call.name=$12 AND call.status='pending' AND c.id=$13
 AND origin.source->>'kind'='wecom' AND COALESCE(origin.source->>'test','false')='false' AND NOT (origin.source ? 'reminderId')
 AND origin.source->>'bindingId'=p.binding_id::text AND origin.source->>'connectorId'=p.connector_id::text
 AND origin.source->>'chatType'=p.peer_type AND origin.source->>'peerKey'=$14`,
		append(peer.senderArgs(), job.OriginTurnID, job.ToolCallID, tool, job.ConversationID, peerKey)...).Scan(&job.Locale)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	return tx, nil
}

func (s *ConnectorService) ScheduleInWeComConversation(ctx context.Context, service *reminders.Service,
	peer WeComConversationPeer, job reminders.Reminder) (reminders.Reminder, error) {
	tx, err := s.beginWeComTask(ctx, peer, &job, "schedule_reminder")
	if err != nil {
		return reminders.Reminder{}, err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM conversation_reminders r
 JOIN conversation_channel_routes p ON p.conversation_id=r.conversation_id WHERE p.connector_id=$1 AND p.peer_type=$2 AND p.peer_id=$3
 AND r.expires_at>clock_timestamp() AND r.routine_id IS NULL AND r.tool_call_id<>$4
 AND r.status IN ('pending','submitted')`, peer.ConnectorID, peer.ChatType, peer.ChatID, job.ToolCallID).Scan(&count); err != nil {
		return reminders.Reminder{}, err
	}
	if count >= wecomTaskPeerLimit {
		return reminders.Reminder{}, httpx.NewError(http.StatusConflict, "reminder_limit", "This chat already has 20 pending reminders.")
	}
	reminder, err := service.Schedule(ctx, tx, job)
	if err != nil {
		return reminders.Reminder{}, err
	}
	return reminder, tx.Commit()
}

func (s *ConnectorService) ProposeRoutineInWeComConversation(ctx context.Context, service *reminders.Service,
	peer WeComConversationPeer, job reminders.Reminder, spec schedule.Spec) (string, error) {
	tx, err := s.beginWeComTask(ctx, peer, &job, "schedule_routine")
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM conversation_reminder_series r
 JOIN conversation_channel_routes p ON p.conversation_id=r.conversation_id WHERE p.connector_id=$1 AND p.peer_type=$2 AND p.peer_id=$3 AND r.tool_call_id<>$4
 AND (r.status IN ('active','paused') OR r.status='pending_confirmation' AND r.confirm_by>clock_timestamp())`,
		peer.ConnectorID, peer.ChatType, peer.ChatID, job.ToolCallID).Scan(&count); err != nil {
		return "", err
	}
	if count >= wecomTaskPeerLimit {
		return "", httpx.NewError(http.StatusConflict, "routine_limit", "This chat already has 20 recurring reminders or proposals.")
	}
	id, err := service.ProposeRoutine(ctx, tx, job, spec)
	if err != nil {
		return "", err
	}
	return id, tx.Commit()
}

func (s *ConnectorService) ProposeRoutineEditInWeComConversation(ctx context.Context, service *reminders.Service,
	peer WeComConversationPeer, job reminders.Reminder, routineID string) (reminders.RoutineEdit, error) {
	if !validWeComID(routineID) {
		return reminders.RoutineEdit{}, httpx.ErrNotFound
	}
	tx, err := s.beginWeComTask(ctx, peer, &job, reminders.RoutineEditToolName)
	if err != nil {
		return reminders.RoutineEdit{}, err
	}
	defer tx.Rollback()
	if _, err := lockWeComRoutine(ctx, tx, peer, routineID, false); err != nil {
		return reminders.RoutineEdit{}, err
	}
	edit, err := service.ProposeRoutineEdit(ctx, tx, job, routineID)
	if err != nil {
		return reminders.RoutineEdit{}, err
	}
	return edit, tx.Commit()
}

func (s *ConnectorService) ManageRoutineInWeComConversation(ctx context.Context, service *reminders.Service,
	peer WeComConversationPeer, action, id string) (reminders.Routine, error) {
	if !validWeComID(id) {
		return reminders.Routine{}, httpx.ErrNotFound
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return reminders.Routine{}, err
	}
	defer tx.Rollback()
	if err := authorizeWeComConversationPeer(ctx, tx, peer, nil, true); err != nil {
		return reminders.Routine{}, err
	}
	edit := action == "confirm-edit"
	routineID, err := lockWeComRoutine(ctx, tx, peer, id, edit)
	if err != nil {
		return reminders.Routine{}, err
	}
	var routine reminders.Routine
	if edit {
		routine, err = service.ConfirmRoutineEdit(ctx, tx, routineID, id)
	} else {
		routine, err = service.ManageRoutine(ctx, tx, action, routineID)
	}
	if err != nil {
		return reminders.Routine{}, err
	}
	return routine, tx.Commit()
}

func lockWeComRoutine(ctx context.Context, tx *sql.Tx, peer WeComConversationPeer, id string, edit bool) (string, error) {
	target := `r.id=$10`
	if edit {
		target = `r.id=(SELECT routine_id FROM conversation_routine_edits WHERE id=$10)`
	}
	var routineID string
	err := tx.QueryRowContext(ctx, `SELECT r.id FROM conversation_reminder_series r
 JOIN conversation_channel_routes p ON p.conversation_id=r.conversation_id
 JOIN conversation_channel_participants sender ON sender.turn_id=r.origin_turn_id
 WHERE `+wecomConversationRouteMatch+` AND sender.sender_id=$9 AND `+target+` FOR UPDATE OF r`,
		append(peer.senderArgs(), id)...).Scan(&routineID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", httpx.ErrNotFound
	}
	return routineID, err
}

func (s *ConnectorService) ListRoutinesInWeComConversation(ctx context.Context, service *reminders.Service,
	peer WeComConversationPeer) ([]reminders.Routine, error) {
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := authorizeWeComConversationPeer(ctx, tx, peer, nil, true); err != nil {
		return nil, err
	}
	ids, err := weComRoutineIDs(ctx, tx, `SELECT r.id FROM conversation_reminder_series r
 JOIN conversation_channel_routes p ON p.conversation_id=r.conversation_id
 JOIN conversation_channel_participants sender ON sender.turn_id=r.origin_turn_id
 WHERE `+wecomConversationRouteMatch+` AND sender.sender_id=$9
 AND (r.status IN ('active','paused') OR r.status='pending_confirmation' AND r.confirm_by>clock_timestamp())`, peer.senderArgs()...)
	if err != nil {
		return nil, err
	}
	return service.ListRoutines(ctx, tx, ids)
}

func weComRoutineIDs(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
