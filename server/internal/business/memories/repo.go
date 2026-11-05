package memories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

const memoryColumns = `m.id, m.owner_id, m.content, m.source_conversation_id, m.created_at, m.updated_at`

type ListParams struct {
	OwnerID  string
	Query    string
	Page     int
	PageSize int
}

type ListResult struct {
	Items    []domain.Memory
	Total    int
	Page     int
	PageSize int
}

// Memories are matched as text, not by meaning: `query` is a substring, case-insensitive.
// Someone looking for what was said about a supplier types part of the word they remember.
func (r *Repo) ListMemories(ctx context.Context, p ListParams) (ListResult, error) {
	where := `m.owner_id = $1`
	args := []any{p.OwnerID}
	if trimmed := strings.TrimSpace(p.Query); trimmed != "" {
		where += ` AND m.content ILIKE '%' || $2 || '%'`
		args = append(args, trimmed)
	}

	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM memories m WHERE `+where,
		args...).Scan(&total); err != nil {
		return ListResult{}, fmt.Errorf("count memories: %w", err)
	}

	page, pageSize := platformdb.ClampPage(p.Page, p.PageSize)
	args = append(args, pageSize, (page-1)*pageSize)
	sqlText := `SELECT ` + memoryColumns + ` FROM memories m WHERE ` + where +
		fmt.Sprintf(` ORDER BY m.updated_at DESC, m.id LIMIT $%d OFFSET $%d`,
			len(args)-1, len(args))

	rows, err := r.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return ListResult{}, fmt.Errorf("list memories: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Memory, 0, pageSize)
	for rows.Next() {
		item, err := scanMemory(rows)
		if err != nil {
			return ListResult{}, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return ListResult{}, err
	}
	return ListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (r *Repo) GetMemory(ctx context.Context, ownerID, id string) (*domain.Memory, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+memoryColumns+` FROM memories m WHERE m.id = $1 AND m.owner_id = $2`, id, ownerID)
	return scanMemory(row)
}

func (r *Repo) CreateMemory(ctx context.Context, ownerID, content, conversationID string) (*domain.Memory, error) {
	id := platformdb.NewID()
	now := time.Now().UTC().Truncate(time.Second)
	var source any
	if conversationID != "" {
		source = conversationID
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO memories (id, owner_id, content, source_conversation_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $5)`, id, ownerID, content, source, now)
	if err != nil {
		return nil, fmt.Errorf("create memory: %w", err)
	}
	return r.GetMemory(ctx, ownerID, id)
}

func (r *Repo) UpdateMemory(ctx context.Context, ownerID, id, content string) (*domain.Memory, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE memories SET content = $3, updated_at = now()
		WHERE id = $1 AND owner_id = $2`, id, ownerID, content)
	if err != nil {
		return nil, fmt.Errorf("update memory: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return nil, platformdb.ErrNotFound
	}
	return r.GetMemory(ctx, ownerID, id)
}

func (r *Repo) DeleteMemory(ctx context.Context, ownerID, id string) error {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM memories WHERE id = $1 AND owner_id = $2`, id, ownerID)
	if err != nil {
		return fmt.Errorf("delete memory: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}

func scanMemory(row scanner) (*domain.Memory, error) {
	var (
		item   domain.Memory
		source sql.NullString
	)
	err := row.Scan(&item.ID, &item.OwnerID, &item.Content, &source, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan memory: %w", err)
	}
	item.SourceConversationID = source.String
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

// Notes are a conversation's own scratchpad: same match as memory, different lifetime — the
// thread owns them, so deleting the thread deletes them.

// Repo is this module's own access to its table.
type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

// scanner is one row, read column by column: a query and the scan of its result share a reader.
type scanner interface {
	Scan(dest ...any) error
}
