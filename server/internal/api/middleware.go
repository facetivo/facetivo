package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
)

type ctxKey int

const actorKey ctxKey = iota

// actorFrom returns the authenticated caller; handlers behind requireAuth can
// rely on it being present.
func actorFrom(ctx context.Context) *domain.User {
	actor, _ := ctx.Value(actorKey).(*domain.User)
	return actor
}

func (a *API) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := ""
		if cookie, err := r.Cookie(a.cfg.SessionName); err == nil {
			token = cookie.Value
		}
		if token == "" {
			if header := r.Header.Get("Authorization"); strings.HasPrefix(header, "Bearer ") {
				token = strings.TrimPrefix(header, "Bearer ")
			}
		}
		if token == "" {
			httpx.Fail(w, r, httpx.ErrUnauthorized)
			return
		}

		claims, err := a.issuer.Parse(token)
		if err != nil {
			httpx.Fail(w, r, httpx.ErrUnauthorized)
			return
		}
		actor, err := a.users.Get(r.Context(), claims.Subject)
		if err != nil {
			httpx.Fail(w, r, httpx.ErrUnauthorized)
			return
		}
		if actor.Status == domain.StatusSuspended {
			httpx.Fail(w, r, httpx.NewError(http.StatusForbidden, "account_suspended", "This account has been suspended."))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), actorKey, actor)))
	}
}
