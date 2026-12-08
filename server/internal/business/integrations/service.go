package integrations

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/schedule"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

type WeComReplyMode string

const (
	WeComReplyOff       WeComReplyMode = "off"
	WeComReplyTool      WeComReplyMode = "tool"
	WeComReplyAssistant WeComReplyMode = "assistant"
)

type Binding struct {
	CredentialFingerprint string            `json:"-"`
	GroupID               string            `json:"groupId,omitempty"`
	ID                    string            `json:"id"`
	CreatedBy             string            `json:"-"`
	OwnerType             string            `json:"ownerType"`
	OwnerID               string            `json:"ownerId"`
	Kind                  string            `json:"kind"`
	Name                  string            `json:"name"`
	Enabled               bool              `json:"enabled"`
	ConnectionID          string            `json:"connectionId,omitempty"`
	Recipient             *Recipient        `json:"recipient,omitempty"`
	Schedule              *Schedule         `json:"schedule,omitempty"`
	Schema                json.RawMessage   `json:"schema,omitempty"`
	Condition             *Condition        `json:"condition,omitempty"`
	Input                 string            `json:"input,omitempty"`
	Instructions          string            `json:"instructions,omitempty"`
	Context               string            `json:"context,omitempty"`
	CheckpointID          string            `json:"checkpointId,omitempty"`
	OutboundEnabled       bool              `json:"outboundEnabled"`
	ReplyMode             WeComReplyMode    `json:"replyMode,omitempty"`
	OutboundInstructions  string            `json:"outboundInstructions,omitempty"`
	NextRuns              []time.Time       `json:"nextRuns,omitempty"`
	OwnerName             string            `json:"ownerName,omitempty"`
	OwnerNames            map[string]string `json:"ownerNames,omitempty"`
	OwnerGroupID          string            `json:"ownerGroupId,omitempty"`

	AllowRecurringReminders bool `json:"allowRecurringReminders,omitempty"`
}

func (b Binding) WeComReplyMode() WeComReplyMode {
	if b.Kind != "wecom" {
		return WeComReplyOff
	}
	switch b.ReplyMode {
	case WeComReplyTool, WeComReplyAssistant:
		return b.ReplyMode
	case "":
		// Configurations saved before reply modes only have the on/off flag.
		if b.OutboundEnabled {
			return WeComReplyTool
		}
	}
	return WeComReplyOff
}

type Recipient struct {
	ChatType string `json:"chatType"`
	ChatID   string `json:"chatId"`
}

type Run struct {
	DeliveryStatus       string            `json:"deliveryStatus"`
	SourceRemoved        bool              `json:"sourceRemoved,omitempty"`
	RetryableDeliveryIDs []string          `json:"retryableDeliveryIds,omitempty"`
	GroupID              string            `json:"groupId,omitempty"`
	ID                   string            `json:"id"`
	BindingID            string            `json:"bindingId"`
	EventID              string            `json:"eventId"`
	OwnerType            string            `json:"ownerType"`
	OwnerID              string            `json:"ownerId"`
	Name                 string            `json:"name"`
	Kind                 string            `json:"kind"`
	Status               string            `json:"status"`
	TurnID               string            `json:"turnId,omitempty"`
	ConversationID       string            `json:"conversationId,omitempty"`
	Error                string            `json:"error,omitempty"`
	CreatedAt            time.Time         `json:"createdAt"`
	Payload              json.RawMessage   `json:"payload,omitempty"`
	Input                string            `json:"input,omitempty"`
	Output               string            `json:"output,omitempty"`
	ToolCalls            []domain.ToolCall `json:"toolCalls,omitempty"`
	ChannelTools         []domain.ToolSpec `json:"channelTools,omitempty"`
	DeliveryRetries      []DeliveryRetry   `json:"deliveryRetries,omitempty"`
	CanRetry             bool              `json:"canRetry,omitempty"`
	Test                 bool              `json:"test,omitempty"`
}

