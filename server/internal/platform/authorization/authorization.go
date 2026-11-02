package authorization

import (
	"context"
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Overrides is what an authorization check reads: the permissions a role has been granted or
// denied beyond the platform's defaults. It is an interface rather than a repository because
// every module asks this question, and none of them should have to hold the tables behind it.
type Overrides interface {
	RolePermissionOverrides(ctx context.Context, role string) (map[string]bool, error)
}

// Allow is the authorization question itself: does the actor's role carry this permission? It
// answers true or false, because a page that shows a manager more than a reader needs an answer
// rather than a refusal.
func Allow(ctx context.Context, overrides Overrides, actor *domain.User, permission string) (bool, error) {
	// Owner is fixed at "everything" and is not overridable.
	if actor.Role == domain.RoleOwner {
		return true, nil
	}
	granted, err := overrides.RolePermissionOverrides(ctx, string(actor.Role))
	if err != nil {
		return false, err
	}
	// A row wins; its absence means the platform default, which is why a capability added tomorrow
	// reaches an admin without a migration.
	if value, overridden := granted[permission]; overridden {
		return value, nil
	}
	return domain.DefaultGrant(actor.Role, permission), nil
}

// Require is the same question where a "no" is an error. Hierarchy ("may I manage this particular
// account") is a separate check that still ranks the roles.
func Require(ctx context.Context, overrides Overrides, actor *domain.User, permission string) error {
	granted, err := Allow(ctx, overrides, actor, permission)
	if err != nil {
		return err
	}
	if !granted {
		return httpx.NewError(http.StatusForbidden, "insufficient_capability",
			"Your role does not grant this action.")
	}
	return nil
}
