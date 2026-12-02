package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// ConversationAssembly is what a conversation has installed. Null reads as nothing installed, which
// is what every conversation written before this existed is.
func (r *Repo) ConversationAssembly(ctx context.Context, conversationID string) (domain.Assembly, error) {
	var raw []byte
	err := r.db.QueryRowContext(ctx,
		`SELECT assembly FROM conversations WHERE id = $1`, conversationID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Assembly{}, platformdb.ErrNotFound
	}
	if err != nil {
		return domain.Assembly{}, fmt.Errorf("read assembly: %w", err)
	}
	return decodeAssembly(raw), nil
}

func (r *Repo) SetConversationAssembly(ctx context.Context, conversationID string,
	assembly domain.Assembly) error {
	payload, err := json.Marshal(assembly)
	if err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx,
		`UPDATE conversations SET assembly = $2, updated_at = now() WHERE id = $1`,
		conversationID, payload); err != nil {
		if platformdb.IsSerializationFailure(err) {
			return platformdb.ErrConflict
		}
		return fmt.Errorf("write assembly: %w", err)
	}
	return nil
}

func decodeAssembly(raw []byte) domain.Assembly {
	var assembly domain.Assembly
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "{}" {
		return assembly
	}
	if err := json.Unmarshal(raw, &assembly); err != nil {
		return domain.Assembly{}
	}
	return assembly
}

// scanner is one row, read column by column: a query and the scan of its result share a reader.
