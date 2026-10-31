package api

import (
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// handleAuthConfig tells the console which door this deployment has, and where it
// is. It answers before anyone is signed in, so it says what the deployment
// points at and nothing about who is asking.
func (a *API) handleAuthConfig(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]any{
		"mode":      a.cfg.AuthMode,
		"loginUrl":  a.cfg.LoginURL,
		"logoutUrl": a.cfg.LogoutURL,
	})
}

type loginRequest struct {
	// Identifier takes either the username or the email: the address is contact
	// metadata, not a second credential, so both resolve to the same account.
	Identifier string `json:"identifier"`
	Password   string `json:"password"`
}

// handleLogin is the standalone sign-in. Mounted only there: in external mode
// there is no password to check and no route to check one on.
func (a *API) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body loginRequest
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	user, err := a.users.Authenticate(r.Context(), body.Identifier, body.Password)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	token, expiresAt, err := a.session.Issue(user.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	a.writeSessionCookie(w, token, expiresAt)

	a.attachPermissions(r, user)
	httpx.JSON(w, http.StatusOK, map[string]any{"user": user})
}

// handleLogout clears the cookie this process set. It does not revoke the token —
// a stateless session cannot be recalled, only outlived — which is why its
// lifetime is short enough to be a policy rather than a promise.
func (a *API) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     a.cfg.SessionName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	httpx.NoContent(w)
}

func (a *API) writeSessionCookie(w http.ResponseWriter, token string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     a.cfg.SessionName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expiresAt,
	})
}

type changePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (a *API) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var body changePasswordRequest
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := a.users.ChangePassword(r.Context(), actorFrom(r.Context()), body.CurrentPassword, body.NewPassword); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) handleMe(w http.ResponseWriter, r *http.Request) {
	user := actorFrom(r.Context())
	a.attachPermissions(r, user)
	httpx.JSON(w, http.StatusOK, map[string]any{"user": user})
}

// attachPermissions fills the capability list the console enables buttons from.
// The service already resolved defaults against overrides; a lookup failure is not
// fatal, the console just shows fewer actions than the account actually has.
func (a *API) attachPermissions(r *http.Request, user *domain.User) {
	permissions, err := a.roles.PermissionsFor(r.Context(), string(user.Role))
	if err != nil {
		return
	}
	user.Permissions = permissions
}

type updateProfileRequest struct {
	Name string `json:"name"`
}

func (a *API) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	var body updateProfileRequest
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	user, err := a.users.UpdateProfile(r.Context(), actorFrom(r.Context()), body.Name)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"user": user})
}
