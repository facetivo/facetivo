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
	allowed, err := s.HasCapability(ctx, string(actor.Role), permission)
	if err != nil {
		return err
	}
	if !allowed {
		return httpx.NewError(http.StatusForbidden, "insufficient_capability",
			"Your role does not grant this action.")
	}
	return nil
}
