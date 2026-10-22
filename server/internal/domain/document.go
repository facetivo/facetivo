package domain

import "time"

// Document is a page: one row of markdown, held in a tree by ParentID.
//
// There is no block model. The body is the page as text, which is what an editor edits, what a
// tool searches and what a renderer draws — one representation rather than three that have to be
// kept in agreement.
type Document struct {
	ID      string `json:"id"`
	OwnerID string `json:"ownerId"`
	// ParentID is the tree. Nil is the top level.
	ParentID *string `json:"parentId"`
	// Position orders the siblings a reader sees under one parent.
	Position int    `json:"position"`
	Title    string `json:"title"`
	// Slug is what a URL carries. It is fixed at creation: renaming a page must not break a link
	// somebody already has.
	Slug     string `json:"slug"`
	Format   string `json:"format"`
	Body     string `json:"body"`
	Version  int64  `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// DocumentNode is a page as a tree draws it: everything except the body, which no list reads and
// which on a page of a million characters would be the whole payload.
type DocumentNode struct {
	ID        string    `json:"id"`
	ParentID  *string   `json:"parentId"`
	Position  int       `json:"position"`
	Title     string    `json:"title"`
	Slug      string    `json:"slug"`
	Version   int64     `json:"version"`
	UpdatedAt time.Time `json:"updatedAt"`
}
