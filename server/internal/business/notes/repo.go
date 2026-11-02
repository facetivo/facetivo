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

func (r *Repo) ListNotes(ctx context.Context, conversationID, query string, limit int) ([]domain.Note, error) {
	sqlText := `SELECT n.id, n.conversation_id, n.content, n.created_at, n.updated_at
		FROM conversation_notes n WHERE n.conversation_id = $1`
	args := []any{conversationID}
	if trimmed := strings.TrimSpace(query); trimmed != "" {
		sqlText += ` AND n.content ILIKE '%' || $2 || '%'`
		args = append(args, trimmed)
	}
	args = append(args, limit)
	sqlText += fmt.Sprintf(` ORDER BY n.updated_at DESC LIMIT $%d`, len(args))

	rows, err := r.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("list notes: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Note, 0, 16)
	for rows.Next() {
		var item domain.Note
		if err := rows.Scan(&item.ID, &item.ConversationID, &item.Content,
			&item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan note: %w", err)
		}
		item.CreatedAt = item.CreatedAt.UTC()
		item.UpdatedAt = item.UpdatedAt.UTC()
		items = append(items, item)
	}
	return items, rows.Err()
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
