package accounts

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/business/contentlanguage"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

var roleKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{2,31}$`)

// RoleService owns the role table. Roles are the permission axis: an account's
// rank comes from its role row, so only an owner may edit them.
type RoleService struct {
	repo *Repo
}

func NewRoleService(s *Repo) *RoleService { return &RoleService{repo: s} }

type CreateRoleInput struct {
	Key          string                            `json:"key"`
	Name         string                            `json:"name"`
	Description  string                            `json:"description"`
	Translations map[string]domain.RoleTranslation `json:"translations"`
}

type UpdateRoleInput struct {
	Name            *string                           `json:"name"`
	Description     *string                           `json:"description"`
	Translations    map[string]domain.RoleTranslation `json:"translations"`
	IsDefault       *bool                             `json:"isDefault"`
	ExpectedVersion int64                             `json:"expectedVersion"`
}

func (s *RoleService) List(ctx context.Context, locale string) ([]domain.RoleInfo, error) {
	roles, err := s.repo.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	platformLocale, err := contentlanguage.Locale(ctx, s.repo.db)
	if err != nil {
		return nil, err
	}
	for i := range roles {
		roles[i].DefaultLocale = platformLocale
		localizeRole(&roles[i], locale)
	}
	return roles, nil
}

func (s *RoleService) localize(ctx context.Context, role *domain.RoleInfo, locale string) error {
	platformLocale, err := contentlanguage.Locale(ctx, s.repo.db)
	if err != nil {
		return err
	}
	role.DefaultLocale = platformLocale
	localizeRole(role, locale)
	return nil
}

// localizeRole resolves each field from the reader’s language and the platform fallback.
func localizeRole(role *domain.RoleInfo, locale string) {
	role.Name, role.Description = "", ""
	languages := append([]string{locale, strings.SplitN(locale, "-", 2)[0], role.DefaultLocale, "en"}, slices.Sorted(maps.Keys(role.Translations))...)
	for _, language := range languages {
		translation := role.Translations[language]
		if role.Name == "" {
			role.Name = translation.Name
		}
		if role.Description == "" {
			role.Description = translation.Description
		}
		if role.Name != "" && role.Description != "" {
			break
		}
	}
	if role.Name == "" {
		role.Name = role.Key
	}
}

func normalizeRoleTranslations(translations map[string]domain.RoleTranslation, fields map[string]string) map[string]domain.RoleTranslation {
	normalized := make(map[string]domain.RoleTranslation, len(translations))
	for locale, entry := range translations {
		if !domain.IsContentLocale(locale) {
			fields["translations"] = "Write this in one of the interface languages this build supports."
			continue
		}
		entry.Name = strings.TrimSpace(entry.Name)
		entry.Description = strings.TrimSpace(entry.Description)
		if len([]rune(entry.Name)) > 40 {
			fields["translations."+locale+".name"] = "Keep the name under 40 characters."
		}
		if len([]rune(entry.Description)) > 200 {
			fields["translations."+locale+".description"] = "Keep the description under 200 characters."
		}
		normalized[locale] = entry
	}
	return normalized
}

func roleHasName(translations map[string]domain.RoleTranslation) bool {
	for _, entry := range translations {
		if strings.TrimSpace(entry.Name) != "" {
			return true
		}
	}
	return false
}

// PermissionsFor is what the signed-in account may do; the API attaches it to the
// session so the console stops guessing from a rank number.
func (s *RoleService) PermissionsFor(ctx context.Context, roleKey string) ([]string, error) {
	all, err := s.repo.ListPermissions(ctx)
	if err != nil {
		return nil, err
	}
	overrides, err := s.repo.RolePermissionOverrides(ctx, roleKey)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(all))
	for _, permission := range all {
		keys = append(keys, permission.Key)
	}
	return domain.EffectivePermissions(domain.Role(roleKey), keys, overrides), nil
}

func (s *RoleService) Permissions(ctx context.Context) ([]domain.Permission, error) {
	return s.repo.ListPermissions(ctx)
}

func (s *RoleService) RolePermissions(ctx context.Context, key string) ([]string, error) {
	role, err := s.repo.GetRole(ctx, key)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	all, err := s.repo.ListPermissions(ctx)
	if err != nil {
		return nil, err
	}
	overrides, err := s.repo.RolePermissionOverrides(ctx, key)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(all))
	for _, permission := range all {
		keys = append(keys, permission.Key)
	}
	return domain.EffectivePermissions(domain.Role(role.Key), keys, overrides), nil
}

type SetPermissionsInput struct {
	Permissions     []string `json:"permissions"`
	ExpectedVersion int64    `json:"expectedVersion"`
}

// SetPermissions replaces the grant set. Two guards keep the platform usable:
// the actor needs manage_roles, and cannot strip manage_roles from their own role
// (that would lock every owner out of the screen they are standing on).
func (s *RoleService) SetPermissions(ctx context.Context, actor *domain.User, locale, key string, in SetPermissionsInput) (*domain.RoleInfo, error) {
	if err := s.assertCanManageRoles(ctx, actor, domain.PermRolesPermissions); err != nil {
		return nil, err
	}
	current, err := s.repo.GetRole(ctx, key)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	granted := make([]string, 0, len(in.Permissions))
	seen := map[string]struct{}{}
	for _, permission := range in.Permissions {
		trimmed := strings.TrimSpace(permission)
		if trimmed == "" {
			continue
		}
		if _, duplicate := seen[trimmed]; duplicate {
			continue
		}
		seen[trimmed] = struct{}{}
		granted = append(granted, trimmed)
	}

	// Owner is the fixed point the rest of the model refers to; letting it move
	// would make "everything" mean nothing.
	if domain.Role(key) == domain.RoleOwner {
		return nil, httpx.NewError(http.StatusForbidden, "role_owner_fixed",
			"The owner role always holds every permission.")
	}
	if string(actor.Role) == key {
		if _, keeps := seen[domain.PermRolesPermissions]; !keeps {
			return nil, httpx.ValidationError(map[string]string{
				"permissions": "Your own role must keep roles:permissions, or nobody can change roles again.",
			})
		}
	}
	if in.ExpectedVersion == 0 {
		in.ExpectedVersion = current.Version
	}

	// Store the delta, not the set: entries equal to the default are dropped, so a
	// capability added later still reaches this role.
	all, err := s.repo.ListPermissions(ctx)
	if err != nil {
		return nil, err
	}
	overrides := make(map[string]bool, len(all))
	for _, permission := range all {
		_, picked := seen[permission.Key]
		if picked != domain.DefaultGrant(domain.Role(key), permission.Key) {
			overrides[permission.Key] = picked
		}
	}

	role, err := s.repo.SetRolePermissionOverrides(ctx, key, overrides, in.ExpectedVersion)
	switch {
	case errors.Is(err, platformdb.ErrConflict):
		return nil, httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return nil, httpx.ValidationError(map[string]string{"permissions": "Unknown permission."})
	case err != nil:
		return nil, err
	}
	if err := s.localize(ctx, role, locale); err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("role permissions set", "actor_id", actor.ID, "role", key, "count", len(granted))
	return role, nil
}

func (s *RoleService) Members(ctx context.Context, actor *domain.User, key string, page, pageSize int) (ListResult, error) {
	if err := s.assertCanManageRoles(ctx, actor, domain.PermRolesUpdate); err != nil {
		return ListResult{}, err
	}
	if _, err := s.repo.GetRole(ctx, key); err != nil {
		if errors.Is(err, platformdb.ErrNotFound) {
			return ListResult{}, httpx.ErrNotFound
		}
		return ListResult{}, err
	}
	return s.repo.RoleMembers(ctx, key, page, pageSize)
}

func (s *RoleService) Create(ctx context.Context, actor *domain.User, locale string, in CreateRoleInput) (*domain.RoleInfo, error) {
	if err := s.assertCanManageRoles(ctx, actor, domain.PermRolesCreate); err != nil {
		return nil, err
	}

	key := strings.ToLower(strings.TrimSpace(in.Key))
	name := strings.TrimSpace(in.Name)
	description := strings.TrimSpace(in.Description)

	fields := map[string]string{}
	switch {
	case key == "":
		fields["key"] = "A key is required."
	case !roleKeyPattern.MatchString(key):
		fields["key"] = "Use 3-32 characters: lowercase letters, digits, dash or underscore, starting with a letter."
	}
	translations := normalizeRoleTranslations(in.Translations, fields)
	if in.Translations == nil {
		switch {
		case name == "":
			fields["name"] = "A name is required."
		case len([]rune(name)) > 40:
			fields["name"] = "Keep the name under 40 characters."
		}
		if len([]rune(description)) > 200 {
			fields["description"] = "Keep the description under 200 characters."
		}
		translations[locale] = domain.RoleTranslation{Name: name, Description: description}
	} else if !roleHasName(translations) {
		fields["name"] = "A name is required."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	role, err := s.repo.CreateRole(ctx, key, translations)
	switch {
	case errors.Is(err, ErrRoleKeyTaken):
		return nil, httpx.ValidationError(map[string]string{"key": "This key is already in use."})
	case err != nil:
		return nil, err
	}
	if err := s.localize(ctx, role, locale); err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("role created", "actor_id", actor.ID, "role", role.Key, "rank", role.Rank)
	return role, nil
}

func (s *RoleService) Update(ctx context.Context, actor *domain.User, locale, key string, in UpdateRoleInput) (*domain.RoleInfo, error) {
	if err := s.assertCanManageRoles(ctx, actor, domain.PermRolesUpdate); err != nil {
		return nil, err
	}
	current, err := s.repo.GetRole(ctx, key)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	fields := map[string]string{}
	if current.Builtin && (in.Name != nil || in.Description != nil || len(in.Translations) > 0) {
		// Their text comes from the interface catalogs, so letting one instance
		// overwrite it would only create a value nothing reads.
		return nil, httpx.NewError(http.StatusForbidden, "role_builtin",
			"Built-in roles keep the name and description the interface ships.")
	}
	translations := normalizeRoleTranslations(in.Translations, fields)
	legacy := current.Translations[locale]
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			fields["name"] = "A name is required."
		} else if len([]rune(name)) > 40 {
			fields["name"] = "Keep the name under 40 characters."
		}
		legacy.Name = name
	}
	if in.Description != nil {
		description := strings.TrimSpace(*in.Description)
		if len([]rune(description)) > 200 {
			fields["description"] = "Keep the description under 200 characters."
		}
		legacy.Description = description
	}
	if in.Name != nil || in.Description != nil {
		if _, overlaps := translations[locale]; overlaps {
			fields["translations"] = "Use one value per language."
		}
		translations[locale] = legacy
	}
	if len(translations) > 0 {
		combined := maps.Clone(current.Translations)
		maps.Copy(combined, translations)
		if !roleHasName(combined) {
			fields["name"] = "A name is required."
		}
	}
	if in.IsDefault != nil && *in.IsDefault && current.Rank > actor.RankOf() {
		fields["isDefault"] = "You cannot default new accounts to a role above your own."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	if in.ExpectedVersion == 0 {
		in.ExpectedVersion = current.Version
	}

	role, err := s.repo.UpdateRole(ctx, key, translations, in.IsDefault, in.ExpectedVersion)
	switch {
	case errors.Is(err, platformdb.ErrConflict):
		return nil, httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return nil, httpx.ErrNotFound
	case err != nil:
		return nil, err
	}
	if err := s.localize(ctx, role, locale); err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("role updated", "actor_id", actor.ID, "role", key)
	return role, nil
}

func (s *RoleService) Delete(ctx context.Context, actor *domain.User, key string, expectedVersion int64) error {
	if err := s.assertCanManageRoles(ctx, actor, domain.PermRolesDelete); err != nil {
		return err
	}
	current, err := s.repo.GetRole(ctx, key)
	if errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	if current.Builtin {
		return httpx.NewError(http.StatusForbidden, "role_builtin", "Built-in roles cannot be deleted.")
	}
	if current.MemberCount > 0 {
		return httpx.ValidationError(map[string]string{
			"role": "Move the accounts on this role to another one first.",
		})
	}
	if expectedVersion == 0 {
		expectedVersion = current.Version
	}

	err = s.repo.DeleteRole(ctx, key, expectedVersion)
	switch {
	case errors.Is(err, platformdb.ErrConflict):
		return httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, ErrRoleInUse):
		return httpx.ValidationError(map[string]string{
			"role": "Move the accounts on this role to another one first.",
		})
	case err != nil:
		return err
	}
	httpx.Logger(ctx).Info("role deleted", "actor_id", actor.ID, "role", key)
	return nil
}

// rankFieldError enforces the invariant the permission model rests on: a rank
// must be positive and strictly below the operator's own, so nobody can mint a
// role that outranks them.
func (s *RoleService) assertCanManageRoles(ctx context.Context, actor *domain.User, permission string) error {
	return authorization.Require(ctx, s.repo, actor, permission)
}
