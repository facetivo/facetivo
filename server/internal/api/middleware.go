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

// errFirstPassword refuses the work of an account whose password was typed by
// somebody else. It is a rule rather than a hint: a client that ignores the
// console gets this answer for every route but the three below.
var errFirstPassword = httpx.NewError(http.StatusForbidden, "password_change_required",
	"Set a new password before using the platform: the one you signed in with was not yours.")

// actorFrom returns the authenticated caller; handlers behind requireAuth can
// rely on it being present.
func actorFrom(ctx context.Context) *domain.User {
	actor, _ := ctx.Value(actorKey).(*domain.User)
	return actor
}

func (a *API) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := sessionToken(r, a.cfg.SessionName)
		if token == "" {
			httpx.Fail(w, r, httpx.ErrUnauthorized)
			return
		}
		actor, err := a.authenticate(r, token)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		// Only a deployment with its own form can ask for a new password, so only
		// there does the mark stand in the way. Where there is no form, honouring
		// it would lock an account out with nowhere to go.
		if a.session != nil && actor.MustChangePassword && !openWhileFirstPassword(r.URL.Path) {
			httpx.Fail(w, r, errFirstPassword)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), actorKey, actor)))
	}
}

// openWhileFirstPassword is everything an account may still reach while the
// password on file is somebody else's: find out who it is, and replace that
// password. Nothing here changes the platform. Logging out is not on the list
// because that route needs no session at all.
func openWhileFirstPassword(path string) bool {
	switch path {
	case "/api/auth/me", "/api/auth/me/password":
		return true
	}
	return false
}

// sessionToken prefers the cookie: the browser sends it without help, which is
// what the chat stream depends on. A bearer header is for scripts and for a
// gateway that forwards the issuer's token instead of a session.
func sessionToken(r *http.Request, name string) string {
	if cookie, err := r.Cookie(name); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	if header := r.Header.Get("Authorization"); strings.HasPrefix(header, "Bearer ") {
		return strings.TrimPrefix(header, "Bearer ")
	}
	return ""
}

// authenticate answers who is calling. Whichever door this deployment has decides
// whose signature counts, and neither accepts the other's: a session signed here
// is refused by the external verifier by name, and a directory token carries no
// half this process signed.
func (a *API) authenticate(r *http.Request, token string) (*domain.User, error) {
	if a.session == nil {
		return a.signIn.Resolve(r.Context(), token)
	}
	id, err := a.session.Parse(token)
	if err != nil {
		return nil, httpx.ErrUnauthorized
	}
	user, err := a.users.Get(r.Context(), id)
	if err != nil {
		// A deleted or unknown account is not a 404 to somebody holding a stale
		// cookie: it is exactly as unusable as a forged one.
		return nil, httpx.ErrUnauthorized
	}
	return user, nil
}
