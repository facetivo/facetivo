package service

import (
	"context"
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// holdsCapability is the authorization question itself: does the actor's role carry this permission?
// It answers true or false, because a page that shows a manager more than a reader needs an answer
// rather than a refusal.
func holdsCapability(ctx context.Context, s *store.Store, actor *domain.User,
	permission string) (bool, error) {
	// Owner is fixed at "everything" and is not overridable.
	if actor.Role == domain.RoleOwner {
		return true, nil
	}
	overrides, err := s.RolePermissionOverrides(ctx, string(actor.Role))
	if err != nil {
		return false, err
	}
	// A row wins; its absence means the platform default, which is why a capability added tomorrow
	// reaches an admin without a migration.
	if granted, overridden := overrides[permission]; overridden {
		return granted, nil
	}
	return domain.DefaultGrant(actor.Role, permission), nil
}

// requireCapability is the same question where a "no" is an error. Hierarchy ("may I manage this
// particular account") is a separate check that still uses rank.
func requireCapability(ctx context.Context, s *store.Store, actor *domain.User, permission string) error {
	granted, err := holdsCapability(ctx, s, actor, permission)
	if err != nil {
		return err
	}
	if !granted {
		return httpx.NewError(http.StatusForbidden, "insufficient_capability",
			"Your role does not grant this action.")
	}
	return nil
}
