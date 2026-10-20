package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
)

type loginRequest struct {
	// Identifier accepts either the username or the email. Email is kept as a
	// fallback so existing scripts do not break.
	Identifier string `json:"identifier"`
	Email      string `json:"email"`
	Password   string `json:"password"`
}

type sessionResponse struct {
	User      *domain.User `json:"user"`
	Token     string       `json:"token"`
	ExpiresAt time.Time    `json:"expiresAt"`
}

func (a *API) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body loginRequest
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	identifier := strings.TrimSpace(body.Identifier)
	if identifier == "" {
		identifier = strings.TrimSpace(body.Email)
	}
	if identifier == "" || body.Password == "" {
		fields := map[string]string{}
		if identifier == "" {
			fields["identifier"] = "Username or email is required."
		}
		if body.Password == "" {
			fields["password"] = "Password is required."
		}
		httpx.Fail(w, r, httpx.ValidationError(fields))
		return
	}

	user, err := a.users.Authenticate(r.Context(), identifier, body.Password)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	a.attachPermissions(r, user)

	token, expiresAt, err := a.issuer.Issue(user.ID, string(user.Role))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	a.writeSessionCookie(w, token, expiresAt)
	httpx.JSON(w, http.StatusOK, sessionResponse{User: user, Token: token, ExpiresAt: expiresAt})
}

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
	err := a.users.ChangePassword(r.Context(), actorFrom(r.Context()), body.CurrentPassword, body.NewPassword)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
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
		MaxAge:   int(time.Until(expiresAt).Seconds()),
	})
}
