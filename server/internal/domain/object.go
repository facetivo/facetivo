package domain

import "time"

// Object is bytes a run put away, under an id.
//
// The body is not part of it. A listing is read without the bodies — that is the whole reason the
// body is a column of bytes rather than a field here — and a caller that wants one asks by id.
//
// Everything beside the bytes is what the caller said about them. This layer stores objects and
// hands them back; what the bytes mean, and what to call the place they sit in — those are decisions
// for the domains that produce and read them.
type Object struct {
	ID      string `json:"id"`
	OwnerID string `json:"ownerId"`
	// GroupID is the space it was put in, empty for a personal one. It decides who else may read
	// this: the owner, and the members of that space.
	GroupID string `json:"groupId,omitempty"`
	// Kind is what produced it, in the words of whoever put it there.
	Kind        string `json:"kind"`
	ContentType string `json:"contentType"`
	// Storage is where the bytes are: this row, or a bucket. It is not part of the wire — a reader
	// asks for the bytes and this side answers, and which of the two holds them is nobody's business.
	Storage string `json:"-"`
	// Prefix is where it sits: the string the caller wrote with the name generated for this row on the
	// end — `document/<id>/revenue/<name>` — and empty for bytes addressed by their id alone. A reader
	// asks for any leading part of it and gets everything under that, newest first.
	Prefix string `json:"prefix,omitempty"`
	// Meta says the rest of what the object is, as pairs: a prefix is one dimension, and `report` and
	// `period` are two questions asked about the same bytes.
	Meta map[string]string `json:"meta,omitempty"`
	// Size is what the body costs, so that where these live can be decided from measurements.
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
}
