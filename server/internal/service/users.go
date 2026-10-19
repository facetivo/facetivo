package service

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strings"

	"github.com/facetivo/facetivo/server/internal/auth"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// dummyHash keeps failed logins as expensive as successful ones, so response
// timing does not reveal which addresses exist.
const dummyHash = "$2a$12$C6UzMDM.H6dfI/f/IKcEeO1sYQ0F0Jz8M9OQ0m5F5cH7lJ0oQ1YQ."

type UserService struct {
	store *store.Store
}

func NewUserService(s *store.Store) *UserService {
	return &UserService{store: s}
}

func (s *UserService) Authenticate(ctx context.Context, identifier, password string) (*domain.User, error) {
	account, err := s.store.GetByLogin(ctx, identifier)
	if errors.Is(err, store.ErrNotFound) {
		auth.VerifyPassword(dummyHash, password)
		return nil, httpx.NewError(http.StatusUnauthorized, "invalid_credentials", "Username or password is incorrect.")
	}
	if err != nil {
		return nil, err
	}
	if !auth.VerifyPassword(account.PasswordHash, password) {
		return nil, httpx.NewError(http.StatusUnauthorized, "invalid_credentials", "Username or password is incorrect.")
	}
	if account.Status == domain.StatusSuspended {
		return nil, httpx.NewError(http.StatusForbidden, "account_suspended", "This account has been suspended.")
	}
	if err := s.store.TouchLogin(ctx, account.ID); err != nil {
		return nil, err
	}
	return &account.User, nil
}

func (s *UserService) Get(ctx context.Context, id string) (*domain.User, error) {
	account, err := s.store.GetByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &account.User, nil
}

func (s *UserService) List(ctx context.Context, p store.ListParams) (store.ListResult, error) {
	return s.store.List(ctx, p)
}

type CreateUserInput struct {
	Username string        `json:"username"`
	Email    string        `json:"email"`
	Name     string        `json:"name"`
	Password string        `json:"password"`
	Role     domain.Role   `json:"role"`
	Status   domain.Status `json:"status"`
}

