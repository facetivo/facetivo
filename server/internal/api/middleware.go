package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/google/uuid"
)

func (a *API) withConversationDataScope(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := r.Header.Get("X-Facetivo-Conversation")
		if raw == "" {
			next(w, r)
			return
		}
		id, err := uuid.Parse(raw)
		if err != nil {
			httpx.Fail(w, r, httpx.ErrNotFound)
			return
		}
		actor := actorFrom(r.Context())
		conversation, err := a.conversations.Get(r.Context(), actor, id.String())
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		ctx := tooling.WithRuntime(r.Context(), tooling.Runtime{
			Actor: actor, ConversationID: conversation.ID, GroupID: conversation.GroupID,
			DataScopeAgentID: conversation.DataScopeAgentID,
		})
		next(w, r.WithContext(ctx))
	}
}

// errFirstPassword refuses the work of an account whose password was typed by
// somebody else. It is a rule rather than a hint: a client that ignores the
// console gets this answer outside the profile and password endpoints.
var errFirstPassword = httpx.NewError(http.StatusForbidden, "password_change_required",
	"Set a new password before using the platform: the one you signed in with was not yours.")

// actorFrom returns the authenticated caller; handlers behind requireAuth can
// rely on it being present.
func actorFrom(ctx context.Context) *domain.User { return httpx.Actor(ctx) }

func (a *API) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, source := sessionToken(r, a.cfg.SessionName)
		if token == "" {
			// "No token" is the one refusal that says nothing about the token: the answer here is
			// whether a credential arrived at all, and which kind — a browser that dropped the
			// cookie and a script that forgot its header look the same from the outside.
			httpx.Logger(r.Context()).Warn("no credential",
				"cookie", hasCookie(r, a.cfg.SessionName),
				"authorization", r.Header.Get("Authorization") != "",
				"mode", a.cfg.AuthMode,
			)
			httpx.Fail(w, r, httpx.ErrUnauthorized)
			return
		}
		actor, err := a.authenticate(r, token)
		if err != nil {
			// The caller is told only that the token is unacceptable; whoever runs this is told
			// which way it failed and which carrier brought it. The external door has already said
			// why — what it hands back is deliberately the public answer — so that one is not said
			// twice.
			if err != httpx.ErrUnauthorized {
				httpx.Logger(r.Context()).Warn("credential refused", "source", source, "error", err)
			}
			// A refused token is a 401 whatever went wrong inside; a refusal the sign-in source
			// already named — a suspended account, a group that may not enter — keeps its own answer.
			var apiErr *httpx.Error
			if !errors.As(err, &apiErr) {
				err = httpx.ErrUnauthorized
			}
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
		next.ServeHTTP(w, r.WithContext(httpx.WithActor(r.Context(), actor)))
	}
}

// openWhileFirstPassword is everything an account may still reach while the
// password on file is somebody else's: find out who it is, and replace that
// password. Nothing here changes the platform. Logging out is not on the list
// because that route needs no session at all.
func openWhileFirstPassword(path string) bool {
	switch path {
	case apiPath + "/auth/me", apiPath + "/auth/me/password",
		adminPath + "/auth/me", adminPath + "/auth/me/password",
		workbenchPath + "/auth/me", workbenchPath + "/auth/me/password":
		return true
	}
	return false
}

// sessionToken prefers the cookie: the browser sends it without help, which is
// what the chat stream depends on. A bearer header is for scripts and for a
// gateway that forwards the issuer's token instead of a session.
//
// The second answer is which carrier it came in, which is what a log line needs
// to say when the token is not accepted: a stale cookie and a wrong header are
// different problems.
func sessionToken(r *http.Request, name string) (string, string) {
	if cookie, err := r.Cookie(name); err == nil && cookie.Value != "" {
		return cookie.Value, "cookie"
	}
	if header := r.Header.Get("Authorization"); strings.HasPrefix(header, "Bearer ") {
		return strings.TrimPrefix(header, "Bearer "), "bearer"
	}
	return "", ""
}

func hasCookie(r *http.Request, name string) bool {
	_, err := r.Cookie(name)
	return err == nil
}

// authenticate answers who is calling. Whichever door this deployment has decides
// whose signature counts, and neither accepts the other's: a session signed here
// is refused by the external verifier by name, and a directory token carries no
// half this process signed.
//
// Every refusal is wrapped around ErrUnauthorized rather than replaced by it: the
// response is the same 401 either way, and the line the operator reads says which
// of them it was.
func (a *API) authenticate(r *http.Request, token string) (*domain.User, error) {
	if a.session == nil {
		return a.signIn.Resolve(r.Context(), token)
	}
	id, err := a.session.Parse(token)
	if err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}
	user, err := a.users.Get(r.Context(), id)
	if err != nil {
		// A deleted or unknown account is not a 404 to somebody holding a stale
		// cookie: it is exactly as unusable as a forged one.
		return nil, fmt.Errorf("account %s: %w", id, err)
	}
	return user, nil
}
