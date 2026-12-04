package domain

import "time"

// Brief is a workspace's published fact or reference. Dates describe when the facts apply.
type Brief struct {
	ID             string    `json:"id"`
	OwnerID        string    `json:"ownerId"`
	GroupID        string    `json:"groupId,omitempty"`
	Title          string    `json:"title"`
	Body           string    `json:"body,omitempty"`
	Source         string    `json:"source"`
	Applicability  string    `json:"applicability"`
	EffectiveFrom  string    `json:"effectiveFrom,omitempty"`
	EffectiveUntil string    `json:"effectiveUntil,omitempty"`
	Published      bool      `json:"published"`
	Version        int64     `json:"version"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}
