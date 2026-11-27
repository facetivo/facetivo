package domain

import "time"

// GroupRef is a group as a picker needs it: an id and a name, not a membership count or a
// version. The console still reads the whole Group.
type GroupRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Group is a named set of accounts. It deliberately carries no role and no
// capability: roles stay on the account, groups exist so later grants and
// quotas can target a set of accounts at once.
type Group struct {
	ID string `json:"id"`
	// CreatedBy is who made it. Membership is what every access rule reads, so the person who made
	// a group decides who is in it — and an administrator decides for every group, including one
	// whose creator has left (empty).
	CreatedBy   string `json:"createdBy,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Everyone is whether any account holder may see this group and what it holds, besides its
	// members. It adds no members: a grant made to the group is still a grant to the people in it.
	Everyone bool `json:"everyone"`
	// Instructions is what this space works by, addressed to whoever answers in it: definitions,
	// conventions, who the readers are. It is a section of the prompt, not a replacement for one —
	// the platform's own rules and the agent's behaviour still sit around it.
	Instructions string    `json:"instructions"`
	MemberCount  int       `json:"memberCount"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	Version      int64     `json:"version"`
}
