package domain

import "time"

// ShareItem is one published message: what it said, and — when the sharer said so — the calls behind
// it, already flattened into what a reader needs.
type ShareItem struct {
	Position int          `json:"position"`
	Role     string       `json:"role"`
	Content  string       `json:"content"`
	Tools    []SharedTool `json:"tools,omitempty"`
}

// SharedTool is a call as a reader sees it: no result message id, no version, no bookkeeping.
type SharedTool struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments,omitempty"`
	Result    string `json:"result,omitempty"`
	Status    string `json:"status"`
	ErrorCode string `json:"errorCode,omitempty"`
}

// Share is what a link resolves to.
type Share struct {
	Token     string      `json:"token"`
	Title     string      `json:"title"`
	CreatedAt time.Time   `json:"createdAt"`
	Items     []ShareItem `json:"items"`
	// CreatedBy and RevokedAt are the author's business rather than a reader's: the reader endpoint
	// reads them to answer "is this still shared", and never sends them back out.
	CreatedBy string     `json:"-"`
	RevokedAt *time.Time `json:"-"`
	// ExpiresAt is the other way a link stops working, and it is worth saying out loud on the page.
	ExpiresAt time.Time `json:"expiresAt"`
}

// ShareSummary is one link as its author sees it in a list.
type ShareSummary struct {
	Token        string    `json:"token"`
	Title        string    `json:"title"`
	Items        int       `json:"items"`
	IncludeTools bool      `json:"includeTools"`
	CreatedAt    time.Time `json:"createdAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
}
