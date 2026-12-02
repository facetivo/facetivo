package audit

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// AppendAudit writes one line of the trail.
//
// It is called after the change is committed and is allowed to fail: a change that happened is
// still a change when the record of it could not be written, and refusing it then would be the
// audit holding the write hostage. The caller logs the failure; nothing here retries, because a
// retry loop under a busy endpoint is a way to turn a logging problem into an outage.
func (r *Repo) AppendAudit(ctx context.Context, event domain.AuditEvent) error {
	var changes []byte
	if len(event.Changes) > 0 {
		encoded, err := json.Marshal(event.Changes)
		if err != nil {
			return fmt.Errorf("encode audit changes: %w", err)
		}
		changes = encoded
	}
	var entityID *string
	if event.EntityID != "" {
		entityID = &event.EntityID
	}

	// The chain has to be read and extended without a second writer reading the same tail, and the
	// rows are a handful a week: a transaction-scoped lock is cheaper than anything cleverer.
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("append audit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('audit_events'))`); err != nil {
		return fmt.Errorf("append audit: %w", err)
	}
	var prev string
	err = tx.QueryRowContext(ctx,
		`SELECT hash FROM audit_events ORDER BY seq DESC LIMIT 1`).Scan(&prev)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("append audit: %w", err)
	}
	// A row written before the chain existed has an empty hash: the chain starts here rather than
	// pretending the gap before it is a break.
	// Digest the stored JSON representation so nested object keys and numbers survive jsonb
	// normalization. The outer AuditChange fields still serialize in their historical order.
	if len(changes) > 0 {
		if err := tx.QueryRowContext(ctx, `SELECT $1::jsonb`, changes).Scan(&changes); err != nil {
			return fmt.Errorf("normalize audit changes: %w", err)
		}
	}
	id := platformdb.NewID()
	at := time.Now().UTC().Truncate(time.Microsecond)
	digest := auditHash(prev, id, at, event, canonicalChanges(changes))

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO audit_events (id, at, actor_id, actor_name, entity_type, entity_id, entity_name,
			action, changes, request_id, source, prev_hash, hash)
		VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5, NULLIF($6, '')::uuid, $7, $8, $9, $10, $11, $12, $13)`,
		id, at, event.ActorID, event.ActorName, string(event.EntityType), entityID,
		event.EntityName, string(event.Action), changes, event.RequestID, event.Source,
		prev, digest); err != nil {
		return fmt.Errorf("append audit: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("append audit: %w", err)
	}
	return nil
}

// auditHash is what a row is, and what came before it, in one digest. A change to any field, or to
// the row's place in the chain, changes every digest after it.
func auditHash(prev, id string, at time.Time, event domain.AuditEvent, changes []byte) string {
	payload, _ := json.Marshal([]any{
		prev, id, at.UTC().Format(time.RFC3339Nano), event.ActorID, event.ActorName,
		string(event.EntityType), event.EntityID, event.EntityName, string(event.Action),
		string(changes), event.RequestID, event.Source,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// AuditFilter is what a reader asked for. Every field narrows; none is required.
type AuditFilter struct {
	EntityType domain.AuditEntity
	EntityID   string
	ActorID    string
	Action     domain.AuditAction
	From       time.Time
	To         time.Time
	Limit      int
	Offset     int
}

// auditWhere is the narrowing both the page and its count read: a total computed from a different
// filter is a page count nobody can act on.
const auditWhere = `($1 = '' OR entity_type = $1)
		  AND ($2 = '' OR entity_id = NULLIF($2, '')::uuid)
		  AND ($3 = '' OR actor_id = NULLIF($3, '')::uuid)
		  AND ($4 = '' OR action = $4)
		  AND ($5::timestamptz IS NULL OR at >= $5)
		  AND ($6::timestamptz IS NULL OR at <= $6)`

// CountAudit is how many events the filter matches, so a reader can see a page number rather than
// clicking until the button stops responding.
func (r *Repo) CountAudit(ctx context.Context, filter AuditFilter) (int, error) {
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_events WHERE `+auditWhere,
		string(filter.EntityType), filter.EntityID, filter.ActorID, string(filter.Action),
		zeroToNil(filter.From), zeroToNil(filter.To)).Scan(&total); err != nil {
		return 0, fmt.Errorf("count audit: %w", err)
	}
	return total, nil
}

