package accounts

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"sync"

	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/auth"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

var (
	errInvalidCredentials = httpx.NewError(http.StatusUnauthorized, "invalid_credentials",
		"That username and password do not match an account.")
	errNoLocalPassword = httpx.NewError(http.StatusForbidden, "no_password",
		"This deployment signs people in through an issuer; there is no password here.")
)

type UserService struct {
	repo *Repo
	// issuer is written beside every subject this service stores. It is the one
	// issuer the process trusts, so a subject alone never identifies anybody.
	issuer string
	// local is which door this deployment has: a password form of its own, or an
	// issuer it believes. It decides what a new account is created *with*, which
	// is the one place the two ways in are not interchangeable.
	local bool
}

func NewUserService(s *Repo, issuer string, local bool) *UserService {
	return &UserService{repo: s, issuer: issuer, local: local}
}

// Local reports whether this deployment signs people in with a password. The
// console asks the same question over /auth/config; this copy is for the rules
// that must hold even when nobody is looking at a form.
func (s *UserService) Local() bool { return s.local }

func (s *UserService) Get(ctx context.Context, id string) (*domain.User, error) {
	user, err := s.repo.GetByID(ctx, id)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return user, nil
}

func (s *UserService) List(ctx context.Context, p ListParams) (ListResult, error) {
	return s.repo.List(ctx, p)
}

type CreateUserInput struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	// Subject is the directory identity that opens this account, in a deployment
	// that has one. Empty elsewhere: a standalone deployment opens accounts with
	// Password instead, and an account with neither is one nobody can sign in to.
	Subject string `json:"subject"`
	// Password is the first secret, write-only. It is hashed before it reaches the
	// row and never comes back out of it.
	Password string        `json:"password"`
	Role     domain.Role   `json:"role"`
	Status   domain.Status `json:"status"`
}

func (s *UserService) Create(ctx context.Context, actor *domain.User, in CreateUserInput) (*domain.User, error) {
	fields := map[string]string{}

	username := normalizeHandle(in.Username)
	if s.local {
		if message := validateHandle(username); message != "" {
			fields["username"] = message
		}
	} else {
		username = strings.TrimSpace(in.Subject)
	}

	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email != "" {
		if _, err := mail.ParseAddress(email); err != nil {
			fields["email"] = "Enter a valid email address."
		}
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		fields["name"] = "Name is required."
	} else if len([]rune(name)) > 80 {
		fields["name"] = "Keep the name under 80 characters."
	}

	subject := strings.TrimSpace(in.Subject)
	passwordHash := ""
	if s.local {
		// The other way in is not merely ignored: writing a subject here would
		// store half an identity nobody can check, against an issuer this
		// deployment never configured.
		if subject != "" {
			fields["subject"] = "This deployment signs in with passwords; a directory subject is not used."
		}
		switch hash, err := auth.HashPassword(in.Password); {
		case in.Password == "":
			fields["password"] = "Set a password: it is how this account signs in."
		case errors.Is(err, auth.ErrPasswordTooShort):
			fields["password"] = "Use at least 8 characters."
		case errors.Is(err, auth.ErrPasswordTooLong):
			fields["password"] = "Keep the password under 72 bytes."
		case err != nil:
			return nil, err
		default:
			passwordHash = hash
		}
	} else {
		if in.Password != "" {
			fields["password"] = "This deployment signs in through an issuer; a password is not used."
		}
		switch {
		case subject == "":
			fields["subject"] = "The directory subject is required; it is what opens this account."
		case len(subject) > 255:
			fields["subject"] = "Keep the subject under 255 characters."
		}
	}

	if in.Role == "" {
		// A new account gets the default role, so onboarding does not require an
		// admin to hand out a role first.
		if fallback, err := s.repo.DefaultRole(ctx); err == nil {
			in.Role = domain.Role(fallback.Key)
		} else {
			in.Role = domain.RoleMember
		}
	}
	grantedRank, roleExists := s.roleRank(ctx, in.Role)
	switch {
	case !roleExists:
		fields["role"] = "Unknown role."
	case grantedRank <= actor.RankOf() && actor.RankOf() > domain.RoleOwner.Rank():
		fields["role"] = "You cannot grant a role at or above your own."
	}

	if in.Status == "" {
		in.Status = domain.StatusActive
	}
	if !in.Status.Valid() {
		fields["status"] = "Unknown status."
	}

	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	user, err := s.repo.Create(ctx, CreateParams{
		Username: username, Email: email, Name: name, Role: in.Role, Status: in.Status,
		Issuer: s.issuer, Subject: subject, PasswordHash: passwordHash,
		// The first password is the administrator's, not the person's: it opens the
		// account once and then only asks to be replaced.
		FirstPassword: passwordHash != "",
	})
	if errors.Is(err, ErrUsernameTaken) {
		return nil, httpx.ValidationError(map[string]string{"username": "This username is taken."})
	}
	if errors.Is(err, ErrEmailTaken) {
		return nil, httpx.ValidationError(map[string]string{"email": "This email is already registered."})
	}
	if errors.Is(err, ErrSubjectTaken) {
		return nil, httpx.ValidationError(map[string]string{
			"subject": "This identity already opens another account.",
		})
	}
	if err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("user created", "actor_id", actor.ID, "user_id", user.ID, "role", user.Role)
	return user, nil
}

