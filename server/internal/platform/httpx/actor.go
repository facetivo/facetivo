package httpx

import (
	"context"

	"github.com/facetivo/facetivo/server/internal/domain"
)

type actorKey struct{}

// WithActor marks the request as one made by this account. It is written once, by the middleware
// that verified the credential, and read by every handler behind it.
func WithActor(ctx context.Context, actor *domain.User) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

// Actor is the authenticated caller. A handler that ran without one asks a page for something it
// is not allowed to see, so nil here means the route was mounted wrong rather than that nobody
// signed in.
func Actor(ctx context.Context) *domain.User {
	actor, _ := ctx.Value(actorKey{}).(*domain.User)
	return actor
}