// ListAudit reads the trail, newest first. It reads the database only: rows older than the retention
// window are in the archive, and reading those is a different question with a different cost.
func (r *Repo) ListAudit(ctx context.Context, filter AuditFilter) ([]domain.AuditEvent, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, at, coalesce(actor_id::text, ''), actor_name, entity_type,
			coalesce(entity_id::text, ''), entity_name, action, changes, request_id, source
		FROM audit_events
		WHERE `+auditWhere+`
		ORDER BY at DESC, id
		LIMIT $7 OFFSET $8`,
		string(filter.EntityType), filter.EntityID, filter.ActorID, string(filter.Action),
		zeroToNil(filter.From), zeroToNil(filter.To), limit, filter.Offset)
	if err != nil {
		return nil, fmt.Errorf("list audit: %w", err)
	}
	defer rows.Close()

	events := make([]domain.AuditEvent, 0, limit)
	for rows.Next() {
		var event domain.AuditEvent
		var entityType, action string
		var changes []byte
		if err := rows.Scan(&event.ID, &event.At, &event.ActorID, &event.ActorName, &entityType,
			&event.EntityID, &event.EntityName, &action, &changes, &event.RequestID,
			&event.Source); err != nil {
			return nil, err
		}
		event.EntityType = domain.AuditEntity(entityType)
		event.Action = domain.AuditAction(action)
		if len(changes) > 0 {
			if err := json.Unmarshal(changes, &event.Changes); err != nil {
				return nil, fmt.Errorf("decode audit changes: %w", err)
			}
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func zeroToNil(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

// AuditBreak is where the chain stops adding up.
type AuditBreak struct {
	Seq int64
	ID  string
	At  time.Time
	Why string
	// Expected is the digest the row should have had; Actual is what it says.
	Expected string
	Actual   string
}

// VerifyAudit walks the chain and reports the first row that does not match it.
//
// The answer to "is this trail intact" is not a boolean: a reader needs the row, so they can look at
// it. Rows written before the chain existed have no digest and are reported as the place it starts —
// a gap that is known is not a break.
func (r *Repo) VerifyAudit(ctx context.Context) (*AuditBreak, int64, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT seq, id, at, coalesce(actor_id::text, ''), actor_name, entity_type,
			coalesce(entity_id::text, ''), entity_name, action, changes, request_id, source,
			prev_hash, hash
		FROM audit_events ORDER BY seq ASC`)
	if err != nil {
		return nil, 0, fmt.Errorf("verify audit: %w", err)
	}
	defer rows.Close()

	var prev string
	var checked int64
	for rows.Next() {
		var seq int64
		var event domain.AuditEvent
		var entityType, action, prevHash, hash string
		var changes []byte
		if err := rows.Scan(&seq, &event.ID, &event.At, &event.ActorID, &event.ActorName,
			&entityType, &event.EntityID, &event.EntityName, &action, &changes,
			&event.RequestID, &event.Source, &prevHash, &hash); err != nil {
			return nil, checked, err
		}
		// Rows from before the chain have nothing to check; the chain starts after them.
		if hash == "" {
			prev = ""
			continue
		}
		if prevHash != prev {
			return &AuditBreak{Seq: seq, ID: event.ID, At: event.At,
				Why: "the row does not follow the one before it", Expected: prev,
				Actual: prevHash}, checked, nil
		}
		event.EntityType = domain.AuditEntity(entityType)
		event.Action = domain.AuditAction(action)
		if got := auditHash(prevHash, event.ID, event.At, event, canonicalChanges(changes)); got != hash {
			return &AuditBreak{Seq: seq, ID: event.ID, At: event.At,
					Why: "the row does not match its own digest", Expected: got, Actual: hash},
				checked, nil
		}
		prev = hash
		checked++
	}
	return nil, checked, rows.Err()
}

// canonicalChanges restores the historical ordering of the fields that wrap each JSON value.
func canonicalChanges(changes []byte) []byte {
	if len(changes) == 0 {
		return changes
	}
	var decoded []domain.AuditChange
	if err := json.Unmarshal(changes, &decoded); err != nil {
		return changes
	}
	if canonical, err := json.Marshal(decoded); err == nil {
		return canonical
	}
	return changes
}
