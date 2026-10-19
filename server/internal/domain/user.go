package domain

import "time"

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
// Username is the login handle; Email is optional contact metadata and is the
// empty string when unset.
type User struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	Role        Role       `json:"role"`
	RoleRank    int        `json:"roleRank"`
	Status      Status     `json:"status"`
	// MustChangePassword is true while the account still carries a password that
	// was issued to it rather than chosen by it.
	MustChangePassword bool `json:"mustChangePassword"`
	// Permissions is filled for the signed-in account only, so the console can
	// enable exactly the actions the API will accept.
	Permissions []string `json:"permissions,omitempty"`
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

// Account carries the credential alongside the projection and never leaves the
// server boundary.
type Account struct {
	User
	PasswordHash string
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
	PermUsersCreate  = "users:create"
	PermUsersUpdate  = "users:update"
	PermUsersSuspend = "users:suspend"
	PermUsersDelete  = "users:delete"

	PermGroupsCreate  = "groups:create"
	PermGroupsUpdate  = "groups:update"
	PermGroupsDelete  = "groups:delete"
	PermGroupsMembers = "groups:members"

	PermRolesCreate      = "roles:create"
	PermRolesUpdate      = "roles:update"
	PermRolesDelete      = "roles:delete"
	PermRolesPermissions = "roles:permissions"

	PermProvidersCreate = "providers:create"
	PermProvidersUpdate = "providers:update"
	PermProvidersDelete = "providers:delete"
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