func (s *UserService) Create(ctx context.Context, actor *domain.User, in CreateUserInput) (*domain.User, error) {
	fields := map[string]string{}

	username := normalizeHandle(in.Username)
	if message := validateHandle(username); message != "" {
		fields["username"] = message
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

	if in.Role == "" {
		// A new account gets the default role, so onboarding does not require an
		// admin to hand out a role first.
		if fallback, err := s.store.DefaultRole(ctx); err == nil {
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

	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, httpx.ValidationError(map[string]string{"password": err.Error()})
	}

	user, err := s.store.Create(ctx, store.CreateParams{
		Username: username, Email: email, Name: name, PasswordHash: hash, Role: in.Role, Status: in.Status,
		MustChangePassword: true,
	})
	if errors.Is(err, store.ErrUsernameTaken) {
		return nil, httpx.ValidationError(map[string]string{"username": "This username is taken."})
	}
	if errors.Is(err, store.ErrEmailTaken) {
		return nil, httpx.ValidationError(map[string]string{"email": "This email is already registered."})
	}
	if err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("user created", "actor_id", actor.ID, "user_id", user.ID, "role", user.Role)
	return user, nil
}

type UpdateUserInput struct {
	Username        *string        `json:"username"`
	Email           *string        `json:"email"`
	Name            *string        `json:"name"`
	Role            *domain.Role   `json:"role"`
	Status          *domain.Status `json:"status"`
	ExpectedVersion int64          `json:"expectedVersion"`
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
		if err := requireCapability(ctx, s.store, actor, domain.PermUsersSuspend); err != nil {
			return nil, err
		}
	}
	if actor.ID == target.ID && in.Role != nil && *in.Role != target.Role {
		return nil, httpx.NewError(http.StatusForbidden, "self_role_change", "You cannot change your own role.")
	}

	fields := map[string]string{}
	if in.Username != nil {
		username := normalizeHandle(*in.Username)
		if message := validateHandle(username); message != "" {
			fields["username"] = message
		} else {
			in.Username = &username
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

	updated, err := s.store.Update(ctx, store.UpdateParams{
		ID: id, ExpectedVersion: in.ExpectedVersion,
		Username: in.Username, Email: in.Email, Name: in.Name, Role: in.Role, Status: in.Status,
	})
	if errors.Is(err, store.ErrUsernameTaken) {
		return nil, httpx.ValidationError(map[string]string{"username": "This username is taken."})
	}
	if errors.Is(err, store.ErrEmailTaken) {
		return nil, httpx.ValidationError(map[string]string{"email": "This email is already registered."})
	}
	if errors.Is(err, store.ErrConflict) {
		return nil, httpx.ErrConflict
	}
	if errors.Is(err, store.ErrNotFound) {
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

	err = s.store.SoftDelete(ctx, id, expectedVersion)
	if errors.Is(err, store.ErrConflict) {
		return httpx.ErrConflict
	}
	if errors.Is(err, store.ErrNotFound) {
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
	updated, err := s.store.Update(ctx, store.UpdateParams{ID: actor.ID, ExpectedVersion: actor.Version, Name: &name})
	if errors.Is(err, store.ErrConflict) {
		return nil, httpx.ErrConflict
	}
	return updated, err
}

func (s *UserService) ChangePassword(ctx context.Context, actor *domain.User, current, next string) error {
	account, err := s.store.GetByID(ctx, actor.ID)
	if err != nil {
		return err
	}
	// A password that was issued rather than chosen is proven by the session: the
	// account is mid-onboarding, and asking for the password it was just given
	// adds nothing. Everyone else still has to confirm the current one.
	if !account.MustChangePassword {
		if !auth.VerifyPassword(account.PasswordHash, current) {
			return httpx.ValidationError(map[string]string{"currentPassword": "Current password is incorrect."})
		}
	}
	if auth.VerifyPassword(account.PasswordHash, next) {
		return httpx.ValidationError(map[string]string{"newPassword": "Choose a different password."})
	}
	hash, err := auth.HashPassword(next)
	if err != nil {
		return httpx.ValidationError(map[string]string{"newPassword": err.Error()})
	}
	if err := s.store.UpdatePassword(ctx, actor.ID, hash, false); err != nil {
		return err
	}
	httpx.Logger(ctx).Info("password changed", "user_id", actor.ID)
	return nil
}

type ResetPasswordInput struct {
	Password string `json:"password"`
}

func (s *UserService) ResetPassword(ctx context.Context, actor *domain.User, id string, in ResetPasswordInput) error {
	target, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.assertCanManage(ctx, actor, target, domain.PermUsersUpdate); err != nil {
		return err
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return httpx.ValidationError(map[string]string{"password": err.Error()})
	}
	if err := s.store.UpdatePassword(ctx, id, hash, true); err != nil {
		return err
	}
	httpx.Logger(ctx).Info("password reset by admin", "actor_id", actor.ID, "user_id", id)
	return nil
}

func (s *UserService) Roles(ctx context.Context) ([]domain.RoleInfo, error) {
	return s.store.ListRoles(ctx)
}

func (s *UserService) Overview(ctx context.Context) (*domain.Overview, error) {
	counts, err := s.store.CountByStatus(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := s.store.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	recent, err := s.store.List(ctx, store.ListParams{Page: 1, PageSize: 10, Sort: "created_at", Order: "desc"})
	if err != nil {
		return nil, err
	}
	groups, err := s.store.CountGroups(ctx)
	if err != nil {
		return nil, err
	}
	return &domain.Overview{
		TotalUsers: counts.Total, ActiveUsers: counts.Active, InvitedUsers: counts.Invited,
		SuspendedUsers: counts.Suspended, NewUsers7d: counts.New7d,
		SignedIn7d: counts.SignedIn7d, NeverSignedIn: counts.NeverSignedIn, GroupCount: groups,
		RoleBreakdown: roles, RecentUsers: recent.Items,
	}, nil
}

// Bootstrap creates the first owner when the instance is empty.
func (s *UserService) Bootstrap(ctx context.Context, username, email, password, name string) error {
	counts, err := s.store.CountByStatus(ctx)
	if err != nil {
		return err
	}
	if counts.Total > 0 {
		return nil
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	user, err := s.store.Create(ctx, store.CreateParams{
		Username: username, Email: email, Name: name, PasswordHash: hash,
		Role: domain.RoleOwner, Status: domain.StatusActive,
		MustChangePassword: true,
	})
	if errors.Is(err, store.ErrUsernameTaken) || errors.Is(err, store.ErrEmailTaken) {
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
	if err := requireCapability(ctx, s.store, actor, permission); err != nil {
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
	info, err := s.store.GetRole(ctx, string(role))
	if err != nil {
		return 0, false
	}
	return info.Rank, true
}

func (s *UserService) assertNotLastOwner(ctx context.Context, target *domain.User) error {
	if target.Role != domain.RoleOwner {
		return nil
	}
	owners, err := s.store.CountByRole(ctx, domain.RoleOwner)
	if err != nil {
		return err
	}
	if owners <= 1 {
		return httpx.NewError(http.StatusConflict, "last_owner", "At least one owner must remain on the platform.")
	}
	return nil
}
