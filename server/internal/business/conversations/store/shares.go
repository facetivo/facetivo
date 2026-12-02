package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// shareRecord is the link itself, without the messages: what the reader page needs to know before
// it decides to show anything.
type shareRecord struct {
	Token        string
	Conversation string
	CreatedBy    string
	Title        string
	IncludeTools bool
	CreatedAt    time.Time
	ExpiresAt    time.Time
	RevokedAt    *time.Time
	Items        []byte
}

// MessagesByID reads the chosen messages, and only those in this conversation: a selection of ids
// from elsewhere must not become a way to publish somebody else's thread.
func (r *Repo) MessagesByID(ctx context.Context, conversationID string, ids []string) ([]domain.Message, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+messageColumns+`
		FROM messages WHERE conversation_id = $1 AND id = ANY($2::uuid[])`,
		conversationID, platformdb.UUIDArray(ids))
	if err != nil {
		return nil, fmt.Errorf("read shared messages: %w", err)
	}
	defer rows.Close()
	messages := make([]domain.Message, 0, len(ids))
	for rows.Next() {
		item, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		messages = append(messages, *item)
	}
	return messages, rows.Err()
}

// ToolCallsByIDs reads the calls behind chosen results, through the same projection the transcript
// uses so a shared call looks like the one on screen.
func (r *Repo) ToolCallsByIDs(ctx context.Context, conversationID string, ids []string) ([]domain.ToolCall, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT conversation_tool_json(t)
		FROM tool_calls t WHERE t.conversation_id = $1 AND t.id = ANY($2::uuid[])`,
		conversationID, platformdb.UUIDArray(ids))
	if err != nil {
		return nil, fmt.Errorf("read shared tool calls: %w", err)
	}
	defer rows.Close()
	calls := make([]domain.ToolCall, 0, len(ids))
	for rows.Next() {
		call, err := scanTool(rows)
		if err != nil {
			return nil, err
		}
		calls = append(calls, *call)
	}
	return calls, rows.Err()
}

// CreateShare writes the link and the selection it published in one row: a share with half its
// messages is a page somebody cannot read.
func (r *Repo) CreateShare(ctx context.Context, token, conversationID, createdBy, title string,
	includeTools bool, expiresAt time.Time, items []domain.ShareItem) error {
	encoded, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("encode share items: %w", err)
	}
	conversation := sql.NullString{String: conversationID, Valid: conversationID != ""}
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO conversation_shares
			(token, conversation_id, created_by, title, include_tools, items, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		token, conversation, createdBy, title, includeTools, encoded, expiresAt); err != nil {
		return fmt.Errorf("create share: %w", err)
	}
	return nil
}

func (r *Repo) ShareByToken(ctx context.Context, token string) (*domain.Share, error) {
	var (
		record    shareRecord
		createdAt time.Time
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT token, COALESCE(conversation_id::text, ''), created_by::text, title, include_tools,
		       created_at, expires_at, revoked_at, items
		FROM conversation_shares WHERE token = $1`, token).Scan(&record.Token, &record.Conversation,
		&record.CreatedBy, &record.Title, &record.IncludeTools, &createdAt, &record.ExpiresAt,
		&record.RevokedAt, &record.Items)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read share: %w", err)
	}
	items := make([]domain.ShareItem, 0, 8)
	if len(record.Items) > 0 {
		if err := json.Unmarshal(record.Items, &items); err != nil {
			return nil, fmt.Errorf("decode share items: %w", err)
		}
	}
	return &domain.Share{Token: record.Token, Title: record.Title, CreatedAt: createdAt,
		ExpiresAt: record.ExpiresAt, RevokedAt: record.RevokedAt, CreatedBy: record.CreatedBy,
		Items: items}, nil
}

func (r *Repo) SharesOf(ctx context.Context, conversationID string) ([]domain.ShareSummary, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT s.token, s.title, s.include_tools, s.created_at, s.expires_at,
		       jsonb_array_length(s.items)
		FROM conversation_shares s
		WHERE s.conversation_id = $1 AND s.revoked_at IS NULL AND s.expires_at > now()
		ORDER BY s.created_at DESC`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("list shares: %w", err)
	}
	defer rows.Close()
	shares := make([]domain.ShareSummary, 0, 4)
	for rows.Next() {
		var one domain.ShareSummary
		if err := rows.Scan(&one.Token, &one.Title, &one.IncludeTools, &one.CreatedAt, &one.ExpiresAt, &one.Items); err != nil {
			return nil, fmt.Errorf("scan share: %w", err)
		}
		shares = append(shares, one)
	}
	return shares, rows.Err()
}

func (r *Repo) RevokeShare(ctx context.Context, token string) error {
	result, err := r.db.ExecContext(ctx, `
		UPDATE conversation_shares SET revoked_at = now() WHERE token = $1 AND revoked_at IS NULL`, token)
	if err != nil {
		return fmt.Errorf("revoke share: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}
