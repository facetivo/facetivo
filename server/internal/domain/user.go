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
	Status      Status     `json:"status"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	Version     int64      `json:"version"`
}

// Account carries the credential alongside the projection and never leaves the
// server boundary.
type Account struct {
	User
	PasswordHash string
}

type RoleInfo struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Rank        int    `json:"rank"`
	Builtin     bool   `json:"builtin"`
	MemberCount int    `json:"memberCount"`
}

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

func (r Role) Rank() int {
	switch r {
	case RoleOwner:
		return 100
	case RoleAdmin:
		return 80
	case RoleMember:
		return 10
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
