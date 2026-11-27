package objects

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// OriginToolCall is what a tool's answer is recorded as having come from. It is the one kind the
// sweep knows how to check today; the constraint allows others for objects that will arrive another
// way — a migration, a backfill — and those are reclaimed only when somebody adds them here. Bytes a
// client uploaded carry no origin at all: nobody computed them, so nothing can stop pointing at them.
const OriginToolCall = "tool_call"

// KindUpload is what an object handed over by a client is recorded as. It is not a producer: nobody
// computed these bytes, somebody brought them.
const KindUpload = "upload"

// maxObjectBytes bounds what one write may hold. The bytes live inline in the row, so this is the
// size at which that stops being the right place for them — it is a limit, not a target.
const maxObjectBytes = 32 << 20

// Groups is the membership question a shared object asks. An object put in a space is read by that
// space, which is the same rule the question that produced it was asked under.
type Groups interface {
	CanSee(ctx context.Context, groupID, userID string) (bool, error)
}

type Service struct {
	repo   *Repo
	groups Groups
}

func New(repo *Repo, groups Groups) *Service { return &Service{repo: repo, groups: groups} }

// PutInput is one body, and the words the caller wants stored beside it.
type PutInput struct {
	GroupID     string
	Kind        string
	ContentType string
	Body        []byte
	// OriginKind and OriginID are what it came from, empty for something written down with no origin.
	// A kind the sweep knows is a kind whose rows are reclaimed when their origin goes; anything else
	// stays until somebody deletes it.
	OriginKind string
	OriginID   string
	// Prefix is what the caller wants the row to sit under, taken as a string, and Meta is the rest
	// of what it is. The name is not part of the input: it is generated from the id and appended, so
	// the same prefix can be written to again and again without two writes landing on one address.
	// Empty when it is stored for a reply rather than for something outside the conversation — a
	// chart fence that draws it once and is done, and is addressed by its id.
	Prefix string
	Meta   map[string]string
}

// A prefix is a string, and only that. Nothing parses it and nothing refuses it for its shape: a
// slash in one is a character like any other, and whether there is one on the end is the caller's
// business. What it has to be is short enough to be an index entry — a prefix is how every read
// finds its rows, so it is not the place for a document.
const maxPrefixBytes = 1024

// checkPrefix is the whole of the rule.
func checkPrefix(prefix string) error {
	if len(prefix) > maxPrefixBytes {
		return httpx.NewError(http.StatusBadRequest, "invalid_input",
			"A prefix is at most 1024 bytes: it is how the row is found, not what is in it.")
	}
	return nil
}

// Put stores one object under an id.
//
// It is the only way anything enters this table, whether it came from a tool that was told to put its
// answer away or from a call that handed over bytes of its own. The difference between those two is
// who assembled the object, not where the bytes go.
func (s *Service) Put(ctx context.Context, actor *domain.User,
	in PutInput) (*domain.Object, error) {
	if actor == nil {
		return nil, httpx.NewError(http.StatusForbidden, "forbidden",
			"Storing an object needs an authenticated user.")
	}
	if in.Kind == "" {
		return nil, httpx.NewError(http.StatusBadRequest, "invalid_input",
			"A stored object has to say what produced it.")
	}
	if len(in.Body) == 0 {
		return nil, httpx.NewError(http.StatusBadRequest, "invalid_input",
			"There is nothing to store.")
	}
	// Bytes nobody named are bytes nobody named: octet-stream is the honest answer, and a caller with
	// something more specific to say says it.
	if in.ContentType == "" {
		in.ContentType = "application/octet-stream"
	}
	if err := checkPrefix(in.Prefix); err != nil {
		return nil, err
	}
	// A space is somebody's, and putting bytes into one is publishing them to it. A run comes with a
	// space it was already working in; a client says which one it means, and saying it is not the
	// same as being in it.
	if in.GroupID != "" {
		if s.groups == nil {
			return nil, httpx.ErrNotFound
		}
		seen, err := s.groups.CanSee(ctx, in.GroupID, actor.ID)
		if err != nil {
			return nil, err
		}
		if !seen {
			return nil, httpx.ErrNotFound
		}
	}
	in.Meta = cleanMeta(in.Meta)
	return s.repo.Create(ctx, CreateParams{
		OwnerID:     actor.ID,
		GroupID:     in.GroupID,
		Kind:        in.Kind,
		ContentType: in.ContentType,
		Body:        in.Body,
		OriginKind:  in.OriginKind,
		OriginID:    in.OriginID,
		Prefix:      in.Prefix,
		Meta:        in.Meta,
	})
}

// cleanMeta is what a pair has to be to be worth storing: a name, a value, and no padding around
// either. The key is a word the page and the writer have to agree on, and one that differs from
// another only in case is the same key with a bug — the same reason the value is folded, since a
// filter that matches `revenue` and not `Revenue` is a filter nobody can predict.
func cleanMeta(meta map[string]string) map[string]string {
	if len(meta) == 0 {
		return nil
	}
	cleaned := make(map[string]string, len(meta))
	for key, value := range meta {
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.ToLower(strings.TrimSpace(value))
		if key == "" || value == "" {
			continue
		}
		cleaned[key] = value
	}
	if len(cleaned) == 0 {
		return nil
	}
	return cleaned
}

