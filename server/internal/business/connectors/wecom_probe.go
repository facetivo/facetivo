package connectors

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/google/uuid"
)

type WeComTestInput struct {
	BotID  string `json:"botId"`
	Secret string `json:"secret"`
}

func wecomBotLease(botID string) string { return "wecom-bot:" + botID }

var errWeComTestUnavailable = httpx.NewError(http.StatusUnprocessableEntity, "wecom_test_unavailable", "WeCom did not confirm the connection. Check network access and try again.")

// TestWeCom verifies draft credentials without saving them. WeCom authenticates
// by subscribing; another application using this bot must be stopped first.
func (s *ConnectorService) TestWeCom(ctx context.Context, actor *domain.User, id string, in WeComTestInput) (string, error) {
	if !workspace.CanManage(ctx) {
		return "", httpx.ErrForbidden
	}
	in.BotID = strings.TrimSpace(in.BotID)
	if in.BotID == "" {
		return "", httpx.ValidationError(map[string]string{"botId": "Enter the Bot ID from WeCom."})
	}
	if id == "" && in.Secret == "" {
		return "", httpx.ValidationError(map[string]string{"secret": "Enter the Bot Secret from WeCom."})
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	status, err := s.testWeComCredentials(ctx, actor, id, in)
	if err != nil && ctx.Err() != nil {
		return "", errWeComTestUnavailable
	}
	return status, err
}

func (s *ConnectorService) testWeComCredentials(ctx context.Context, actor *domain.User, id string, in WeComTestInput) (string, error) {
	if id != "" {
		if _, err := uuid.Parse(id); err != nil {
			return "", httpx.ErrNotFound
		}
		current, err := s.Get(ctx, actor, id)
		if err != nil {
			return "", err
		}
		if current.Kind != "wecom" || current.IM == nil {
			return "", httpx.ValidationError(map[string]string{"botId": "Choose a WeCom WebSocket connection."})
		}
		if current.IM.BotID != in.BotID && in.Secret == "" {
			return "", httpx.ValidationError(map[string]string{"secret": "Enter the secret for the new Bot ID."})
		}
	}
	release, acquired, err := s.store.ConnectorLease(ctx, wecomBotLease(in.BotID))
	if err != nil {
		return "", err
	}
	if acquired {
		defer release()
	}
	// Bot IDs are unique across the installation. A foreign scope never supplies
	// credentials or connection details for a test, even when its connection is disabled.
	var owner, status string
	var enabled, running bool
	var sealed []byte
	err = s.store.db.QueryRowContext(ctx, `SELECT c.id::text,c.enabled,c.status,
 CASE WHEN c.id=NULLIF($2,'')::uuid THEN im.secret_ciphertext END,
 CASE WHEN c.id=NULLIF($2,'')::uuid THEN NOT pg_try_advisory_xact_lock(hashtextextended(c.id::text,0)) ELSE false END
 FROM im_connectors im JOIN connectors c ON c.id=im.connector_id WHERE im.bot_id=$1`, in.BotID, id).Scan(&owner, &enabled, &status, &sealed, &running)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	busy := httpx.NewError(http.StatusConflict, "wecom_bot_in_use", "This Bot ID is already in use.")
	if owner != "" && owner != id {
		return "", busy
	}
	if owner != "" {
		if status == "replaced" {
			return "", httpx.NewError(http.StatusConflict, "wecom_session_replaced", "Stop the other client and disable this connection before testing.")
		}
		if enabled && status != "invalid_credentials" {
			if status == "connected" && running {
				if in.Secret == "" {
					return "connected", nil
				}
				original, err := s.cipher.Open(sealed)
				if err == nil {
					same := subtle.ConstantTimeCompare(original, []byte(in.Secret)) == 1
					clear(original)
					if same {
						return "connected", nil
					}
				}
			}
			return "", httpx.NewError(http.StatusConflict, "wecom_disable_before_test", "Disable this connection and save before testing its credentials.")
		}
		if running || !acquired {
			return "", busy
		}
		// Fence the previous worker generation, including deployments using only
		// connector-ID leases, until this temporary subscription is closed.
		end, locked, err := s.store.ConnectorLease(ctx, id)
		if err != nil {
			return "", err
		}
		if !locked {
			return "", busy
		}
		defer end()
		if in.Secret == "" {
			original, err := s.cipher.Open(sealed)
			if err != nil {
				return "", httpx.ValidationError(map[string]string{"secret": "Enter the bot secret again."})
			}
			in.Secret = string(original)
			clear(original)
		}
	}
	if !acquired {
		return "", busy
	}
	if in.Secret == "" {
		return "", httpx.ValidationError(map[string]string{"secret": "Enter the Bot Secret from WeCom."})
	}
	_, closeSocket, err := s.subscribe(ctx, in.BotID, in.Secret)
	if err != nil {
		var rejected wecomCommandRejected
		if errors.Is(err, errInvalidWeComCredentials) {
			return "", httpx.NewError(http.StatusUnprocessableEntity, "wecom_auth_rejected", err.Error())
		}
		if errors.As(err, &rejected) {
			return "", httpx.NewError(http.StatusUnprocessableEntity, "wecom_subscription_rejected", rejected.Error())
		}
		return "", errWeComTestUnavailable
	}
	closeSocket()
	return "verified", nil
}