type UpdateUserInput struct {
	Username *string        `json:"username"`
	Email    *string        `json:"email"`
	Name     *string        `json:"name"`
	Role     *domain.Role   `json:"role"`
	Status   *domain.Status `json:"status"`
	// Subject moves the account to whatever the issuer vouches for. An empty
	// string detaches it, which is how access is revoked without deleting the
	// row the audit trail points at.
	Subject         *string `json:"subject"`
	ExpectedVersion int64   `json:"expectedVersion"`
}

func (s *UserService) Update(ctx context.Context, actor *domain.User, id string, in UpdateUserInput) (*domain.User, error) {
	target, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.assertCanManage(ctx, actor, target, domain.PermUsersUpdate); err != nil {
		return nil, err
	}
	// Editing a name and flipping someone's access are different powers, so a
	// status change asks for its own grant on top of the edit one.
	if in.Status != nil && *in.Status != target.Status {
		if err := authorization.Require(ctx, s.repo, actor, domain.PermUsersSuspend); err != nil {
			return nil, err
		}
	}
	if actor.ID == target.ID && in.Role != nil && *in.Role != target.Role {
		return nil, httpx.NewError(http.StatusForbidden, "self_role_change", "You cannot change your own role.")
	}

	fields := map[string]string{}
	if in.Username != nil {
		if s.local {
			username := normalizeHandle(*in.Username)
			if message := validateHandle(username); message != "" {
				fields["username"] = message
			} else {
				in.Username = &username
			}
		} else if *in.Username != target.Subject {
			fields["username"] = "The username is the directory subject."
		}
	}
	if in.Email != nil {
		email := strings.ToLower(strings.TrimSpace(*in.Email))
		if email != "" {
			if _, err := mail.ParseAddress(email); err != nil {
				fields["email"] = "Enter a valid email address."
			}
		}
		in.Email = &email
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			fields["name"] = "Name cannot be empty."
		} else if len([]rune(name)) > 80 {
			fields["name"] = "Keep the name under 80 characters."
		} else {
			in.Name = &name
		}
	}
	var grantedRank int
	if in.Role != nil {
		rank, exists := s.roleRank(ctx, *in.Role)
		if !exists {
			fields["role"] = "Unknown role."
		} else {
			grantedRank = rank
		}
	}
	if in.Status != nil && !in.Status.Valid() {
		fields["status"] = "Unknown status."
	}
	if in.Subject != nil {
		subject := strings.TrimSpace(*in.Subject)
		switch {
		case s.local:
			fields["subject"] = "This deployment signs in with passwords; a directory subject is not used."
		case len(subject) > 255:
			fields["subject"] = "Keep the subject under 255 characters."
		default:
			in.Subject = &subject
			if subject != "" {
				in.Username = &subject
			}
		}
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	if in.Role != nil && grantedRank <= actor.RankOf() && actor.RankOf() > domain.RoleOwner.Rank() {
		return nil, httpx.NewError(http.StatusForbidden, "role_escalation", "You cannot grant a role at or above your own.")
	}
	losesOwnership := in.Role != nil && *in.Role != domain.RoleOwner && target.Role == domain.RoleOwner
	deactivated := in.Status != nil && *in.Status != domain.StatusActive
	if losesOwnership || deactivated {
		if err := s.assertNotLastOwner(ctx, target); err != nil {
			return nil, err
		}
	}

	if in.ExpectedVersion == 0 {
		in.ExpectedVersion = target.Version
	}

	updated, err := s.repo.Update(ctx, UpdateParams{
		ID: id, ExpectedVersion: in.ExpectedVersion,
		Username: in.Username, Email: in.Email, Name: in.Name, Role: in.Role, Status: in.Status,
		Issuer: &s.issuer, Subject: in.Subject,
	})
	if errors.Is(err, ErrUsernameTaken) {
		return nil, httpx.ValidationError(map[string]string{"username": "This username is taken."})
	}
	if errors.Is(err, ErrEmailTaken) {
		return nil, httpx.ValidationError(map[string]string{"email": "This email is already registered."})
	}
	if errors.Is(err, ErrSubjectTaken) {
		return nil, httpx.ValidationError(map[string]string{
			"subject": "This identity already opens another account.",
		})
	}
	if errors.Is(err, platformdb.ErrConflict) {
		return nil, httpx.ErrConflict
	}
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("user updated", "actor_id", actor.ID, "user_id", id)
	return updated, nil
}

