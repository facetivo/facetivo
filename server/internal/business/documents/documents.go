package documents

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// A page is a page, not a database. The body limit is generous enough for a long report and small
// enough that a paste of a binary file is refused instead of stored.
const (
	maxDocumentTitleRunes = 200
	maxDocumentBodyRunes  = 1_000_000
	maxDocumentSlugRunes  = 60
	maxSlugAttempts       = 50
)

// A name a person types, which an agent then repeats: lower case, digits, and the three separators
// a URL and a tool call both survive.
var documentSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*[a-z0-9]$`)

// DocumentService owns pages. Access is by ownership, the same rule agents follow: a page belongs
// to the person who wrote it, and nothing of anybody else's is in it. Sharing is a later decision
// with its own machinery (grants, links), and inventing a permission key now would lock in a
// shape before there is anything to share with.
// ErrSlugTaken means another document in the same home already uses this Agent reference.
var ErrSlugTaken = errors.New("document slug already in use")

type Service struct {
	repo    *Repo
	authz   authorization.Overrides
	members Membership
}

// Membership is the group question a page asks: is this person in the home that owns it, and which
// groups may they see at all. The second is asked once per list; the page then decides the rest.
type Membership interface {
	CanSee(ctx context.Context, groupID, userID string) (bool, error)
	IsManager(ctx context.Context, groupID, userID string) (bool, error)
	VisibleTo(ctx context.Context, actor *domain.User) ([]string, error)
}

func New(repo *Repo, authz authorization.Overrides, members Membership) *Service {
	return &Service{repo: repo, authz: authz, members: members}
}

// DocumentInput is what the editor sends on one save. Absent fields are left alone: an editor that
// sends the body on every keystroke must not have to know the title to avoid clearing it.
type DocumentInput struct {
	Title *string `json:"title"`
	// Slug is the name the page is called by in a conversation — what the tools and the tree list
	// show, and what the agent is handed when it reads or writes one. Absent leaves it alone, and on
	// a create means "derive one from the title". A name is unique inside its home, not across the
	// platform: two people may each have a "notes".
	Slug *string `json:"slug"`
	Body *string `json:"body"`
	// Format is how the page is read rather than what it is stored as — both formats are the same
	// column. Absent leaves it as it was, for the same reason the title is absent most of the time.
	Format *string `json:"format"`
	// GroupID is the home the page is created in. Absent means the caller's own tree; a group means
	// that group's, which they have to be a member of.
	GroupID  *string `json:"groupId"`
	ParentID *string `json:"parentId"`
	// Visibility is who may read the page beyond the people it belongs to. Absent leaves it as it
	// was, which on a create is private: a page is opened to the deployment by an act, not by
	// forgetting to say.
	Visibility *string `json:"visibility"`
	DraftOnly  bool    `json:"draftOnly"`

	ExpectedVersion int64                  `json:"expectedVersion"`
	DraftRevision   *DocumentDraftRevision `json:"draftRevision"`
	RebaseDraft     bool                   `json:"rebaseDraft"`
}

type DocumentDraftRevision struct {
	Seq       int64     `json:"seq"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (revision *DocumentDraftRevision) valid() bool {
	return revision != nil && (revision.Seq == 0 && revision.UpdatedAt.IsZero() || revision.Seq > 0 && !revision.UpdatedAt.IsZero())
}

// home resolves where a page lives. Nil is the caller's own tree; a group is that group's tree, and
// asking for one you are not in is refused as not found rather than forbidden: a group you cannot
// see should not become visible by being named.
func (s *Service) home(ctx context.Context, actor *domain.User, groupID *string) (*string, error) {
	if groupID == nil || *groupID == "" {
		return nil, nil
	}
	seen, err := s.members.CanSee(ctx, *groupID, actor.ID)
	if err != nil {
		return nil, err
	}
	if !seen {
		return nil, httpx.ErrNotFound
	}
	return groupID, nil
}

