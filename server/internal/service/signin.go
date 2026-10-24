package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/auth"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

var (
	errGroupNotAllowed = httpx.NewError(http.StatusForbidden, "group_not_allowed",
		"Your directory account is not in a group allowed to use this platform.")
	errIdentityConflict = httpx.NewError(http.StatusConflict, "identity_conflict",
		"This identity collides with an existing account. An administrator has to resolve it.")
	errUnknownRole = httpx.NewError(http.StatusInternalServerError, "unknown_role",
		"The role this deployment assigns to new accounts does not exist.")
	errAccountSuspended = httpx.NewError(http.StatusForbidden, "account_suspended",
		"This account has been suspended.")
)

// Policy is what a subject seen for the first time becomes. It is a policy about
// accounts, not about tokens: the token was already verified by the time any of
// this is consulted.
type Policy struct {
	// DefaultRole is what a new account gets. It must exist.
	DefaultRole domain.Role
	// AllowGroups, when set, is a list the token must intersect before an account
	// is created at all. It gates creation, never an existing account.
	AllowGroups []string
}

// SignIn turns a token into an account. It is the only path from a credential to
// a caller: there is one issuer, so there is nothing to dispatch between.
type SignIn struct {
	verifier auth.Verifier
	store    *store.Store
	policy   Policy
}

func NewSignIn(verifier auth.Verifier, s *store.Store, policy Policy) *SignIn {
	return &SignIn{verifier: verifier, store: s, policy: policy}
}

// Resolve answers who is calling. A verified token names an issuer and a
// subject; this database decides whether that pair is a person here, and nothing
// in the token can raise what they may do.
func (s *SignIn) Resolve(ctx context.Context, token string) (*domain.User, error) {
	identity, err := s.verifier.Verify(ctx, token)
	if err != nil {
		// Every refusal is one answer to the caller and a reason to whoever runs this. Without this
		// line an expired token, a wrong algorithm and an unreachable key set are one silence, and
		// the only thing anyone can say afterwards is "it returned 401".
		httpx.Logger(ctx).Warn("token refused", "error", err)
		return nil, httpx.ErrUnauthorized
	}

	user, err := s.store.GetBySubject(ctx, identity.Issuer, identity.Subject)
	switch {
	case errors.Is(err, store.ErrNotFound):
		// Every deployment keeps a row per person — grants, roles and ownership
		// all point at one — so the first sight of a verified subject is when it
		// appears. There is no "known to the issuer, absent here" state to branch
		// on: without a row there is nothing to authorize against anyway.
		user, err = s.create(ctx, *identity)
		if err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	}

	if user.Status == domain.StatusSuspended {
		return nil, errAccountSuspended
	}
	touchLogin(ctx, s.store, user)
	return user, nil
}

// create is the only place an account appears without someone asking for it by
// name. The identity it stores is the pair the issuer just proved.
func (s *SignIn) create(ctx context.Context, identity auth.Identity) (*domain.User, error) {
	if !intersects(identity.Groups, s.policy.AllowGroups) {
		return nil, errGroupNotAllowed
	}
	role := s.policy.DefaultRole
	if role == "" {
		role = domain.RoleMember
	}
	if _, err := s.store.GetRole(ctx, string(role)); err != nil {
		return nil, errUnknownRole
	}

	user, err := s.store.Create(ctx, store.CreateParams{
		Username: identity.Subject,
		// Nothing is derived from the claims: no address to misattribute, and the name is the
		// subject the issuer proved. A person renames it here if they want something readable.
		Email: "",
		Name:  identity.Subject,
		Role:     role,
		Status:   domain.StatusActive,
		Issuer:   identity.Issuer,
		Subject:  identity.Subject,
	})
	switch {
	case errors.Is(err, store.ErrSubjectTaken), errors.Is(err, store.ErrUsernameTaken),
		errors.Is(err, store.ErrEmailTaken):
		httpx.Logger(ctx).Warn("identity collided with an existing account",
			"issuer", identity.Issuer, "error", err)
		return nil, errIdentityConflict
	case err != nil:
		return nil, err
	}
	httpx.Logger(ctx).Info("account created on first sight",
		"user_id", user.ID, "issuer", identity.Issuer, "role", user.Role)
	return user, nil
}

// touchLogin records that the account was seen. It is not a login event in the
// external case — every request carries a token — so a value younger than the
// interval is left alone rather than rewriting the row on every call.
func touchLogin(ctx context.Context, s *store.Store, user *domain.User) {
	now := time.Now().UTC()
	if user.LastLoginAt != nil && now.Sub(*user.LastLoginAt) < 5*time.Minute {
		return
	}
	if err := s.TouchLogin(ctx, user.ID); err != nil {
		httpx.Logger(ctx).Warn("could not record sign-in", "user_id", user.ID, "error", err)
		return
	}
	user.LastLoginAt = &now
}

// intersects reports whether any group the token carries is one of the allowed
// ones. An unset allowlist allows everyone; an empty token group list matches
// nothing, because "no groups" is not a group.
func intersects(groups, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, group := range groups {
		for _, permitted := range allowed {
			if strings.EqualFold(strings.TrimSpace(group), strings.TrimSpace(permitted)) {
				return true
			}
		}
	}
	return false
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