func (s *UserService) Delete(ctx context.Context, actor *domain.User, id string, expectedVersion int64) error {
	target, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if actor.ID == target.ID {
		return httpx.NewError(http.StatusForbidden, "self_delete", "You cannot delete your own account.")
	}
	if err := s.assertCanManage(ctx, actor, target, domain.PermUsersDelete); err != nil {
		return err
	}
	if err := s.assertNotLastOwner(ctx, target); err != nil {
		return err
	}
	if expectedVersion == 0 {
		expectedVersion = target.Version
	}

	err = s.repo.SoftDelete(ctx, id, expectedVersion)
	if errors.Is(err, platformdb.ErrConflict) {
		return httpx.ErrConflict
	}
	if errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	httpx.Logger(ctx).Info("user deleted", "actor_id", actor.ID, "user_id", id)
	return nil
}

func (s *UserService) UpdateProfile(ctx context.Context, actor *domain.User, name string) (*domain.User, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 {
		return nil, httpx.ValidationError(map[string]string{"name": "Enter a name between 1 and 80 characters."})
	}
	updated, err := s.repo.Update(ctx, UpdateParams{ID: actor.ID, ExpectedVersion: actor.Version, Name: &name})
	if errors.Is(err, platformdb.ErrConflict) {
		return nil, httpx.ErrConflict
	}
	return updated, err
}

