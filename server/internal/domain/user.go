package domain

import (
	"strings"
	"time"
)

type Role string

const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

type Status string

const (
	StatusActive    Status = "active"
	StatusInvited   Status = "invited"
	StatusSuspended Status = "suspended"
)

// User is the public projection of an account. It is safe to serialize.
// Username is the handle the platform shows; Email is optional contact metadata
// and is the empty string when unset. Neither is a way in on its own: a
// standalone deployment opens the account with a password, an external one with
// the subject its issuer vouches for.
type User struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	Role     Role   `json:"role"`
	RoleRank int    `json:"roleRank"`
	Status   Status `json:"status"`
	// Subject is the directory identity that opens this account, empty when the
	// account is detached (which is how access is revoked without deleting the
	// row the audit trail points at). Read-only: it is written through the
	// account, not beside it.
	Subject string `json:"subject"`
	// HasPassword says whether this deployment can open the account from its own
	// sign-in form. It never leaves as a secret, only as "there is one".
	HasPassword bool `json:"hasPassword"`
	// MustChangePassword says the password on file was typed by somebody else, so
	// the account may change it and nothing else until it does. It lives in the
	// row rather than in the client that would have to remember it.
	MustChangePassword bool `json:"mustChangePassword"`
	// Permissions is filled for the signed-in account only, so the console can
	// enable exactly the actions the API will accept.
	Permissions []string   `json:"permissions,omitempty"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	Version     int64      `json:"version"`
}

// RankOf is the authority for permission checks. Roles live in a table and may
// be created at runtime, so the row's rank wins; the built-in mapping is only a
// fallback for accounts that were never loaded from the database.
func (u User) RankOf() int {
	if u.RoleRank > 0 {
		return u.RoleRank
	}
	return u.Role.Rank()
}

// RoleTranslation is one language's rendering of a role. A role with no row for
// the requested locale falls back to its key, never to another language's text.
type RoleTranslation struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type RoleInfo struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Translations carries every language at once so a locale switch in the
	// console does not need another round trip.
	Translations map[string]RoleTranslation `json:"translations"`
	Rank         int                        `json:"rank"`
	Builtin      bool                       `json:"builtin"`
	IsDefault    bool                       `json:"isDefault"`
	MemberCount  int                        `json:"memberCount"`
	Version      int64                      `json:"version"`
}

// Permission is one capability a role can grant. The set is fixed in code: a row
// only says whether a role has it.
type Permission struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	SortOrder   int    `json:"sortOrder"`
}

// Capabilities are resource:action, not one switch per area: being allowed to
// create an account is a different grant from being allowed to delete one.
const (
	PermUsersCreate  = "platform:users:create"
	PermUsersUpdate  = "platform:users:update"
	PermUsersSuspend = "platform:users:suspend"
	PermUsersDelete  = "platform:users:delete"

	PermGroupsUpdate  = "platform:groups:update"
	PermGroupsDelete  = "platform:groups:delete"
	PermGroupsMembers = "platform:groups:members"

	PermRolesCreate      = "platform:roles:create"
	PermRolesUpdate      = "platform:roles:update"
	PermRolesDelete      = "platform:roles:delete"
	PermRolesPermissions = "platform:roles:permissions"

	PermSettingsUpdate = "platform:settings:update"

	PermProvidersCreate = "ai:providers:create"
	PermProvidersUpdate = "ai:providers:update"
	PermProvidersDelete = "ai:providers:delete"

	PermDataSourcesCreate = "data:datasources:create"
	PermDataSourcesUpdate = "data:datasources:update"
	PermDataSourcesDelete = "data:datasources:delete"
	PermDataSourcesTest   = "data:datasources:test"
	PermDataSourcesQuery  = "data:datasources:query"

	// Behaviour is its own axis: how the product is used, not what it is made of. A person who runs
	// the product for its users may read this without being able to change a dataset.
	PermAnalyticsRead   = "analytics:read"
	PermAnalyticsPeople = "analytics:people"
	// The detail behind a person's numbers: when each visit happened, and what order it went in.
	PermAnalyticsSessions = "analytics:sessions"

	PermDatasetsCreate = "data:datasets:create"
	PermDatasetsUpdate = "data:datasets:update"
	PermDatasetsDelete = "data:datasets:delete"
	PermDatasetsQuery  = "data:datasets:query"
)

type Overview struct {
	TotalUsers     int        `json:"totalUsers"`
	ActiveUsers    int        `json:"activeUsers"`
	InvitedUsers   int        `json:"invitedUsers"`
	SuspendedUsers int        `json:"suspendedUsers"`
	NewUsers7d     int        `json:"newUsers7d"`
	SignedIn7d     int        `json:"signedIn7d"`
	NeverSignedIn  int        `json:"neverSignedIn"`
	GroupCount     int        `json:"groupCount"`
	RoleBreakdown  []RoleInfo `json:"roleBreakdown"`
	RecentUsers    []User     `json:"recentUsers"`
}

// adminDeniedDomains is the inverse of an allowlist: an admin may do everything
// except change the permission system itself. New domains are theirs by default,
// so shipping a feature does not mean shipping it locked until someone edits a
// role. Anything sensitive enough to withhold goes here instead.
var adminDeniedDomains = []string{"platform:roles:"}

// DefaultGrant is what a role holds when nobody has overridden it. Every role
// answers, built-in or not: a team's own role defaults to nothing, an admin
// defaults to everything but the permission system itself, an owner to
// everything.
func DefaultGrant(role Role, permission string) bool {
	switch role {
	case RoleOwner:
		return true
	case RoleAdmin:
		for _, domain := range adminDeniedDomains {
			if strings.HasPrefix(permission, domain) {
				return false
			}
		}
		return true
	}
	return false
}

// IsBuiltin reports whether the platform defines this role's defaults. Owner is
// the one role whose set cannot be overridden.
func IsBuiltin(role Role) bool {
	switch role {
	case RoleOwner, RoleAdmin, RoleMember:
		return true
	}
	return false
}

// EffectivePermissions resolves defaults against overrides. This is the only
// place that decides what a role actually holds.
func EffectivePermissions(role Role, all []string, overrides map[string]bool) []string {
	held := make([]string, 0, len(all))
	for _, permission := range all {
		granted, overridden := overrides[permission]
		if !overridden {
			granted = DefaultGrant(role, permission)
		}
		if granted {
			held = append(held, permission)
		}
	}
	return held
}

// Rank is a position, not a score: smaller means higher authority. Built-ins
// take the first three slots in the order they are listed, and every role a team
// creates is appended after them, so creation order *is* the hierarchy.
func (r Role) Rank() int {
	switch r {
	case RoleOwner:
		return 1
	case RoleAdmin:
		return 2
	case RoleMember:
		return 3
	default:
		return 0
	}
}

func (r Role) Valid() bool {
	switch r {
	case RoleOwner, RoleAdmin, RoleMember:
		return true
	}
	return false
}

func (s Status) Valid() bool {
	switch s {
	case StatusActive, StatusInvited, StatusSuspended:
		return true
	}
	return false
}