// PutObject is the harness's way in: whatever a tool answered, under that tool's name.
//
// Nothing is read out of the bytes. The body is the result as the model was handed it, and the
// handful of things known about it came from the call that asked for it — this module stores what
// it is given and says so.
func (s *Service) PutObject(ctx context.Context, actor *domain.User,
	object tooling.StoredObject) (string, error) {
	stored, err := s.Put(ctx, actor, PutInput{
		GroupID:     object.GroupID,
		Kind:        object.Kind,
		ContentType: "application/json",
		Body:        object.Body,
		OriginKind:  OriginToolCall,
		OriginID:    object.Origin,
		Prefix:      object.Prefix,
		Meta:        object.Meta,
	})
	if err != nil {
		return "", err
	}
	return stored.ID, nil
}

// Sweep reclaims what lost its origin longer ago than this.
//
// Two steps and not one: the rows whose origin is gone have to be found before anything can be said
// about how long they have been that way. Finding is a question per origin kind — for a tool's answer
// it is whether the call is still in the transcript — and deleting is the same for all of them.
func (s *Service) Sweep(ctx context.Context, lostBefore time.Time) (int64, error) {
	if _, err := s.repo.MarkOrphans(ctx); err != nil {
		return 0, err
	}
	return s.repo.SweepOrphans(ctx, lostBefore)
}

// Get is one object as a record, without its contents, for a caller allowed to read it.
//
// The two are separate calls because a condition can be answered from the record alone: a reader
// that already holds the bytes asks "still this one", and reading the body to find out would be the
// work the object exists to avoid.
func (s *Service) Get(ctx context.Context, actor *domain.User, id string) (*domain.Object, error) {
	item, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, absent(err)
	}
	allowed, err := s.readable(ctx, actor, item)
	if err != nil {
		return nil, err
	}
	if !allowed {
		// Not "forbidden": an object somebody may not read is an object they do not know exists.
		return nil, httpx.ErrNotFound
	}
	return item, nil
}

// Body reads the contents of a record Get already let through. It asks for no permission of its
// own: the caller established it a moment ago for this same row, and asking again would read it
// twice to say the same thing.
func (s *Service) Body(ctx context.Context, item *domain.Object) ([]byte, error) {
	body, err := s.repo.Body(ctx, item.ID)
	if err != nil {
		return nil, absent(err)
	}
	return body, nil
}

// List is what the reader may read, newest first, narrowed when they name a prefix or a pair.
//
// The narrowing is the reader's own decision and nothing more: a prefix is a page asking for what was
// put under its own string, and a meta pair is it asking about one of the dimensions that string does
// not carry — a subset of what it could have found without naming anything. The boundary is the space
// the row was put in, and no filter here can move it.
//
// `before` is the creation time of the oldest row the reader already has, empty for the first page.
// Time rather than a count, because the list grows at its head while somebody is reading it.
// BodyForPrefix reads bytes that belong to a prefix the caller authorized by other means — a share
// token, in practice. It is not a way in: the row has to sit under that prefix, so an object outside
// it answers nothing, and the caller has already established that whoever is asking may have the
// rest. A prefix is a string a row starts with, not a separator-delimited path: the name after it is
// generated, and the token in front of it is what makes the match mean one link.
func (s *Service) BodyForPrefix(ctx context.Context, prefix, id string,
) (*domain.Object, []byte, error) {
	item, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, nil, absent(err)
	}
	if !strings.HasPrefix(item.Prefix, prefix) {
		return nil, nil, httpx.ErrNotFound
	}
	body, err := s.repo.Body(ctx, id)
	if err != nil {
		return nil, nil, absent(err)
	}
	return item, body, nil
}

func (s *Service) List(ctx context.Context, actor *domain.User, prefix string,
	meta map[string]string, before time.Time, limit int) (Page, error) {
	if actor == nil {
		return Page{}, httpx.ErrNotFound
	}
	if err := checkPrefix(prefix); err != nil {
		return Page{}, err
	}
	return s.repo.ListReadable(ctx, prefix, cleanMeta(meta), actor.ID, before, limit)
}

// Delete removes one, by whoever put it there. A shared one is not somebody else's to throw away.
func (s *Service) Delete(ctx context.Context, actor *domain.User, id string) error {
	item, err := s.repo.Get(ctx, id)
	if err != nil {
		return absent(err)
	}
	if actor == nil || item.OwnerID != actor.ID {
		return httpx.ErrNotFound
	}
	return absent(s.repo.Delete(ctx, id))
}

// absent turns "the row is not there" into the answer the API gives for it. Every read here is by
// id, because nothing addresses an object any other way, and an id that finds nothing is a fact
// about the request rather than a fault on this side.
func absent(err error) error {
	if errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	return err
}

func (s *Service) readable(ctx context.Context, actor *domain.User,
	item *domain.Object) (bool, error) {
	if actor == nil {
		return false, nil
	}
	if item.OwnerID == actor.ID {
		return true, nil
	}
	if item.GroupID == "" || s.groups == nil {
		return false, nil
	}
	// Reading what a space holds, so a space open to everyone is readable without joining it; writing
	// into one still asks IsMember.
	return s.groups.CanSee(ctx, item.GroupID, actor.ID)
}