// documentFormat reads the format a caller asked for. One this build cannot render is refused by
// name rather than stored: a page in an unknown format is a page nobody can open, saved.
func documentFormat(in *string) (*domain.DocumentFormat, error) {
	if in == nil {
		return nil, nil
	}
	format, ok := domain.ParseDocumentFormat(*in)
	if !ok {
		return nil, httpx.ValidationError(map[string]string{
			"format": "a page is written in markdown or html",
		})
	}
	return &format, nil
}

// documentVisibility reads who a caller wants to be able to read the page. A word this build does
// not know is refused rather than ignored: somebody typing "pubic" meant to publish something, and
// silence would leave them with a page that is still private.
func documentVisibility(in *string) (*domain.DocumentVisibility, error) {
	if in == nil {
		return nil, nil
	}
	visibility, ok := domain.ParseDocumentVisibility(*in)
	if !ok {
		return nil, httpx.ValidationError(map[string]string{
			"visibility": "a page is private or public",
		})
	}
	return &visibility, nil
}

// List is one page of one home's tree. A home is the reader's own or a group they are in, and the
// caller names which: the two trees are drawn in different places, and a page that carried both
// would be cut at a boundary nobody chose.
func (s *Service) List(ctx context.Context, actor *domain.User, groupID string, page,
	pageSize int) (DocumentListResult, error) {
	visible, err := s.members.VisibleTo(ctx, actor)
	if err != nil {
		return DocumentListResult{}, err
	}
	return s.repo.ListDocumentNodes(ctx, DocumentListParams{
		OwnerID: actor.ID, GroupID: groupID, VisibleGroups: visible,
		Page: page, PageSize: pageSize,
	})
}

// Library lists individual pages in the current home, including the caller's own pending edits.
func (s *Service) Library(ctx context.Context, actor *domain.User, groupID, search, filter string,
	page, pageSize int) (LibraryResult, error) {
	if filter != "" && filter != "drafts" && filter != "reading" {
		return LibraryResult{}, httpx.ValidationError(map[string]string{"filter": "unknown document filter"})
	}
	visible, err := s.members.VisibleTo(ctx, actor)
	if err != nil {
		return LibraryResult{}, err
	}
	return s.repo.Library(ctx, DocumentListParams{OwnerID: actor.ID, GroupID: groupID,
		VisibleGroups: visible, Page: page, PageSize: pageSize}, strings.TrimSpace(search), filter)
}

