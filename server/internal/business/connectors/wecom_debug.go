package connectors

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/google/uuid"
)

const debugChallengeMinutes = 5
const debugDefaultMinutes = 15
const debugMaxMinutes = 120
const weComDebugCommand = "/facetivo debug"
const weComDebugStopCommand = weComDebugCommand + " stop"

type WeComDebugInput struct {
	IncludeHistory bool `json:"includeHistory"`
	Duration       int  `json:"durationMinutes"`
}

type WeComDebugSession struct {
	ID                 string           `json:"id"`
	Status             string           `json:"status"`
	Command            string           `json:"command,omitempty"`
	ChatType           string           `json:"chatType,omitempty"`
	ChatID             string           `json:"chatId,omitempty"`
	IncludeHistory     bool             `json:"includeHistory"`
	Duration           int              `json:"durationMinutes"`
	ChallengeExpiresAt time.Time        `json:"challengeExpiresAt"`
	AuthorizedAt       *time.Time       `json:"authorizedAt,omitempty"`
	ExpiresAt          *time.Time       `json:"expiresAt,omitempty"`
	Items              []WeComDebugItem `json:"items,omitempty"`
	Next               string           `json:"next,omitempty"`
	peerKey            string
	legacyThreadKey    string
}

func (s *ConnectorService) debugConnector(ctx context.Context, actor *domain.User, id string) (*domain.Connector, error) {
	if !workspace.CanManage(ctx) {
		return nil, httpx.ErrForbidden
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, httpx.ErrNotFound
	}
	c, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if c.Kind != "wecom" {
		return nil, httpx.ErrNotFound
	}
	return c, nil
}

