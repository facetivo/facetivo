package data

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// record writes one line of the trail and never fails the change it describes.
//
// The change has already been committed by the time this runs: a request that succeeded and then
// could not be logged is still a request that happened, and turning that into an error would tell
// the caller their edit failed when it did not. The failure goes to the log instead, with the same
// request id, so the gap is findable.
func recordAudit(ctx context.Context, st *Repo, actor *domain.User,
	entity domain.AuditEntity, entityID, entityName string, action domain.AuditAction,
	changes []domain.AuditChange) {
	if actor == nil {
		return
	}
	event := domain.AuditEvent{
		ActorID:    actor.ID,
		ActorName:  actor.Name,
		EntityType: entity,
		EntityID:   entityID,
		EntityName: entityName,
		Action:     action,
		Changes:    changes,
		Source:     "api",
	}
	event.RequestID = httpx.RequestIDOf(ctx)
	if err := st.AppendAudit(ctx, event); err != nil {
		httpx.Logger(ctx).Warn("could not write the audit trail", "entity", entity,
			"entity_id", entityID, "action", action, "error", err)
	}
}

// changed is one field of a trail: the two sides written as they were, or skipped when they match.
func changed(field string, before, after any) (domain.AuditChange, bool) {
	oldJSON, oldErr := json.Marshal(before)
	newJSON, newErr := json.Marshal(after)
	if oldErr != nil || newErr != nil || string(oldJSON) == string(newJSON) {
		return domain.AuditChange{}, false
	}
	return domain.AuditChange{Field: field, Before: oldJSON, After: newJSON}, true
}

// fieldChange is one candidate difference, before it is known whether it differs.
type fieldChange struct {
	field  string
	before any
	after  any
}

// diff collects the fields that differ, in the order the caller listed them.
func diff(pairs ...fieldChange) []domain.AuditChange {
	out := make([]domain.AuditChange, 0, len(pairs))
	for _, pair := range pairs {
		if entry, ok := changed(pair.field, pair.before, pair.after); ok {
			out = append(out, entry)
		}
	}
	return out
}

// AuditPage is one window of the trail, and how long the trail is: a reader can see which page they
// are on instead of clicking until the button stops answering.
type AuditPage struct {
	Items []domain.AuditEvent
	Total int
}

// Audit reads the trail. It is for whoever may change what the trail records: a reader of the audit
// is a reader of other people's decisions, and holding only `read` on a dataset is not that.
func (s *DatasetService) Audit(ctx context.Context, actor *domain.User,
	filter AuditFilter) (AuditPage, error) {
	for _, permission := range []string{domain.PermDatasetsUpdate, domain.PermDataSourcesUpdate} {
		allowed, err := authorization.Allow(ctx, s.authz, actor, permission)
		if err != nil {
			return AuditPage{}, err
		}
		if allowed {
			total, err := s.repo.CountAudit(ctx, filter)
			if err != nil {
				return AuditPage{}, err
			}
			items, err := s.repo.ListAudit(ctx, filter)
			if err != nil {
				return AuditPage{}, err
			}
			return AuditPage{Items: items, Total: total}, nil
		}
	}
	return AuditPage{}, httpx.NewError(403, "forbidden",
		"the audit trail is for whoever may change what it records")
}

// QueryPage is one window of the query trail, and how long it is.
type QueryPage struct {
	Items []domain.Query
	Total int
}

// Queries reads the other trail: what the platform ran, newest first.
//
// It is a separate door from the changes above, with its own permission, because the two trails are
// not the same kind of thing. One is a handful of rows a week about decisions; the other is every
// statement anybody ran, and reading it is a data-access question rather than an administrative one.
func (s *DatasetService) Queries(ctx context.Context, actor *domain.User,
	filter QueryFilter) (QueryPage, error) {
	// The catalogue has no read-only "may audit queries" permission yet, and inventing one here
	// would mean a key no role can hold. Whoever may change what the trail records may read it;
	// splitting that when a real read permission exists is one line.
	for _, permission := range []string{domain.PermDatasetsUpdate, domain.PermDataSourcesUpdate} {
		allowed, err := authorization.Allow(ctx, s.authz, actor, permission)
		if err != nil {
			return QueryPage{}, err
		}
		if allowed {
			total, err := s.repo.CountQueries(ctx, filter)
			if err != nil {
				return QueryPage{}, err
			}
			items, err := s.repo.ListQueries(ctx, filter)
			if err != nil {
				return QueryPage{}, err
			}
			return QueryPage{Items: items, Total: total}, nil
		}
	}
	return QueryPage{}, httpx.NewError(403, "forbidden", "the query trail is for whoever may run one")
}

// VerifyAudit is the answer to "has this trail been tampered with", for whoever may read it.
func (s *DatasetService) VerifyAudit(ctx context.Context, actor *domain.User) (map[string]any, error) {
	if _, err := s.Audit(ctx, actor, AuditFilter{Limit: 1}); err != nil {
		return nil, err
	}
	broken, checked, err := s.repo.VerifyAudit(ctx)
	if err != nil {
		return nil, err
	}
	if broken == nil {
		return map[string]any{"intact": true, "checked": checked}, nil
	}
	return map[string]any{
		"intact":   false,
		"checked":  checked,
		"brokenAt": broken.Seq,
		"eventId":  broken.ID,
		"at":       broken.At,
		"why":      broken.Why,
		"expected": broken.Expected,
		"actual":   broken.Actual,
	}, nil
}

// rowsSummary is what the trail records about a table's content: how many rows, and a digest of them.
// The digest says "this changed" to anyone comparing two entries; the content itself stays where it
// is, because an audit table that copies the data is a second copy of the data.
func rowsSummary(rows [][]any) string {
	if len(rows) == 0 {
		return ""
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		return fmt.Sprintf("%d rows", len(rows))
	}
	digest := sha256.Sum256(encoded)
	return fmt.Sprintf("%d rows · %x", len(rows), digest[:4])
}