type Endpoint struct {
	GroupID   string    `json:"groupId,omitempty"`
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

type Index struct {
	Bindings                     []Binding  `json:"bindings"`
	Endpoints                    []Endpoint `json:"endpoints"`
	Runs                         []Run      `json:"runs"`
	OccupiedInboundConnectionIDs []string   `json:"occupiedInboundConnectionIds"`
}

type Runner interface {
	CheckIntegrationTarget(ctx context.Context, actor, targetType, targetID, checkpointID string) error
	StartIntegration(ctx context.Context, actor string, in conversations.IntegrationTurnInput) (*conversations.TurnSubmission, error)
	IntegrationRun(ctx context.Context, actor, turnID string) (*conversations.IntegrationTurnDetail, error)
}

type ConnectionReader func(context.Context, string, string) (*domain.Connector, error)

type Service struct {
	db          *sql.DB
	runner      Runner
	connections ConnectionReader
	cipher      *secret.Cipher
	send        DeliverySender
}

func New(db *sql.DB, runner Runner, connectors ConnectionReader, cipher *secret.Cipher) *Service {
	return &Service{db: db, runner: runner, connections: connectors, cipher: cipher}
}

func validateID(raw string) bool { id, err := uuid.Parse(raw); return err == nil && id.String() == raw }

func (s *Service) SaveBinding(ctx context.Context, actor, id string, b Binding) (Binding, error) {
	b.ID, b.CreatedBy, b.GroupID, b.NextRuns = id, actor, workspace.Group(ctx), nil
	if !canManageBinding(ctx, b) {
		return b, httpx.ErrForbidden
	}
	b.OwnerName, b.OwnerNames, b.OwnerGroupID = "", nil, ""
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" || len(b.Name) > 240 {
		return b, httpx.ValidationError(map[string]string{"name": "Enter a connection rule name, up to 240 bytes."})
	}
	if b.OwnerType != "agent" && b.OwnerType != "conversation" || !validateID(b.OwnerID) {
		return b, httpx.ValidationError(map[string]string{"ownerId": "Choose an agent or a conversation."})
	}
	if b.Kind != "send" {
		if b.OwnerType != "agent" {
			return b, httpx.ValidationError(map[string]string{"ownerId": "Choose an Agent for this trigger."})
		}
		if b.Context == "" {
			b.Context = "fresh"
		}
		continuing := b.Kind == "wecom" && b.Context == "external" || b.Kind == "schedule" && b.Context == "continuous"
		if b.CheckpointID != "" || (b.Context != "fresh" && !continuing) {
			return b, httpx.ValidationError(map[string]string{"context": "Choose an available conversation mode for this trigger."})
		}
	}
	if b.Recipient != nil {
		b.Recipient.ChatID = strings.TrimSpace(b.Recipient.ChatID)
	}
	var savedSchema json.RawMessage
	if id != "" {
		previous, err := s.binding(ctx, s.db, actor, id)
		if err != nil {
			return b, err
		}
		if previous.OwnerType != b.OwnerType || previous.OwnerID != b.OwnerID || previous.Kind != b.Kind {
			return b, httpx.ValidationError(map[string]string{"kind": "The binding owner and channel type cannot change."})
		}
		savedSchema = previous.Schema
		if b.Kind == "wecom" && b.ReplyMode == "" && b.OutboundEnabled && previous.WeComReplyMode() == WeComReplyAssistant {
			b.ReplyMode = WeComReplyAssistant
		}
		if b.Kind == "send" {
			if previous.ConnectionID != b.ConnectionID {
				return b, httpx.ValidationError(map[string]string{"connectionId": "Choose a new declaration to change where messages are sent."})
			}
			if previous.Recipient == nil && b.Recipient != nil || previous.Recipient != nil &&
				(b.Recipient == nil || *previous.Recipient != *b.Recipient) {
				return b, httpx.ValidationError(map[string]string{"recipient": "Choose a new declaration to change where messages are sent."})
			}
		}
	}
	if len(b.OutboundInstructions) > 4000 {
		return b, httpx.ValidationError(map[string]string{"outboundInstructions": "Enter outbound conditions of at most 4000 bytes."})
	}
	if b.ReplyMode != "" && (b.Kind != "wecom" ||
		(b.ReplyMode != WeComReplyOff && b.ReplyMode != WeComReplyTool && b.ReplyMode != WeComReplyAssistant)) {
		return b, httpx.ValidationError(map[string]string{"replyMode": "Choose a valid WeCom reply mode."})
	}
	if b.Kind == "wecom" {
		b.ReplyMode = b.WeComReplyMode()
		b.OutboundEnabled = b.ReplyMode != WeComReplyOff
	}
	b.AllowRecurringReminders = b.Kind == "wecom" && b.OutboundEnabled && b.AllowRecurringReminders
	if len(b.Input) > 8000 || len(b.Instructions) > 8000 {
		return b, httpx.ValidationError(map[string]string{"input": "The input template and instructions are too long."})
	}
	var next *time.Time
	switch b.Kind {
	case "schedule":
		b.ConnectionID = ""
		if b.Schedule == nil {
			return b, httpx.ValidationError(map[string]string{"schedule": "Choose an execution schedule."})
		}
		plan, err := schedule.Compile(*b.Schedule)
		if err != nil {
			return b, httpx.ValidationError(map[string]string{"schedule": err.Error()})
		}
		if b.Enabled {
			if once := plan.Once(); once != nil {
				when := once.UTC()
				next = &when
			} else if times := plan.Next(time.Now(), 1); len(times) > 0 {
				next = &times[0]
			}
		}
	case "webhook", "wecom", "send":
		b.Schedule = nil
		if !validateID(b.ConnectionID) {
			return b, httpx.ValidationError(map[string]string{"connectionId": "Choose a connection."})
		}
		if b.Kind == "webhook" {
			if _, _, err := s.endpoint(ctx, actor, b.ConnectionID); err != nil {
				return b, err
			}
		} else {
			conn, err := s.connections(ctx, actor, b.ConnectionID)
			if err != nil {
				return b, translate(err)
			}
			if b.Kind == "wecom" && conn.Kind != "wecom" || b.Kind == "send" && conn.Kind != "wecom" && conn.Kind != "wecom_webhook" && conn.Kind != "custom_webhook" {
				return b, httpx.ValidationError(map[string]string{"connectionId": "Choose a connection of the correct type."})
			}
			if b.Kind == "send" && conn.Kind == "wecom" {
				if id == "" {
					if err := s.checkRecipient(ctx, conn, b.Recipient); err != nil {
						return b, err
					}
				}
			} else {
				b.Recipient = nil
			}
		}
	default:
		return b, httpx.ValidationError(map[string]string{"kind": "Choose a channel type."})
	}
	if b.Kind == "send" {
		b.Schema, b.Condition, b.Input, b.Context, b.CheckpointID = nil, nil, "", "", ""
		b.OutboundEnabled = true
	} else {
		b.Recipient = nil
		b.Schema = defaultSchemas[b.Kind]
		// Keep any previously stored Webhook validation when editing its trigger.
		if b.Kind == "webhook" && len(savedSchema) != 0 && string(savedSchema) != "null" {
			b.Schema = savedSchema
		}
		if err := validateContract(b); err != nil {
			return b, err
		}
		if b.Kind != "wecom" {
			b.OutboundEnabled, b.OutboundInstructions = false, ""
		}
	}
	if err := s.runner.CheckIntegrationTarget(ctx, actor, b.OwnerType, b.OwnerID, b.CheckpointID); err != nil {
		return b, translate(err)
	}
	if b.ID == "" {
		b.ID = platformdb.NewID()
	}
	data, err := json.Marshal(b)
	if err != nil {
		return b, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return b, err
	}
	defer tx.Rollback()
	if b.Kind == "webhook" {
		var endpoint string
		err := tx.QueryRowContext(ctx, `SELECT id::text FROM integration_endpoints
 WHERE id=$1 AND (owner_id=$2 OR group_id IS NOT NULL) AND group_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid FOR KEY SHARE`, b.ConnectionID, actor, b.GroupID).Scan(&endpoint)
		if err != nil {
			return b, translate(err)
		}
	} else if b.Kind == "wecom" || b.Kind == "send" {
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id::text FROM connectors WHERE id=$1
 AND (group_id IS NOT NULL OR owner_id=$2) AND group_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid FOR KEY SHARE`, b.ConnectionID, actor, b.GroupID).Scan(&id)
		if err != nil {
			return b, translate(err)
		}
	}
	if id == "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO integration_bindings
 (id,created_by,owner_type,owner_id,kind,name,enabled,connection_id,config,next_at,group_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')::uuid,$9,$10,NULLIF($11,'')::uuid)`, b.ID, actor, b.OwnerType, b.OwnerID, b.Kind, b.Name, b.Enabled, b.ConnectionID, data, next, b.GroupID)
	} else {
		var result sql.Result
		// New events run under the manager who saved the current rule. Each queued
		// run retains its own execution identity and configuration snapshot.
		result, err = tx.ExecContext(ctx, `UPDATE integration_bindings SET created_by=$2,name=$3,enabled=$4,connection_id=NULLIF($5,'')::uuid,
 config=$6,next_at=$7,updated_at=now() WHERE id=$1 AND (created_by=$2 OR (group_id IS NOT NULL AND owner_type='agent')) AND group_id IS NOT DISTINCT FROM NULLIF($8,'')::uuid`, b.ID, actor, b.Name, b.Enabled, b.ConnectionID, data, next, b.GroupID)
		if err == nil {
			err = requireUpdated(result)
		}
	}
	if err != nil {
		var duplicate *pgconn.PgError
		if errors.As(err, &duplicate) && duplicate.Code == "23505" {
			switch duplicate.ConstraintName {
			case "integration_bindings_outbound_destination":
				return b, httpx.ValidationError(map[string]string{"connectionId": "This destination already has a declaration here."})
			case "integration_bindings_inbound_connection":
				const message = "This connection is already assigned to an inbound trigger."
				return b, &httpx.Error{Status: http.StatusConflict, Code: "inbound_connection_already_bound",
					Message: message, Fields: map[string]string{"connectionId": message}}
			}
		}
		return b, translate(err)
	}
	if id != "" && b.Kind == "wecom" {
		if err := connectors.RevokeWeComConversationRoutines(ctx, tx, b.ID); err != nil {
			return b, translate(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return b, translate(err)
	}
	return withPreview(b, time.Now()), nil
}

func canManageBinding(ctx context.Context, b Binding) bool {
	return workspace.CanManage(ctx) || (b.Kind == "send" && b.OwnerType == "conversation")
}

func (s *Service) DeleteBinding(ctx context.Context, actor, id string) error {
	if !validateID(id) {
		return httpx.ErrNotFound
	}
	b, err := s.binding(ctx, s.db, actor, id)
	if err != nil {
		return err
	}
	if !canManageBinding(ctx, b) {
		return httpx.ErrForbidden
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM integration_bindings b WHERE `+bindingVisible+` AND b.id=$3`, actor, workspace.Group(ctx), id)
	if err != nil {
		return err
	}
	return requireUpdated(result)
}

func (s *Service) CreateEndpoint(ctx context.Context, actor, name string) (Endpoint, string, error) {
	e := Endpoint{ID: platformdb.NewID(), Name: strings.TrimSpace(name), GroupID: workspace.Group(ctx)}
	if !workspace.CanManage(ctx) {
		return e, "", httpx.ErrForbidden
	}
	if e.Name == "" || len(e.Name) > 240 {
		return e, "", httpx.ValidationError(map[string]string{"name": "Enter an endpoint name, up to 240 bytes."})
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return e, "", err
	}
	plain := hex.EncodeToString(key[:])
	sealed, err := s.cipher.Seal([]byte(plain))
	if err != nil {
		return e, "", err
	}
	err = s.db.QueryRowContext(ctx, `INSERT INTO integration_endpoints(id,owner_id,name,secret_ciphertext,group_id) VALUES($1,CASE WHEN NULLIF($5,'') IS NULL THEN $2::uuid ELSE NULL END,$3,$4,NULLIF($5,'')::uuid) RETURNING created_at`, e.ID, actor, e.Name, sealed, e.GroupID).Scan(&e.CreatedAt)
	return e, plain, err
}

func (s *Service) DeleteEndpoint(ctx context.Context, actor, id string) error {
	if !workspace.CanManage(ctx) {
		return httpx.ErrForbidden
	}
	if !validateID(id) {
		return httpx.ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `DELETE FROM integration_endpoints WHERE id=$1 AND (group_id IS NOT NULL OR owner_id=$2) AND group_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid`, id, actor, workspace.Group(ctx))
	if err != nil {
		return err
	}
	if err = requireUpdated(result); err != nil {
		return err
	}
	if err := connectors.DetachInboundTriggers(ctx, tx, id, "webhook"); err != nil {
		return err
	}
	return tx.Commit()
}

func withPreview(b Binding, now time.Time) Binding {
	if b.Schedule != nil {
		if plan, err := schedule.Compile(*b.Schedule); err == nil {
			b.NextRuns = plan.Next(now, 3)
		}
	}
	return b
}

func requireUpdated(result sql.Result) error {
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return httpx.ErrNotFound
	}
	return err
}

func translate(err error) error {
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	var state interface{ SQLState() string }
	if errors.As(err, &state) && state.SQLState() == "23505" {
		return httpx.NewError(http.StatusConflict, "channel_already_bound", "This connection already has an active binding.")
	}
	return err
}

func PrepareWeComInput(binding Binding, text, chatType, quotedContent string) (string, bool, error) {
	raw, _ := json.Marshal(map[string]string{"text": text, "chatType": chatType})
	var prefix string
	if quotedContent != "" {
		quotedContent = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(quotedContent)
		prefix = "引用的企业微信消息\n\n> " + strings.ReplaceAll(quotedContent, "\n", "\n> ")
	}
	input, matched, err := prepareInputWithPrefix(binding, raw, prefix)
	if err != nil {
		return "", false, httpx.ValidationError(map[string]string{"payload": err.Error()})
	}
	return input, matched, nil
}

func signWebhook(raw []byte, stamp string, key []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(stamp + "."))
	mac.Write(raw)
	return mac.Sum(nil)
}

func failureMessage(err error) string {
	if err == nil {
		return ""
	}
	var public *httpx.Error
	if errors.As(err, &public) && public.Status < 500 {
		return public.Error()
	}
	return "The integration could not be submitted. Check the binding and try again."
}
