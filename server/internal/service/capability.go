package service

import (
	"context"
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// requireCapability is the single authorization question: does the actor's role
// carry this permission? Hierarchy ("may I manage this particular account") is a
// separate check that still uses rank.
func requireCapability(ctx context.Context, s *store.Store, actor *domain.User, permission string) error {
	// Owner is fixed at "everything" and is not overridable.
	if actor.Role == domain.RoleOwner {
		return nil
	}

	overrides, err := s.RolePermissionOverrides(ctx, string(actor.Role))
	if err != nil {
		return err
	}
	// A row wins; its absence means the platform default, which is why a
	// capability added tomorrow reaches an admin without a migration.
	granted, overridden := overrides[permission]
	if !overridden {
		granted = domain.DefaultGrant(actor.Role, permission)
	}
	if !granted {
		return httpx.NewError(http.StatusForbidden, "insufficient_capability",
			"Your role does not grant this action.")
	}
	return nil
}
