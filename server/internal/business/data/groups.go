package data

import (
	"context"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// groupScope resolves workspace access and the groups and principals that grants may name.
type groupScope interface {
	CanSee(ctx context.Context, groupID, userID string) (bool, error)
	PrincipalsExist(ctx context.Context, users, groups []string) (bool, error)
	VisibleTo(ctx context.Context, actor *domain.User) ([]string, error)
	// GroupsOf answers for an account without an actor: a hint about a name is not a permission.
	GroupsOf(ctx context.Context, userID string) ([]string, error)
}
