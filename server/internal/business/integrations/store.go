package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/integrationruns"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/google/uuid"
)

func (s *Service) checkRecipient(ctx context.Context, conn *domain.Connector, target *Recipient) error {
	choose := httpx.ValidationError(map[string]string{"recipient": "Choose a WeCom chat that the bot has seen and is allowed to message."})
	if target == nil || conn.IM == nil {
		return choose
	}
	target.ChatID = strings.TrimSpace(target.ChatID)
	if target.ChatID == "" || (target.ChatType != "single" && target.ChatType != "group") {
		return choose
	}
	if target.ChatType == "group" && !slices.Contains(conn.IM.AllowedChats, target.ChatID) {
		return choose
	}
	var known bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM im_destinations WHERE connector_id=$1 AND chat_type=$2 AND chat_id=$3)`,
		conn.ID, target.ChatType, target.ChatID).Scan(&known); err != nil {
		return err
	}
	if !known {
		return choose
	}
	return nil
}

// Team Agent declarations are shared. Declarations on a conversation always
// belong to its author, including conversations opened in a team.
const bindingVisible = `b.group_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid
 AND (b.created_by=$1 OR (b.group_id IS NOT NULL AND b.owner_type='agent'))`
const bindingColumns = `b.config,b.created_by::text,COALESCE(b.group_id::text,'')`

func (s *Service) Outbound(ctx context.Context, actor, ownerType, ownerID string) ([]Binding, error) {
	if err := s.runner.CheckIntegrationTarget(ctx, actor, ownerType, ownerID, ""); err != nil {
		return nil, translate(err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+bindingColumns+` FROM integration_bindings b WHERE `+bindingVisible+`
 AND b.owner_type=$3 AND b.owner_id=$4 AND b.kind='send' ORDER BY b.name,b.id`, actor, workspace.Group(ctx), ownerType, ownerID)
	if err != nil {
		return nil, err
	}
	return readBindings(rows)
}

type storeReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readBinding(raw []byte, actor, group string) (Binding, error) {
	var b Binding
	err := json.Unmarshal(raw, &b)
	b.CreatedBy, b.GroupID = actor, group
	if b.Kind == "wecom" && len(b.Schema) == 0 {
		b.Schema = defaultSchemas["wecom"]
	}
	return b, err
}

func scanBinding(row scanner) (Binding, error) {
	var raw []byte
	var actor, group string
	if err := row.Scan(&raw, &actor, &group); err != nil {
		return Binding{}, translate(err)
	}
	return readBinding(raw, actor, group)
}

func (s *Service) binding(ctx context.Context, db storeReader, actor, id string) (Binding, error) {
	if !validateID(id) {
		return Binding{}, httpx.ErrNotFound
	}
	return scanBinding(db.QueryRowContext(ctx, `SELECT `+bindingColumns+` FROM integration_bindings b WHERE `+bindingVisible+` AND b.id=$3`, actor, workspace.Group(ctx), id))
}

func readBindings(rows *sql.Rows) ([]Binding, error) {
	defer rows.Close()
	items := []Binding{}
	for rows.Next() {
		b, err := scanBinding(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, b)
	}
	return items, rows.Err()
}

// ToolChannelID binds the turn's frozen arguments to the exact HTTP destination credentials.
// A new credential cannot receive a message addressed to an earlier version.
func (b Binding) ToolChannelID() string {
	if b.CredentialFingerprint == "" {
		return b.ID // A socket declaration's bot and recipient are immutable.
	}
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(b.ID+":"+b.CredentialFingerprint)).String()
}

func (s *Service) OutboundBindings(ctx context.Context, actorID, agentID, conversationID string) ([]Binding, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+bindingColumns+`,
 CASE WHEN c.kind='wecom' THEN '' ELSE encode(sha256(im.secret_ciphertext),'hex') END
 FROM integration_bindings b JOIN connectors c ON c.id=b.connection_id
 AND c.group_id IS NOT DISTINCT FROM b.group_id AND (b.group_id IS NOT NULL OR c.owner_id=b.created_by)
 JOIN im_connectors im ON im.connector_id=c.id
 WHERE `+bindingVisible+` AND c.enabled AND c.status NOT IN ('invalid_credentials','replaced') AND b.kind='send'
 AND (b.owner_type='agent' AND b.owner_id=NULLIF($3,'')::uuid OR b.owner_type='conversation' AND b.owner_id=NULLIF($4,'')::uuid)
 ORDER BY b.owner_type DESC,b.name,b.id`, actorID, workspace.Group(ctx), agentID, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bindings := []Binding{}
	for rows.Next() {
		var raw []byte
		var actor, group, version string
		if err := rows.Scan(&raw, &actor, &group, &version); err != nil {
			return nil, err
		}
		b, err := readBinding(raw, actor, group)
		if err != nil {
			return nil, err
		}
		b.CredentialFingerprint = version
		bindings = append(bindings, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	allowed := bindings[:0]
	destinations := make(map[[3]string]bool, len(bindings))
	for _, binding := range bindings {
		err := s.runner.CheckIntegrationTarget(ctx, actorID, binding.OwnerType, binding.OwnerID, "")
		if errors.Is(err, httpx.ErrNotFound) || errors.Is(err, httpx.ErrForbidden) {
			continue
		}
		if err != nil {
			return nil, err
		}
		key := [3]string{binding.ConnectionID}
		if binding.Recipient != nil {
			key[1], key[2] = binding.Recipient.ChatType, binding.Recipient.ChatID
			conn, err := s.connections(ctx, actorID, binding.ConnectionID)
			if errors.Is(err, platformdb.ErrNotFound) || errors.Is(err, httpx.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if err = s.checkRecipient(ctx, conn, binding.Recipient); err != nil {
				var invalid *httpx.Error
				if errors.As(err, &invalid) && invalid.Status < 500 {
					continue
				}
				return nil, err
			}
		}
		if destinations[key] {
			continue
		}
		destinations[key] = true
		if binding.Enabled {
			allowed = append(allowed, binding)
		}
	}
	return allowed, nil
}

func (s *Service) ActiveWeComBinding(ctx context.Context, actorID, connectorID string) (*Binding, error) {
	b, err := scanBinding(s.db.QueryRowContext(ctx, `SELECT `+bindingColumns+` FROM integration_bindings b JOIN connectors c ON c.id=b.connection_id
 WHERE c.group_id IS NOT DISTINCT FROM b.group_id AND b.group_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid
 AND (b.group_id IS NOT NULL OR (c.owner_id=NULLIF($1,'')::uuid AND b.created_by=c.owner_id)) AND b.connection_id=$2
 AND b.kind='wecom' AND b.enabled AND b.owner_type='agent'`, actorID, connectorID, workspace.Group(ctx)))
	if errors.Is(err, httpx.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Service) endpoint(ctx context.Context, actor, id string) (Endpoint, []byte, error) {
	var e Endpoint
	var sealed []byte
	err := s.db.QueryRowContext(ctx, `SELECT id::text,name,created_at,secret_ciphertext,COALESCE(group_id::text,'') FROM integration_endpoints WHERE id=$1 AND group_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid AND (group_id IS NOT NULL OR owner_id=$2)`, id, actor, workspace.Group(ctx)).Scan(&e.ID, &e.Name, &e.CreatedAt, &sealed, &e.GroupID)
	return e, sealed, translate(err)
}

func (s *Service) Index(ctx context.Context, actor string) (Index, error) {
	return s.index(ctx, actor, true)
}

func (s *Service) index(ctx context.Context, actor string, includeRuns bool) (Index, error) {
	index := Index{Endpoints: []Endpoint{}, Runs: []Run{}}
	rows, err := s.db.QueryContext(ctx, `SELECT b.config
 || CASE WHEN a.id IS NOT NULL THEN jsonb_build_object('ownerName',COALESCE(a.name->>a.default_locale,''),'ownerNames',a.name,'ownerGroupId',a.group_id)
         WHEN c.id IS NOT NULL THEN jsonb_build_object('ownerName',c.title,'ownerGroupId',c.group_id)
         ELSE '{}'::jsonb END,b.created_by::text,COALESCE(b.group_id::text,'')
 FROM integration_bindings b
 LEFT JOIN agents a ON b.owner_type='agent' AND a.id=b.owner_id
 LEFT JOIN conversations c ON b.owner_type='conversation' AND c.id=b.owner_id AND c.created_by=b.created_by
 WHERE `+bindingVisible+` ORDER BY b.name,b.id`, actor, workspace.Group(ctx))
	if err != nil {
		return index, err
	}
	index.Bindings, err = readBindings(rows)
	if err != nil {
		return index, err
	}
	now := time.Now()
	visible := index.Bindings[:0]
	for _, b := range index.Bindings {
		if err := s.runner.CheckIntegrationTarget(ctx, actor, b.OwnerType, b.OwnerID, ""); err != nil {
			if !errors.Is(err, httpx.ErrNotFound) && !errors.Is(err, httpx.ErrForbidden) && !errors.Is(err, platformdb.ErrNotFound) {
				return index, err
			}
			// A creator can remove a stale rule. A shared rule must not disclose an
			// unavailable Agent's instructions, template, checkpoint, or target ID.
			if actor != b.CreatedBy {
				continue
			}
			b.OwnerName, b.OwnerNames, b.OwnerGroupID = "", nil, ""
		}
		visible = append(visible, withPreview(b, now))
	}
	index.Bindings = visible
	index.OccupiedInboundConnectionIDs, err = s.occupiedInboundConnections(ctx, actor)
	if err != nil {
		return index, err
	}
	err = s.endpoints(ctx, actor, &index)
	if err != nil {
		return index, err
	}
	if includeRuns {
		history, err := s.ListRuns(ctx, actor, "", 1, 100)
		index.Runs = history.Items
		return index, err
	}
	return index, nil
}

// Reservation is independent of access to the trigger's target. Include just the
// IDs of connections visible in this workspace, even for private conversations.
func (s *Service) occupiedInboundConnections(ctx context.Context, actor string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id::text FROM (
    SELECT id, group_id, owner_id, 'wecom' AS kind FROM connectors WHERE kind='wecom'
    UNION ALL
    SELECT id, group_id, owner_id, 'webhook' AS kind FROM integration_endpoints
 ) c JOIN integration_bindings b ON b.kind=c.kind AND b.connection_id=c.id
 WHERE c.group_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid
 AND b.group_id IS NOT DISTINCT FROM c.group_id
 AND (c.group_id IS NOT NULL OR (c.owner_id=$1 AND b.created_by=c.owner_id))
 ORDER BY c.id`, actor, workspace.Group(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Service) endpoints(ctx context.Context, actor string, index *Index) error {
	rows, err := s.db.QueryContext(ctx, `SELECT id::text,name,created_at,COALESCE(group_id::text,'') FROM integration_endpoints WHERE group_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid AND (group_id IS NOT NULL OR owner_id=$1) ORDER BY name,id`, actor, workspace.Group(ctx))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var one Endpoint
		if err := rows.Scan(&one.ID, &one.Name, &one.CreatedAt, &one.GroupID); err != nil {
			return err
		}
		index.Endpoints = append(index.Endpoints, one)
	}
	return rows.Err()
}

