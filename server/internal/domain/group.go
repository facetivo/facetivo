package domain

import "time"

// Group is a named set of accounts. It deliberately carries no role and no
// capability: roles stay on the account, groups exist so later grants and
// quotas can target a set of accounts at once.
type Group struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	MemberCount int       `json:"memberCount"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	Version     int64     `json:"version"`
}