// Authenticate is the standalone sign-in: a handle or an address, and a secret.
// The two failures it can report — no such account, wrong password — are one
// answer on purpose, down to the time it takes to say it.
func (s *UserService) Authenticate(ctx context.Context, identifier, password string) (*domain.User, error) {
	if !s.local {
		return nil, errNoLocalPassword
	}
	identifier = strings.TrimSpace(identifier)
	fields := map[string]string{}
	if identifier == "" {
		fields["identifier"] = "Enter your username or email."
	}
	if password == "" {
		fields["password"] = "Enter your password."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	user, err := s.repo.GetByLogin(ctx, identifier)
	if errors.Is(err, platformdb.ErrNotFound) {
		burnPasswordCheck(password)
		return nil, errInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	hash, err := s.repo.PasswordHash(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if hash == "" {
		// An account created by an issuer has no password here. Same answer, same
		// cost: which accounts exist is not a teller's business.
		burnPasswordCheck(password)
		return nil, errInvalidCredentials
	}
	if !auth.VerifyPassword(hash, password) {
		return nil, errInvalidCredentials
	}
	if user.Status == domain.StatusSuspended {
		return nil, errAccountSuspended
	}
	touchLogin(ctx, s.repo, user)
	httpx.Logger(ctx).Info("signed in", "user_id", user.ID)
	return user, nil
}

// ChangePassword replaces the caller's own secret. It asks for the current one
// because a cookie that was left on a machine must not be enough to lock its
// owner out.
func (s *UserService) ChangePassword(ctx context.Context, actor *domain.User, current, next string) error {
	if !s.local {
		return errNoLocalPassword
	}
	hash, err := s.repo.PasswordHash(ctx, actor.ID)
	if err != nil {
		return err
	}
	if hash == "" {
		return errNoLocalPassword
	}
	if !auth.VerifyPassword(hash, current) {
		return httpx.ValidationError(map[string]string{
			"currentPassword": "That is not your current password.",
		})
	}
	nextHash, err := hashPassword(next)
	if err != nil {
		return err
	}
	if err := s.repo.SetPassword(ctx, actor.ID, nextHash); err != nil {
		return err
	}
	httpx.Logger(ctx).Info("password changed", "user_id", actor.ID)
	return nil
}

// ResetPassword is somebody else's secret being replaced. It needs the same
// grant as editing them, and the same rank: a password is a way into an account,
// and handing one out is at least as much power as changing its role.
func (s *UserService) ResetPassword(ctx context.Context, actor *domain.User, id, password string) error {
	if !s.local {
		return errNoLocalPassword
	}
	target, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.assertCanManage(ctx, actor, target, domain.PermUsersUpdate); err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	// The caller chose this one, the account's owner did not: it is a way in, and
	// stays one only until they replace it.
	if err := s.repo.IssuePassword(ctx, target.ID, hash); err != nil {
		return err
	}
	httpx.Logger(ctx).Info("password reset", "actor_id", actor.ID, "user_id", target.ID)
	return nil
}

// hashPassword turns a validation failure into a field error, so a form can say
// what is wrong with the box rather than with the request.
func hashPassword(password string) (string, error) {
	hash, err := auth.HashPassword(password)
	switch {
	case errors.Is(err, auth.ErrPasswordTooShort):
		return "", httpx.ValidationError(map[string]string{"password": "Use at least 8 characters."})
	case errors.Is(err, auth.ErrPasswordTooLong):
		return "", httpx.ValidationError(map[string]string{"password": "Keep the password under 72 bytes."})
	case err != nil:
		return "", err
	}
	return hash, nil
}

// burnPasswordCheck spends the same time a failed comparison would, for the case
// where there was no hash to compare. Without it the answer time tells a stranger
// which handles exist.
var (
	burnOnce sync.Once
	burnHash string
)

func burnPasswordCheck(password string) {
	burnOnce.Do(func() { burnHash, _ = auth.HashPassword("timing-equalizer") })
	auth.VerifyPassword(burnHash, password)
}

func (s *UserService) Roles(ctx context.Context) ([]domain.RoleInfo, error) {
	return s.repo.ListRoles(ctx)
}

func (s *UserService) Overview(ctx context.Context) (*domain.Overview, error) {
	counts, err := s.repo.CountByStatus(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := s.repo.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	recent, err := s.repo.List(ctx, ListParams{Page: 1, PageSize: 10, Sort: "created_at", Order: "desc"})
	if err != nil {
		return nil, err
	}
	return &domain.Overview{
		TotalUsers: counts.Total, ActiveUsers: counts.Active, InvitedUsers: counts.Invited,
		SuspendedUsers: counts.Suspended, NewUsers7d: counts.New7d,
		SignedIn7d: counts.SignedIn7d, NeverSignedIn: counts.NeverSignedIn,
		RoleBreakdown: roles, RecentUsers: recent.Items,
	}, nil
}

// Bootstrap creates the first owner when the instance is empty. Whichever way in
// this deployment uses is seeded with it: a password in standalone, a subject in
// external. Either way the account is opened like every other one, so there is no
// second kind of credential to rotate or to forget about.
func (s *UserService) Bootstrap(ctx context.Context, username, email, name, subject, password string) error {
	counts, err := s.repo.CountByStatus(ctx)
	if err != nil {
		return err
	}
	if counts.Total > 0 {
		return nil
	}

	params := CreateParams{
		Username: username, Email: email, Name: name,
		Role: domain.RoleOwner, Status: domain.StatusActive,
	}
	if s.local {
		if password == "" {
			return errors.New("the first account needs a password: set APP_BOOTSTRAP_PASSWORD")
		}
		if params.PasswordHash, err = auth.HashPassword(password); err != nil {
			return fmt.Errorf("APP_BOOTSTRAP_PASSWORD: %w", err)
		}
		// Not a first password: the deployment's own credential was chosen by
		// whoever runs it, and nobody is standing behind the account to replace it.
	} else {
		subject = strings.TrimSpace(subject)
		if subject == "" {
			return errors.New("the first account needs a subject: set APP_BOOTSTRAP_SUBJECT")
		}
		params.Issuer, params.Subject = s.issuer, subject
		// The directory owns the address and the name; the row keeps only what was proved.
		params.Email, params.Name = "", subject
	}

	user, err := s.repo.Create(ctx, params)
	if errors.Is(err, ErrUsernameTaken) || errors.Is(err, ErrEmailTaken) {
		// Another instance won the race and created the same owner.
		return nil
	}
	if err != nil {
		return err
	}
	httpx.Logger(ctx).Info("bootstrap owner created", "user_id", user.ID, "username", user.Username)
	return nil
}

var handlePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)

func normalizeHandle(handle string) string {
	return strings.ToLower(strings.TrimSpace(handle))
}

// validateHandle returns a human readable message, or "" when the handle is ok.
func validateHandle(handle string) string {
	if handle == "" {
		return "Username is required."
	}
	if !handlePattern.MatchString(handle) {
		return "Use 3-32 characters: lowercase letters, digits, dot, dash or underscore."
	}
	return ""
}

func (s *UserService) assertCanManage(ctx context.Context, actor, target *domain.User, permission string) error {
	if err := authorization.Require(ctx, s.repo, actor, permission); err != nil {
		return err
	}
	// Smaller rank sits higher: a target with a smaller number outranks the actor.
	if target.RankOf() < actor.RankOf() {
		return httpx.NewError(http.StatusForbidden, "insufficient_rank", "You cannot manage a user with a higher role.")
	}
	if target.RankOf() == actor.RankOf() && actor.RankOf() > domain.RoleOwner.Rank() {
		return httpx.NewError(http.StatusForbidden, "insufficient_rank", "You cannot manage a peer with the same role.")
	}
	return nil
}

// roleRank resolves a role key against the table. It exists so granting a role
// validates against the same rows the permission checks read.
func (s *UserService) roleRank(ctx context.Context, role domain.Role) (int, bool) {
	if role == "" {
		return 0, false
	}
	info, err := s.repo.GetRole(ctx, string(role))
	if err != nil {
		return 0, false
	}
	return info.Rank, true
}

func (s *UserService) assertNotLastOwner(ctx context.Context, target *domain.User) error {
	if target.Role != domain.RoleOwner {
		return nil
	}
	owners, err := s.repo.CountByRole(ctx, domain.RoleOwner)
	if err != nil {
		return err
	}
	if owners <= 1 {
		return httpx.NewError(http.StatusConflict, "last_owner", "At least one owner must remain on the platform.")
	}
	return nil
}

// Users reads a set of accounts by id, for the modules that hold ids rather than rows.
func (s *UserService) Users(ctx context.Context, ids []string) ([]domain.User, error) {
	return s.repo.Users(ctx, ids)
}

// CountExisting is how many of these ids name an account that still exists.
func (s *UserService) CountExisting(ctx context.Context, ids []string) (int, error) {
	return s.repo.CountExisting(ctx, ids)
}