// Get is reading a page by its identity. A URL carries the id because a name is a name inside a
// home — two people may each have "notes" — and only the id means one page everywhere.
func (s *Service) Get(ctx context.Context, actor *domain.User, id string) (*domain.Document, error) {
	doc, err := s.repo.GetDocumentByID(ctx, id)
	if err != nil {
		return nil, translateDocument(err)
	}
	if err := s.readable(ctx, actor, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// BySlug is a page by the name a conversation calls it, looked up in the home that conversation
// works in: its group, or the speaker's own tree. It is the only way a name is resolved, because a
// name alone does not say which page it means.
func (s *Service) BySlug(ctx context.Context, actor *domain.User, groupID *string,
	slug string) (*domain.Document, error) {
	doc, err := s.repo.GetDocumentInHome(ctx, actor.ID, groupID, strings.TrimSpace(slug))
	if err != nil {
		return nil, translateDocument(err)
	}
	if err := s.readable(ctx, actor, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// CanWrite is the access rule as an answer rather than as a refusal. The pane opens in one room or
// the other depending on it, and a second copy of the rule on the client would be a copy that can
// disagree — a page that looks editable and refuses every save.
func (s *Service) CanWrite(ctx context.Context, actor *domain.User, doc *domain.Document) (bool, error) {
	err := s.writable(ctx, actor, doc)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, httpx.ErrNotFound):
		return false, nil
	}
	return false, err
}

// editable is Get for the writes: the same row, read only if this person may change it. It exists
// because reading and writing stopped being one rule the moment a page could be read by people it
// does not belong to — a public page is somebody else's to write.
func (s *Service) editable(ctx context.Context, actor *domain.User, id string) (*domain.Document, error) {
	doc, err := s.repo.GetDocumentByID(ctx, id)
	if err != nil {
		return nil, translateDocument(err)
	}
	if err := s.writable(ctx, actor, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// Create makes a page with a name, a place in the tree, whatever was written in it before it had a
// name, and the format that text is to be read in. The slug is derived from the title once and
// never again: a link to a page has to keep working after somebody renames it.
func (s *Service) Create(ctx context.Context, actor *domain.User, in DocumentInput) (*domain.Document, error) {
	title := ""
	if in.Title != nil {
		title = strings.TrimSpace(*in.Title)
	}
	if len([]rune(title)) > maxDocumentTitleRunes {
		return nil, httpx.ValidationError(map[string]string{
			"title": fmt.Sprintf("a title is at most %d characters", maxDocumentTitleRunes),
		})
	}
	// A body sent with the create is the page's first draft, not a field to be reconciled later:
	// an editor that writes a page and saves it in one request would otherwise get an empty page
	// back, with no error to tell it so.
	if in.Body != nil && len([]rune(*in.Body)) > maxDocumentBodyRunes {
		return nil, httpx.ValidationError(map[string]string{
			"body": fmt.Sprintf("a page is at most %d characters", maxDocumentBodyRunes),
		})
	}
	format, err := documentFormat(in.Format)
	if err != nil {
		return nil, err
	}
	visibility, err := documentVisibility(in.Visibility)
	if err != nil {
		return nil, err
	}

	group, err := s.home(ctx, actor, in.GroupID)
	if err != nil {
		return nil, err
	}

	parent, err := s.parent(ctx, actor, in.ParentID, group)
	if err != nil {
		return nil, err
	}

	position, err := s.repo.NextDocumentPosition(ctx, actor.ID, group, parent)
	if err != nil {
		return nil, err
	}

	// A name the caller chose is theirs: a clash is reported, not silently numbered. Only a name
	// derived from a title is retried, because only then was nothing chosen.
	if in.Slug != nil && strings.TrimSpace(*in.Slug) != "" {
		chosen, err := documentSlug(*in.Slug)
		if err != nil {
			return nil, err
		}
		taken, err := s.repo.DocumentSlugTaken(ctx, actor.ID, group, chosen, "")
		if err != nil {
			return nil, err
		}
		if taken {
			return nil, slugTakenError(chosen)
		}
		created, err := s.repo.CreateDocument(ctx, actor.ID, group, chosen, position,
			DocumentWrite{Title: &title, Body: in.Body, Format: format, ParentID: parent,
				Visibility: visibility, DraftOnly: in.DraftOnly})
		if err != nil {
			return nil, translateDocument(err)
		}
		return created, nil
	}

	// The slug is taken before the insert because the unique index is the only thing that can
	// decide the race, and retrying with the next number is how two people creating "Notes" at the
	// same moment both end up with a page.
	base := slugify(title)
	var created *domain.Document
	for attempt := 1; attempt <= maxSlugAttempts; attempt++ {
		candidate := base
		if attempt > 1 {
			candidate = fmt.Sprintf("%s-%d", base, attempt)
		}
		created, err = s.repo.CreateDocument(ctx, actor.ID, group, candidate, position,
			DocumentWrite{Title: &title, Body: in.Body, Format: format, ParentID: parent,
				Visibility: visibility, DraftOnly: in.DraftOnly})
		if err == nil {
			return created, nil
		}
		if !errors.Is(err, ErrSlugTaken) {
			return nil, translateDocument(err)
		}
	}
	return nil, fmt.Errorf("no free slug for %q after %d attempts", base, maxSlugAttempts)
}

// DraftOf is the caller's unfinished copy of a page, or nil. Nil is the ordinary answer: most pages
// are read the way they were published.
func (s *Service) DraftOf(ctx context.Context, actor *domain.User,
	slug string) (*domain.DocumentDraft, error) {
	doc, err := s.Get(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	draft, err := s.repo.GetDocumentDraft(ctx, doc.ID, actor.ID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, nil
	}
	return draft, translateDocument(err)
}

// SaveDraft compares both the published version and the writer's draft revision before saving.
func (s *Service) SaveDraft(ctx context.Context, actor *domain.User, slug string,
	in DocumentInput) (*domain.DocumentDraft, error) {
	doc, err := s.editable(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	if in.ExpectedVersion <= 0 || !in.DraftRevision.valid() {
		return nil, httpx.ValidationError(map[string]string{"draftRevision": "Read the published page and its draft before saving."})
	}
	if in.RebaseDraft && in.DraftRevision.Seq == 0 {
		return nil, httpx.ValidationError(map[string]string{"draftRevision": "Choose a saved draft to review."})
	}
	title := doc.Title
	if in.Title != nil {
		title = strings.TrimSpace(*in.Title)
	}
	if len([]rune(title)) > maxDocumentTitleRunes {
		return nil, httpx.ValidationError(map[string]string{
			"title": fmt.Sprintf("a title is at most %d characters", maxDocumentTitleRunes),
		})
	}
	body := doc.Body
	if in.Body != nil {
		body = *in.Body
	}
	if len([]rune(body)) > maxDocumentBodyRunes {
		return nil, httpx.ValidationError(map[string]string{
			"body": fmt.Sprintf("a page is at most %d characters", maxDocumentBodyRunes),
		})
	}
	draft, err := s.repo.SaveDocumentDraft(ctx, doc.ID, actor.ID, title, body, in.ExpectedVersion, *in.DraftRevision, in.RebaseDraft)
	if err != nil {
		return nil, translateDocument(err)
	}
	return draft, nil
}

// WorkingCopy is the text a page is being read or written *now*: the draft when there is one, and
// what was published when there is not. A run works here rather than on the page, because a change
// nobody has read yet is a draft — the person it belongs to is the one who publishes.
type WorkingCopy struct {
	Slug string
	// GroupID is the home the page belongs to; empty is the author's own. A run compares it with the
	// workspace it works in before handing the text over.
	GroupID string
	Title   string
	Body    string
	Format  domain.DocumentFormat
	// Version is the published version this copy sits on top of.
	Version int64
	// Seq is the draft's write order, or 0 when the copy is the published page — which is also the
	// number a writer sends back to say "I read a page that had no draft on it".
	Seq       int64
	UpdatedAt time.Time
	Draft     bool
}

func (s *Service) WorkingCopy(ctx context.Context, actor *domain.User,
	slug string) (*WorkingCopy, error) {
	doc, err := s.Get(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	return s.workingCopy(ctx, actor, doc)
}

// A tool resolving a slug already has the authorized document. Avoid a
// second fetch of its entire published body before looking up the draft.
func (s *Service) workingCopy(ctx context.Context, actor *domain.User, doc *domain.Document) (*WorkingCopy, error) {
	home := ""
	if doc.GroupID != nil {
		home = *doc.GroupID
	}
	working := &WorkingCopy{
		Slug:    doc.Slug,
		GroupID: home,
		Title:   doc.Title,
		Body:    doc.Body,
		Format:  doc.Format,
		Version: doc.Version,
	}
	draft, err := s.repo.GetDocumentDraft(ctx, doc.ID, actor.ID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return working, nil
	}
	if err != nil {
		return nil, translateDocument(err)
	}
	working.Title, working.Body, working.Seq, working.UpdatedAt, working.Draft = draft.Title, draft.Body, draft.Seq, draft.UpdatedAt, true
	return working, nil
}

// WriteWorkingCopy saves against the page and draft revisions read by the caller.
func (s *Service) WriteWorkingCopy(ctx context.Context, actor *domain.User, slug,
	title, body string, previous WorkingCopy) (*WorkingCopy, error) {
	doc, err := s.editable(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if len([]rune(title)) > maxDocumentTitleRunes {
		return nil, httpx.ValidationError(map[string]string{
			"title": fmt.Sprintf("a title is at most %d characters", maxDocumentTitleRunes),
		})
	}
	if len([]rune(body)) > maxDocumentBodyRunes {
		return nil, httpx.ValidationError(map[string]string{
			"body": fmt.Sprintf("a page is at most %d characters", maxDocumentBodyRunes),
		})
	}
	draft, err := s.repo.SaveDocumentDraft(ctx, doc.ID, actor.ID, title, body, previous.Version,
		DocumentDraftRevision{Seq: previous.Seq, UpdatedAt: previous.UpdatedAt}, false)
	if err != nil {
		return nil, translateDocument(err)
	}
	return &WorkingCopy{
		Slug: doc.Slug, Title: draft.Title, Body: draft.Body, Format: doc.Format,
		Version: previous.Version, Seq: draft.Seq, UpdatedAt: draft.UpdatedAt, Draft: true,
	}, nil
}

// DraftsOf says which pages this person has an unfinished copy of, by page id.
func (s *Service) DraftsOf(ctx context.Context, actor *domain.User) (map[string]bool, error) {
	return s.repo.DocumentDraftsOf(ctx, actor.ID)
}

// DiscardDraft removes the confirmed draft and can remove the author's unpublished page.
func (s *Service) DiscardDraft(ctx context.Context, actor *domain.User, slug string, revision DocumentDraftRevision, expectedVersion int64) (bool, error) {
	doc, err := s.editable(ctx, actor, slug)
	if err != nil {
		return false, err
	}
	removed, err := s.repo.DiscardDocumentDraft(ctx, doc.ID, actor.ID, revision, expectedVersion)
	return removed, translateDocument(err)
}

func (s *Service) Update(ctx context.Context, actor *domain.User, slug string,
	in DocumentInput) (*domain.Document, error) {
	doc, err := s.editable(ctx, actor, slug)
	if err != nil {
		return nil, err
	}

	var title *string
	if in.Title != nil {
		trimmed := strings.TrimSpace(*in.Title)
		if len([]rune(trimmed)) > maxDocumentTitleRunes {
			return nil, httpx.ValidationError(map[string]string{
				"title": fmt.Sprintf("a title is at most %d characters", maxDocumentTitleRunes),
			})
		}
		title = &trimmed
	}
	if in.Body != nil && len([]rune(*in.Body)) > maxDocumentBodyRunes {
		return nil, httpx.ValidationError(map[string]string{
			"body": fmt.Sprintf("a page is at most %d characters", maxDocumentBodyRunes),
		})
	}
	// The format is decided once, when the page is made. Switching it later does not convert the
	// text — it only changes what the same characters are read as — so a page written as markdown
	// and declared html afterwards renders its own paragraphs as one blob. Refusing the change is
	// the honest answer: make the page you want, or keep the one you have.
	if in.Format != nil {
		if parsed, err := documentFormat(in.Format); err != nil {
			return nil, err
		} else if parsed != nil && *parsed != doc.Format {
			return nil, httpx.ValidationError(map[string]string{
				"format": "a page is written in the format it was created in",
			})
		}
	}

	// Who may read the page is the owner's decision, for the same reason a link is: a page opened to
	// the deployment is the sort of thing the person whose text it is decides, and a member of the
	// group it lives in is not that person. A page in a group has no such decision to make: the
	// group is who reads it.
	visibility, err := documentVisibility(in.Visibility)
	if err != nil {
		return nil, err
	}
	if visibility != nil && doc.GroupID != nil {
		return nil, httpx.ValidationError(map[string]string{
			"visibility": "a page in a group is read by that group; take it out to decide who else reads it",
		})
	}
	if visibility != nil && doc.OwnerID != actor.ID {
		return nil, httpx.ValidationError(map[string]string{
			"visibility": "only the page's owner can decide who may read it",
		})
	}

	// A name can change, unlike the format: it is what the page is called, not what it is. The home
	// it lives in is what it has to be unique in, and changing it does not move the page.
	var name *string
	if in.Slug != nil {
		chosen, err := documentSlug(*in.Slug)
		if err != nil {
			return nil, err
		}
		if chosen != doc.Slug {
			taken, err := s.repo.DocumentSlugTaken(ctx, doc.OwnerID, doc.GroupID, chosen, doc.ID)
			if err != nil {
				return nil, err
			}
			if taken {
				return nil, slugTakenError(chosen)
			}
			name = &chosen
		}
	}

	if in.DraftRevision != nil && (!in.DraftRevision.valid() || in.Body == nil && title == nil) {
		return nil, httpx.ValidationError(map[string]string{"draftRevision": "Supply the revision of the draft being published."})
	}
	updated, err := s.repo.UpdateDocument(ctx, doc.ID,
		DocumentWrite{ActorID: actor.ID, Title: title, Body: in.Body, Visibility: visibility, Slug: name, DraftRevision: in.DraftRevision},
		in.ExpectedVersion)
	if err != nil {
		return nil, translateDocument(err)
	}
	return updated, nil
}

// MoveInput is one drop. `ParentID` nil means the top level; `BeforeID` is the sibling the page
// lands in front of, or nil for the end of that group.
//
// One input for both gestures a drag can mean, because they are one edit: where a page sits is a
// parent and an index, and a tree that answered them with two endpoints would need two rules for
// what happens between them.
type MoveInput struct {
	// GroupID is the home the page moves to. Absent keeps the one it has, empty moves it to the
	// person's own tree, and a group id publishes it there.
	GroupID  *string `json:"groupId"`
	ParentID *string `json:"parentId"`
	BeforeID *string `json:"beforeId"`
}

// Move puts a page (and, by the tree's own shape, everything under it) somewhere else.
//
// The whole subtree travels for free: children point at their parent, so moving the parent moves
// them. That is also why the only thing to refuse is a destination inside the page itself —
// otherwise the branch would be cut off from the root and cease to exist for anybody.
func (s *Service) Move(ctx context.Context, actor *domain.User, id string,
	in MoveInput) (*domain.Document, error) {
	doc, err := s.editable(ctx, actor, id)
	if err != nil {
		return nil, err
	}

	visible, err := s.members.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}

	// The page can change home as well as place: publishing a personal page into a group, or
	// taking one back out. Both are the same row changing, and both are somebody's decision rather
	// than a side effect of dragging.
	home := doc.GroupID
	if in.GroupID != nil {
		chosen := strings.TrimSpace(*in.GroupID)
		if chosen == "" {
			home = nil
		} else {
			// A space open to everyone is a space anybody may write into: it says so, and its
			// grants reach the same people.
			seen, err := s.members.CanSee(ctx, chosen, actor.ID)
			if err != nil {
				return nil, err
			}
			if !seen {
				return nil, httpx.ValidationError(map[string]string{
					"groupId": "that group is not yours to publish into",
				})
			}
			home = &chosen
		}
	}
	// Taking a page out of a group hides it from everyone else, so it is the owner's call and
	// nobody else's — a member cannot make the team's page disappear.
	if doc.GroupID != nil && home == nil && doc.OwnerID != actor.ID {
		return nil, httpx.ValidationError(map[string]string{
			"groupId": "only the page's owner can take it out of the group",
		})
	}

	// The checks below are map lookups rather than a walk of queries, and they need two trees at
	// most: the one the page is in and the one it is going to. Reading every tree the reader can
	// see would answer the same questions about homes the move never touches.
	homes := []string{homeKey(doc.GroupID)}
	if destination := homeKey(home); destination != homes[0] {
		homes = append(homes, destination)
	}
	nodes := make([]domain.DocumentNode, 0, 64)
	for _, key := range homes {
		part, err := s.repo.DocumentNodesIn(ctx, actor.ID, visible, key)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, part...)
	}
	parentOf := make(map[string]*string, len(nodes))
	groupOf := make(map[string]*string, len(nodes))
	childrenOf := make(map[string][]string, len(nodes))
	for _, node := range nodes {
		parentOf[node.ID] = node.ParentID
		groupOf[node.ID] = node.GroupID
		key := ""
		if node.ParentID != nil {
			key = *node.ParentID
		}
		childrenOf[key] = append(childrenOf[key], node.ID)
	}

	target := in.ParentID
	if target != nil && *target == "" {
		target = nil
	}
	if target != nil {
		if _, ok := parentOf[*target]; !ok {
			return nil, httpx.ValidationError(map[string]string{
				"parentId": "that page is not one of yours",
			})
		}
		if insideSubtree(parentOf, doc.ID, *target) {
			return nil, httpx.ValidationError(map[string]string{
				"parentId": "a page cannot go inside itself or its own children",
			})
		}
		// A tree is one home: dragging a personal page into a group's folder would publish it to
		// everybody in that group without saying so, and the other direction would hide it.
		if !sameHome(groupOf[*target], home) {
			return nil, httpx.ValidationError(map[string]string{
				"parentId": "that page is in a different tree",
			})
		}
	}

	// A name is unique in its home, so a page carrying "notes" into a group that already has one is
	// a clash the mover has to see: the index would refuse the move anyway, and a transaction that
	// fails after the subtree has moved is worse than a sentence before it.
	if !sameHome(doc.GroupID, home) {
		taken, err := s.repo.DocumentSlugTaken(ctx, doc.OwnerID, home, doc.Slug, doc.ID)
		if err != nil {
			return nil, err
		}
		if taken {
			return nil, slugTakenError(doc.Slug)
		}
	}

	// The destination's children, in order, without the page being moved — it is inserted rather
	// than left in place, or moving down the list would be a no-op.
	key := ""
	if target != nil {
		key = *target
	}
	order := make([]string, 0, len(childrenOf[key]))
	for _, id := range childrenOf[key] {
		if id != doc.ID {
			order = append(order, id)
		}
	}

	at := len(order)
	if in.BeforeID != nil {
		for index, id := range order {
			if id == *in.BeforeID {
				at = index
				break
			}
		}
	}
	order = append(order, "")
	copy(order[at+1:], order[at:])
	order[at] = doc.ID

	if err := s.repo.MoveDocument(ctx, doc.ID, home, target, order); err != nil {
		return nil, translateDocument(err)
	}
	return s.repo.GetDocumentByID(ctx, doc.ID)
}

// insideSubtree walks up from a page to the root: if the page being moved is on the way, the
// destination is inside it. Upwards rather than downwards because a tree is shallow and a subtree
// can be the whole document set.
func insideSubtree(parentOf map[string]*string, moving string, from string) bool {
	for id := from; ; {
		if id == moving {
			return true
		}
		parent := parentOf[id]
		if parent == nil {
			return false
		}
		id = *parent
	}
}

// Delete removes a page and everything under it. Writing a page is the group's, but ending one is
// its owner's: a member who can fix a sentence is not therefore the person who decides the page
// should stop existing, and a delete takes its children with it.
func (s *Service) Delete(ctx context.Context, actor *domain.User, slug string,
	expectedVersion int64) error {
	doc, err := s.editable(ctx, actor, slug)
	if err != nil {
		return err
	}
	if doc.OwnerID != actor.ID {
		// The person who made the space can tidy it: a page somebody else left behind is still in
		// their space. A member who can edit is not a manager, so editing still does not delete.
		manager := false
		if doc.GroupID != nil {
			var err error
			manager, err = s.members.IsManager(ctx, *doc.GroupID, actor.ID)
			if err != nil {
				return err
			}
		}
		if !manager {
			return httpx.ValidationError(map[string]string{
				"slug": "only the page's owner, or the person who made the space, can delete it",
			})
		}
	}
	return translateDocument(s.repo.DeleteDocument(ctx, doc.ID, expectedVersion))
}

// parent checks that the page a new one goes under exists and is the caller's. A page under
// somebody else's would be a tree with a branch the owner cannot open.
func (s *Service) parent(ctx context.Context, actor *domain.User, id *string,
	group *string) (*string, error) {
	if id == nil || *id == "" {
		return nil, nil
	}
	doc, err := s.repo.GetDocumentByID(ctx, *id)
	if err != nil {
		return nil, translateDocument(err)
	}
	// A page and its children are one tree: a personal page cannot hang under a group's, and a
	// group's cannot hang under somebody's own.
	if !sameHome(doc.GroupID, group) {
		return nil, httpx.ValidationError(map[string]string{
			"parentId": "that page is in a different tree",
		})
	}
	if err := s.writable(ctx, actor, doc); err != nil {
		return nil, httpx.ValidationError(map[string]string{
			"parentId": "that page is not one of yours",
		})
	}
	return &doc.ID, nil
}

// Owners can read their documents. For other readers, personal documents use their visibility
// setting and group documents inherit access from the group.
func (s *Service) readable(ctx context.Context, actor *domain.User, doc *domain.Document) error {
	if doc.OwnerID == actor.ID || (doc.GroupID == nil && doc.Visibility == domain.DocumentPublic) {
		return nil
	}
	if doc.GroupID == nil {
		return httpx.ErrNotFound
	}
	seen, err := s.members.CanSee(ctx, *doc.GroupID, actor.ID)
	if err != nil {
		return err
	}
	if !seen {
		return httpx.ErrNotFound
	}
	return nil
}

// writable is the rule for changing one: the people it belongs to, and nobody else. Visibility is
// deliberately absent from it — making a page readable is not handing out a pen.
func (s *Service) writable(ctx context.Context, actor *domain.User, doc *domain.Document) error {
	if doc.OwnerID == actor.ID {
		return nil
	}
	if doc.GroupID == nil {
		return httpx.ErrNotFound
	}
	seen, err := s.members.CanSee(ctx, *doc.GroupID, actor.ID)
	if err != nil {
		return err
	}
	if !seen {
		return httpx.ErrNotFound
	}
	return nil
}

// homeKey is a tree's address: the group's id, or nothing for the reader's own tree.
func homeKey(groupID *string) string {
	if groupID == nil {
		return ""
	}
	return *groupID
}

func sameHome(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func translateDocument(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, platformdb.ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, platformdb.ErrConflict):
		return httpx.NewError(409, "version_conflict",
			"This page changed elsewhere. Reload it and make the edit again.")
	case errors.Is(err, ErrSlugTaken):
		// Only the retry loop above should see this one; reaching here means it ran out.
		return fmt.Errorf("document slug: %w", err)
	}
	return err
}

// documentSlug is the shape a name may take: lower case, digits, and the three separators a URL and
// a tool call both survive. It is checked here rather than left to the page, because a name is
// something a person types and something an agent repeats back.
func documentSlug(raw string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(raw))
	if !documentSlugPattern.MatchString(name) {
		return "", httpx.ValidationError(map[string]string{
			"slug": "a name is lower-case letters, digits, dots, dashes and underscores, " +
				"starting and ending with a letter or digit",
		})
	}
	return name, nil
}

func slugTakenError(name string) error {
	return httpx.NewError(409, "document_slug_taken",
		fmt.Sprintf("%q is already a page in this home; choose another name", name))
}

// slugify is what a URL can carry: the letters and digits of the title, lowercased, with every run
// of anything else squeezed to one hyphen.
//
// Letters rather than ASCII, because a title written in Chinese should not become "doc-7". What
// comes out is percent-encoded on the wire, which every browser and every chat client already
// does with a link.
func slugify(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteRune('-')
				dash = true
			}
		}
		if b.Len() >= maxDocumentSlugRunes*4 {
			break
		}
	}

	slug := strings.Trim(b.String(), "-")
	if runes := []rune(slug); len(runes) > maxDocumentSlugRunes {
		slug = strings.Trim(string(runes[:maxDocumentSlugRunes]), "-")
	}
	if slug == "" {
		return "page"
	}
	return slug
}
