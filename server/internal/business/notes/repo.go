package notes

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// Repo is this module's own access to its table.
type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

type ListParams struct {
	ConversationID string
	Query          string
	Page           int
	PageSize       int
}

type ListResult struct {
	Items    []domain.Note
	Total    int
	Page     int
	PageSize int
}

func (r *Repo) ListNotes(ctx context.Context, p ListParams) (ListResult, error) {
	where := `n.conversation_id = $1`
	args := []any{p.ConversationID}
	if trimmed := strings.TrimSpace(p.Query); trimmed != "" {
		where += ` AND n.content ILIKE '%' || $2 || '%'`
		args = append(args, trimmed)
	}

	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversation_notes n WHERE `+where,
		args...).Scan(&total); err != nil {
		return ListResult{}, fmt.Errorf("count notes: %w", err)
	}

	page, pageSize := platformdb.ClampPage(p.Page, p.PageSize)
	args = append(args, pageSize, (page-1)*pageSize)
	sqlText := `SELECT n.id, n.conversation_id, n.content, n.created_at, n.updated_at
		FROM conversation_notes n WHERE ` + where +
		fmt.Sprintf(` ORDER BY n.updated_at DESC, n.id LIMIT $%d OFFSET $%d`,
			len(args)-1, len(args))

	rows, err := r.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return ListResult{}, fmt.Errorf("list notes: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Note, 0, pageSize)
	for rows.Next() {
		var item domain.Note
		if err := rows.Scan(&item.ID, &item.ConversationID, &item.Content,
			&item.CreatedAt, &item.UpdatedAt); err != nil {
			return ListResult{}, fmt.Errorf("scan note: %w", err)
		}
		item.CreatedAt = item.CreatedAt.UTC()
		item.UpdatedAt = item.UpdatedAt.UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return ListResult{}, err
	}
	return ListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (r *Repo) CreateNote(ctx context.Context, conversationID, content string) (*domain.Note, error) {
	id := platformdb.NewID()
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO conversation_notes (id, conversation_id, content, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $4)`, id, conversationID, content, now); err != nil {
		return nil, fmt.Errorf("create note: %w", err)
	}
	var item domain.Note
	if err := r.db.QueryRowContext(ctx, `
		SELECT id, conversation_id, content, created_at, updated_at
		FROM conversation_notes WHERE id = $1`, id).Scan(
		&item.ID, &item.ConversationID, &item.Content, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return nil, fmt.Errorf("read note: %w", err)
	}
	return &item, nil
}

func (r *Repo) DeleteNote(ctx context.Context, conversationID, id string) error {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM conversation_notes WHERE id = $1 AND conversation_id = $2`, id, conversationID)
	if err != nil {
		return fmt.Errorf("delete note: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}