type RunPage struct {
	Items    []Run `json:"items"`
	Total    int   `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
}

const runColumns = `h.id::text,COALESCE(h.binding_id::text,''),h.binding,h.event_id,h.status,
 COALESCE(h.turn_id::text,''),COALESCE(h.conversation_id::text,''),h.error,h.created_at,h.retryable,h.test,
 COALESCE(h.group_id::text,''),h.source_removed,COALESCE(h.final_delivery_status,'')`
const historyScope = `created_by=$1 AND group_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid
 AND (test OR binding->>'kind' IS DISTINCT FROM 'wecom')
 AND NOT EXISTS (SELECT 1 FROM conversations private_chat WHERE private_chat.id=conversation_id AND private_chat.wecom_private)`
const historySearch = ` AND ($3='' OR strpos(lower(binding->>'name'),lower($3))>0 OR strpos(lower(event_id),lower($3))>0)`
const runHistory = `WITH history AS (` + integrationruns.History + `) `

func (s *Service) ListRuns(ctx context.Context, actor, search string, page, size int) (RunPage, error) {
	page, size = platformdb.ClampPage(page, size)
	result := RunPage{Items: []Run{}, Page: page, PageSize: size}
	group, search := workspace.Group(ctx), strings.TrimSpace(search)
	err := s.db.QueryRowContext(ctx, runHistory+`SELECT count(*) FROM history WHERE `+historyScope+historySearch, actor, group, search).Scan(&result.Total)
	if err != nil || result.Total == 0 || page-1 > (result.Total-1)/size {
		return result, err
	}
	// Select and order the requested page before resolving its delivery outcomes.
	rows, err := s.db.QueryContext(ctx, runHistory+`SELECT `+runColumns+` FROM history h WHERE `+historyScope+historySearch+
		` ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $5`,
		actor, group, search, size, (page-1)*size)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	var turnIDs []string
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return result, err
		}
		run.CanRetry = run.CanRetry && workspace.CanManage(ctx)
		if run.TurnID != "" && run.DeliveryStatus == "" {
			turnIDs = append(turnIDs, run.TurnID)
		}
		result.Items = append(result.Items, run)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	statuses, err := integrationruns.DeliveryStatuses(ctx, s.db, turnIDs)
	for i := range result.Items {
		setRunDeliveryStatus(&result.Items[i], statuses)
	}
	return result, err
}

type scanner interface{ Scan(...any) error }

func scanRun(row scanner, extra ...any) (Run, error) {
	var run Run
	var raw []byte
	args := []any{&run.ID, &run.BindingID, &raw, &run.EventID, &run.Status, &run.TurnID, &run.ConversationID, &run.Error, &run.CreatedAt, &run.CanRetry, &run.Test, &run.GroupID, &run.SourceRemoved, &run.DeliveryStatus}
	if err := row.Scan(append(args, extra...)...); err != nil {
		return run, translate(err)
	}
	b, err := readBinding(raw, "", run.GroupID)
	run.OwnerType, run.OwnerID, run.Name, run.Kind = b.OwnerType, b.OwnerID, b.Name, b.Kind
	if run.Test {
		run.DeliveryStatus = "test"
	}
	return run, err
}

func setRunDeliveryStatus(run *Run, statuses map[string]string) {
	if run.DeliveryStatus == "" {
		run.DeliveryStatus = integrationruns.DeliveryStatus(statuses, run.TurnID)
	}
}

func (s *Service) GetRun(ctx context.Context, actor, id string) (Run, error) {
	if !validateID(id) {
		return Run{}, httpx.ErrNotFound
	}
	var payload []byte
	var input string
	run, err := scanRun(s.db.QueryRowContext(ctx, runHistory+`SELECT `+runColumns+`,h.payload,h.input FROM history h`+
		` WHERE h.id=$3 AND `+historyScope, actor, workspace.Group(ctx), id), &payload, &input)
	if err != nil {
		return run, err
	}
	var statuses map[string]string
	if run.TurnID != "" && run.DeliveryStatus == "" {
		statuses, err = integrationruns.DeliveryStatuses(ctx, s.db, []string{run.TurnID})
		if err != nil {
			return run, err
		}
	}
	setRunDeliveryStatus(&run, statuses)
	run.CanRetry = run.CanRetry && workspace.CanManage(ctx)
	if !run.SourceRemoved {
		run.Payload, run.Input = payload, input
	}
	if run.TurnID != "" {
		detail, err := s.runner.IntegrationRun(ctx, actor, run.TurnID)
		if err != nil {
			return run, err
		}
		run.ChannelTools = detail.Turn.ChannelTools
		if detail.Input != nil {
			run.Input = detail.Input.Content
		}
		for _, call := range detail.ToolCalls {
			if call.Name == "channel_send" || call.Name == "channel_reply" {
				run.ToolCalls = append(run.ToolCalls, call)
			}
		}
		run.DeliveryRetries, err = s.deliveries(ctx, run.TurnID)
		if err != nil {
			return run, err
		}
		for _, message := range detail.Output {
			if message.Role != domain.RoleAssistant {
				continue
			}
			if run.Output != "" {
				run.Output += "\n\n"
			}
			run.Output += message.Content
		}
	}
	run.RetryableDeliveryIDs, err = s.retryableDeliveries(ctx, actor, run)
	return run, err
}
