package domain

import "time"

// DocumentFormat is how a page's body is read: as prose with its own conventions, or as markup.
//
// It belongs to the page rather than to the request, because it decides what the text means rather
// than who is reading it — the same characters read as markdown are not the same page as those
// characters read as HTML.
type DocumentFormat string

const (
	DocumentMarkdown DocumentFormat = "markdown"
	DocumentHTML     DocumentFormat = "html"
)

// DocumentFormats is every format this build can read, in the order a chooser offers them.
var DocumentFormats = []DocumentFormat{DocumentMarkdown, DocumentHTML}

// ParseDocumentFormat reads what a client asked for. An unknown format is refused rather than
// quietly defaulted: a page stored as the wrong format renders as a wall of source, and the person
// who typed "htm" should hear about it while they can still type something else.
func ParseDocumentFormat(value string) (DocumentFormat, bool) {
	for _, format := range DocumentFormats {
		if string(format) == value {
			return format, true
		}
	}
	return "", false
}

// DocumentVisibility is who may read a page besides the people it belongs to.
//
// It is not a permission and not a share: a private page is its owner's and its group's, and a
// public one is readable by anybody who has an account here and its slug. Writing is not part of the
// question — a page is written by the people it belongs to, whatever its visibility says.
type DocumentVisibility string

const (
	DocumentPrivate DocumentVisibility = "private"
	DocumentPublic  DocumentVisibility = "public"
)

// DocumentVisibilities is every visibility this build understands, in the order a chooser offers
// them.
var DocumentVisibilities = []DocumentVisibility{DocumentPrivate, DocumentPublic}

// ParseDocumentVisibility reads what a client asked for. An unknown value is refused rather than
// quietly read as private: somebody who typed "pubic" asked to publish a page, and answering
// "nothing happened" behind a page that stayed private is the one answer they cannot see.
func ParseDocumentVisibility(value string) (DocumentVisibility, bool) {
	for _, visibility := range DocumentVisibilities {
		if string(visibility) == value {
			return visibility, true
		}
	}
	return "", false
}

// Document is a page: one row of text, held in a tree by ParentID.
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
	// GroupID is the page's home when it is not a person's: a group's pages are readable and
	// writable by every member of that group. Nil is personal, and personal is private.
	GroupID *string `json:"groupId"`
	// Visibility is who may read it beyond that home. A public page is reachable by its slug from
	// anywhere in the deployment; its group and its owner read it all the same.
	Visibility DocumentVisibility `json:"visibility"`
	// Slug is what a URL carries. It is fixed at creation: renaming a page must not break a link
	// somebody already has.
	Slug string `json:"slug"`
	// Format is how the body is read, not what it is stored as: both formats are text.
	Format DocumentFormat `json:"format"`
	Body   string         `json:"body"`
	// BodySHA256 is the digest of Body, written with it. A page is allowed to run by body, not by
	// address: the same slug can be rewritten by a run and still be the page somebody was reading.
	BodySHA256 string    `json:"bodySha256"`
	Published  bool      `json:"published"`
	Version    int64     `json:"version"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// DocumentNode is a page as a tree draws it: everything except the body, which no list reads and
// which on a page of a million characters would be the whole payload.
//
// Format travels with the row because it is also what the row looks like: a page read as markup is
// a different kind of page in a list, and a tree that drew both with the same icon would be telling
// the reader they can be opened the same way.
type DocumentNode struct {
	ID string `json:"id"`
	// OwnerID is whose page this is. The tree needs it because taking a page out of a group is the
	// owner's decision, and on somebody else's page the answer is no.
	OwnerID string `json:"ownerId"`
	// GroupID says whose tree this node is in: nil is the reader's own, a value is that group's.
	GroupID  *string        `json:"groupId"`
	ParentID *string        `json:"parentId"`
	Position int            `json:"position"`
	Title    string         `json:"title"`
	Slug     string         `json:"slug"`
	Format   DocumentFormat `json:"format"`
	// Visibility travels for the same kind of reason: a page anybody can open is worth seeing as
	// one in the list it was opened from.
	Visibility DocumentVisibility `json:"visibility"`
	Version    int64              `json:"version"`
	UpdatedAt  time.Time          `json:"updatedAt"`
}

// DocumentDraft is the page as one writer is writing it, before it is published.
//
// Only published content enters version history. The draft survives a crash or a refresh so a
// writer can continue on another device while the published version stays available to readers.
type DocumentDraft struct {
	DocumentID string `json:"documentId"`
	OwnerID    string `json:"ownerId"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	// BodySHA256 is the digest of Body, so a reader who allowed one draft is asked again about the
	// next one even when nobody published in between.
	BodySHA256 string `json:"bodySha256"`
	// BaseVersion is the published version this draft was started from, so publishing can tell an
	// edit that sat on top of an old page from one that is current.
	BaseVersion int64 `json:"baseVersion"`
	NeedsReview bool  `json:"needsReview"`
	// Seq is the order of the writes to this draft, counting from 1. A writer that read the draft
	// at one number and writes at a later one is writing over somebody else's change, so it is
	// refused instead of applied.
	Seq       int64     `json:"seq"`
	UpdatedAt time.Time `json:"updatedAt"`
}