func (s *ConnectorService) StartWeComDebug(ctx context.Context, actor *domain.User, id string, in WeComDebugInput) (*WeComDebugSession, error) {
	c, err := s.debugConnector(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if !c.Enabled {
		return nil, httpx.NewError(http.StatusConflict, "wecom_debug_disabled", "Enable the WeCom connection before starting a debug session.")
	}
	if in.Duration == 0 {
		in.Duration = debugDefaultMinutes
	}
	if in.Duration < 1 || in.Duration > debugMaxMinutes {
		return nil, httpx.ValidationError(map[string]string{"durationMinutes": "Enter a duration between 1 and 120 minutes."})
	}
	var raw [18]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	hash := sha256.Sum256([]byte(token))
	item := &WeComDebugSession{ID: platformdb.NewID(), Status: "waiting", IncludeHistory: in.IncludeHistory, Duration: in.Duration}
	err = s.store.db.QueryRowContext(ctx, `INSERT INTO wecom_debug_sessions
 (id,connector_id,connector_revision,actor_id,token_hash,include_history,duration_minutes,challenge_expires_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,now()+$8*interval '1 minute') RETURNING challenge_expires_at`,
		item.ID, c.ID, c.UpdatedAt, actor.ID, hash[:], in.IncludeHistory, in.Duration, debugChallengeMinutes).Scan(&item.ChallengeExpiresAt)
	if err != nil {
		return nil, err
	}
	option := "--no-history"
	if in.IncludeHistory {
		option = "--history"
	}
	item.Command = fmt.Sprintf("%s %s %s --ttl=%dm", weComDebugCommand, token, option, in.Duration)
	return item, nil
}

func (s *ConnectorService) WeComDebug(ctx context.Context, actor *domain.User, connectorID, sessionID, before string) (*WeComDebugSession, error) {
	c, err := s.debugConnector(ctx, actor, connectorID)
	if err != nil {
		return nil, err
	}
	if sessionID != "" {
		if _, err := uuid.Parse(sessionID); err != nil {
			return nil, httpx.ErrNotFound
		}
	}
	var beforeAt *time.Time
	var beforeID string
	if before != "" {
		ts, id, _ := strings.Cut(before, "/")
		parsed, timeErr := time.Parse(time.RFC3339Nano, ts)
		if _, idErr := uuid.Parse(id); timeErr != nil || idErr != nil {
			return nil, httpx.ValidationError(map[string]string{"before": "The debug page cursor is invalid."})
		}
		beforeAt, beforeID = &parsed, id
	}
	return s.store.readWeComDebug(ctx, c, actor.ID, sessionID, beforeAt, beforeID)
}

func (s *ConnectorService) StopWeComDebug(ctx context.Context, actor *domain.User, connectorID, sessionID string) error {
	c, err := s.debugConnector(ctx, actor, connectorID)
	if err != nil {
		return err
	}
	if _, err := uuid.Parse(sessionID); err != nil {
		return httpx.ErrNotFound
	}
	_, err = s.store.db.ExecContext(ctx, `UPDATE wecom_debug_sessions SET revoked_at=now(),token_hash=NULL
 WHERE id=$1 AND connector_id=$2 AND actor_id=$3 AND revoked_at IS NULL`, sessionID, c.ID, actor.ID)
	return err
}

type debugCommand struct {
	token   string
	stop    bool
	history *bool
	minutes *int
}

func parseDebugCommand(text string) (debugCommand, bool, error) {
	remainder, matched := strings.CutPrefix(strings.TrimSpace(text), weComDebugCommand)
	if !matched || (remainder != "" && !strings.HasPrefix(remainder, " ")) {
		return debugCommand{}, false, nil
	}
	args := strings.Fields(remainder)
	invalid := errors.New("invalid debug command")
	if len(args) == 0 {
		return debugCommand{}, true, invalid
	}
	if len(args) == 1 && args[0] == "stop" {
		return debugCommand{stop: true}, true, nil
	}
	token, err := base64.RawURLEncoding.DecodeString(args[0])
	if err != nil || len(token) != 18 {
		return debugCommand{}, true, invalid
	}
	cmd := debugCommand{token: args[0]}
	for _, value := range args[1:] {
		switch {
		case (value == "--history" || value == "--no-history") && cmd.history == nil:
			history := value == "--history"
			cmd.history = &history
		case strings.HasPrefix(value, "--ttl=") && cmd.minutes == nil:
			duration, err := time.ParseDuration(strings.TrimPrefix(value, "--ttl="))
			if err != nil || duration < time.Minute || duration > debugMaxMinutes*time.Minute || duration%time.Minute != 0 {
				return debugCommand{}, true, invalid
			}
			minutes := int(duration / time.Minute)
			cmd.minutes = &minutes
		default:
			return debugCommand{}, true, invalid
		}
	}
	return cmd, true, nil
}

func (s *ConnectorService) handleDebugCommand(ctx context.Context, in Inbound, reply Reply) bool {
	cmd, recognized, parseErr := parseDebugCommand(in.Content)
	if !recognized {
		return false
	}
	if err := s.AuthorizeInbound(ctx, in); err != nil {
		return true
	}
	response := "用法：" + weComDebugCommand + " <令牌> [--history | --no-history] [--ttl=15m]，或 " + weComDebugStopCommand + "。"
	if parseErr == nil {
		peer := domain.WeComPeerKey(in.ChatType, in.ChatID)
		if cmd.stop {
			_, err := s.store.db.ExecContext(ctx, `UPDATE wecom_debug_sessions SET revoked_at=now(),token_hash=NULL
 WHERE connector_id=$1 AND peer_key=$2 AND revoked_at IS NULL AND expires_at>now()`, in.ConnectorID, peer)
			if err == nil {
				response = "本聊天的调试授权已撤销。"
			} else {
				response = "未能撤销调试授权，请重试。"
			}
		} else {
			history, minutes, err := s.store.authorizeDebug(ctx, in, peer, cmd)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				response = "该调试令牌无效、已使用或已过期。"
			case err != nil:
				response = "未能开启调试，请重新获取令牌后重试。"
			default:
				scope := "授权后与机器人的对话"
				if history {
					scope = "可关联的历史及后续与机器人的对话"
				}
				response = fmt.Sprintf("已授权调试发起人查看本聊天中%s及回复诊断，有效期 %d 分钟。发送 %s 可撤销。", scope, minutes, weComDebugStopCommand)
			}
		}
	}
	if err := reply(ctx, response, true); err != nil {
		debugLog(ctx, in.ConnectorID, err)
	}
	return true
}
