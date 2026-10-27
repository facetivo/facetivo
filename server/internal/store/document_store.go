package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// The digest is computed by the statement that writes the text, not by the caller: a body and its
// digest are one fact, and two ways of producing them are two facts that can disagree.
func bodyDigestSQL(column string) string {
	return `encode(sha256(convert_to(` + column + `, 'UTF8')), 'hex')`
}

const documentColumns = `id, owner_id, group_id, parent_id, position, title, slug, format, visibility,
	body, body_sha256, version, created_at, updated_at`

// DocumentWrite is what one save carries. Pointers are what the caller left out rather than what
// they set to empty: clearing a title and not mentioning it are different edits, and a save that
// renamed a page to "" because a form omitted the field would be a data loss nobody asked for.
type DocumentWrite struct {
	Title *string
	Body  *string
	// Format is how the page is read. Nil on an update leaves it alone, like every other field
	// here: an editor saving a keystroke has no opinion about the format.
	Format *domain.DocumentFormat
	// Visibility is who may read it beyond the people it belongs to. Nil on an update leaves it
	// alone, and nil on a create is private — a page is open to the deployment only once somebody
	// said so.
	Visibility *domain.DocumentVisibility
	// Slug is the name the page is called by in a conversation. Nil on an update leaves it alone;
	// on a create the service has already decided it, one way or the other.
	Slug *string
	// ParentID is read when the page is created. Moving one afterwards is its own operation:
	// unlike a title, a new parent can make a cycle, and that needs a walk to refuse.
	ParentID *string
}

// ListDocumentNodes is every page the reader may see: their own, and the pages of the groups they
// are in. Each node says which tree it belongs to, because the panel draws one tree per home rather
// than one mixed list.
//
// Flat rather than nested, because the tree is the page's to assemble and a server that decided a
// nesting shape would have to decide what happens to an orphan. Nothing here is recursive: a page
// appears once, under its parent, and the client walks it.
func (s *Store) ListDocumentNodes(ctx context.Context, userID string) ([]domain.DocumentNode, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, owner_id, group_id, parent_id, position, title, slug, format, visibility, version,
		       updated_at
		FROM documents d
		WHERE (d.group_id IS NULL AND d.owner_id = $1)
		   OR (d.group_id IS NOT NULL AND EXISTS (
		        SELECT 1 FROM group_members m
		        WHERE m.group_id = d.group_id AND m.user_id = $1))
		ORDER BY d.group_id NULLS FIRST, d.position, d.created_at, d.id
		LIMIT 500`, userID)
	if err != nil {
		return nil, fmt.Errorf("list documents: %w", err)
	}
	defer rows.Close()

	nodes := make([]domain.DocumentNode, 0, 32)
	for rows.Next() {
		var node domain.DocumentNode
		if err := rows.Scan(&node.ID, &node.OwnerID, &node.GroupID, &node.ParentID, &node.Position,
			&node.Title, &node.Slug, &node.Format, &node.Visibility, &node.Version,
			&node.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan document node: %w", err)
		}
		node.UpdatedAt = node.UpdatedAt.UTC()
		nodes = append(nodes, node)
	}
	return nodes, rows.Err()
}

func (s *Store) GetDocumentBySlug(ctx context.Context, slug string) (*domain.Document, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+documentColumns+` FROM documents WHERE lower(slug) = lower($1)`, slug)
	return scanDocument(row)
}

// GetDocumentInHome reads a page by the name people use for it, in the one home that name can mean:
// a group's tree, or — when the group is nil — the caller's own. Two people may both have a "notes"
// in their own tree, and a group may have one of its own; the home is what tells them apart.
func (s *Store) GetDocumentInHome(ctx context.Context, ownerID string, groupID *string,
	slug string) (*domain.Document, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+documentColumns+` FROM documents
		WHERE lower(slug) = lower($1)
		  AND ((group_id IS NULL AND owner_id = $2 AND NULLIF($3, '')::uuid IS NULL) OR group_id = NULLIF($3, '')::uuid)`,
		slug, ownerID, groupID)
	return scanDocument(row)
}

// DocumentSlugTaken answers whether a name is already in use in a home, for the checks a create, a
// rename and a move have to make before the unique index has to. `exceptID` is the page doing the
// asking, so keeping your own name is not a conflict.
func (s *Store) DocumentSlugTaken(ctx context.Context, ownerID string, groupID *string,
	slug, exceptID string) (bool, error) {
	var taken bool
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM documents
			WHERE lower(slug) = lower($1) AND ($4::text = '' OR id <> $4::uuid)
			  AND ((group_id IS NULL AND owner_id = $2 AND NULLIF($3, '')::uuid IS NULL) OR group_id = NULLIF($3, '')::uuid)
		)`, slug, ownerID, groupID, exceptID).Scan(&taken)
	if err != nil {
		return false, fmt.Errorf("document slug taken: %w", err)
	}
	return taken, nil
}

// NextDocumentPosition puts a new page after its siblings rather than in front of them: a page
// somebody just made is the one they are about to open, not the one at the top of the tree.
func (s *Store) NextDocumentPosition(ctx context.Context, ownerID string, groupID *string,
	parentID *string) (int, error) {
	var next int
	// The sibling set is the home's, not the account's: pages under a group belong to the group's
	// tree, and a page's position only means something among the pages beside it.
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(position), -1) + 1 FROM documents
		WHERE parent_id IS NOT DISTINCT FROM $3
		  AND group_id IS NOT DISTINCT FROM $2
		  AND ($2 IS NOT NULL OR owner_id = $1)`, ownerID, groupID, parentID).Scan(&next)
	if err != nil {
		return 0, fmt.Errorf("next document position: %w", err)
	}
	return next, nil
}

func (s *Store) CreateDocument(ctx context.Context, ownerID string, groupID *string, slug string,
	position int, in DocumentWrite) (*domain.Document, error) {
	id := newID()
	now := time.Now().UTC()
	format := domain.DocumentMarkdown
	if in.Format != nil {
		format = *in.Format
	}
	visibility := domain.DocumentPrivate
	if in.Visibility != nil {
		visibility = *in.Visibility
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO documents (id, owner_id, group_id, parent_id, position, title, slug, format,
			visibility, body, body_sha256, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, `+bodyDigestSQL("$10")+`, 1, $11, $11)`,
		id, ownerID, groupID, in.ParentID, position, textOr(in.Title), slug, string(format),
		string(visibility), textOr(in.Body), now)
	if err != nil {
		switch {
		case isUniqueViolation(err):
			return nil, ErrDocumentSlugTaken
		case isForeignKeyViolation(err):
			return nil, fmt.Errorf("unknown parent: %w", ErrNotFound)
		}
		return nil, fmt.Errorf("create document: %w", err)
	}
	return s.GetDocumentBySlug(ctx, slug)
}

// UpdateDocument writes the fields the caller sent and bumps the version in the same statement, so
// two tabs saving at once cannot both win: the second one finds a version that is no longer there
// and is told to re-read rather than quietly overwriting the first.
func (s *Store) UpdateDocument(ctx context.Context, id string, in DocumentWrite,
	expectedVersion int64) (*domain.Document, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE documents SET
			title       = COALESCE($1, title),
			body        = COALESCE($2, body),
			body_sha256 = CASE WHEN $2::text IS NULL THEN body_sha256
			                   ELSE `+bodyDigestSQL("$2::text")+` END,
			format      = COALESCE($3, format),
			slug        = COALESCE($8, slug),
			visibility  = COALESCE($7, visibility),
			version     = version + 1,
			-- Deciding who may read a page is not writing it: the text was published when it was
			-- published, and a flip that moved that time would be the page claiming an edit.
			updated_at  = CASE WHEN $1::text IS NULL AND $2::text IS NULL AND $3::text IS NULL
			                   THEN updated_at ELSE $4 END
		WHERE id = $5 AND version = $6`,
		in.Title, in.Body, in.Format, time.Now().UTC(), id, expectedVersion, in.Visibility, in.Slug)
	if err != nil {
		return nil, fmt.Errorf("update document: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		if _, err := s.GetDocumentByID(ctx, id); err != nil {
			return nil, err
		}
		return nil, ErrConflict
	}
	return s.GetDocumentByID(ctx, id)
}

// IsGroupMember is the one question a group page asks before it is shown or written: is this person
// in the group that owns it. Groups are flat, so there is no second question about the role.
func (s *Store) IsGroupMember(ctx context.Context, groupID, userID string) (bool, error) {
	var member bool
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
		  SELECT 1 FROM group_members WHERE group_id = $1 AND user_id = $2)`,
		groupID, userID).Scan(&member)
	if err != nil {
		return false, fmt.Errorf("read group membership: %w", err)
	}
	return member, nil
}

func (s *Store) GetDocumentByID(ctx context.Context, id string) (*domain.Document, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+documentColumns+` FROM documents WHERE id = $1`, id)
	return scanDocument(row)
}

// MoveDocument puts a page under a parent and renumbers that parent's children in one
// transaction. Renumbering is not tidiness: positions are what a drag changes, and a list that is
// reordered by overwriting two numbers drifts into duplicates as soon as it is used.
func (s *Store) MoveDocument(ctx context.Context, id string, groupID, parentID *string, order []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("move document: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		UPDATE documents SET
			group_id   = $1,
			parent_id  = $2,
			visibility = CASE WHEN $1::uuid IS NULL THEN visibility ELSE 'private' END,
			version    = version + 1,
			updated_at = $3
		WHERE id = $4`, groupID, parentID, time.Now().UTC(), id); err != nil {
		return fmt.Errorf("move document: %w", err)
	}
	// A page's children are the same tree, and a tree is one home: every page under the branch
	// follows it, or half of it would be left in a tree whose root no longer lives there. Moving a
	// branch into a group closes whatever those pages had opened to the deployment at the same
	// time — a group that could hold a public page would be a door nobody in it agreed to.
	if _, err := tx.ExecContext(ctx, `
		WITH RECURSIVE branch AS (
			SELECT id FROM documents WHERE id = $1
			UNION ALL
			SELECT child.id FROM documents child JOIN branch ON child.parent_id = branch.id
		)
		UPDATE documents d SET
			group_id   = $2::uuid,
			visibility = CASE WHEN $2::uuid IS NULL THEN d.visibility ELSE 'private' END,
			version    = d.version + 1
		WHERE d.id IN (SELECT id FROM branch) AND d.id <> $1`, id, groupID); err != nil {
		return fmt.Errorf("move the pages under a document: %w", err)
	}
	for at, sibling := range order {
		if _, err := tx.ExecContext(ctx,
			`UPDATE documents SET position = $1 WHERE id = $2`, at, sibling); err != nil {
			return fmt.Errorf("renumber document: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("move document: %w", err)
	}
	return nil
}

// DeleteDocument removes the page and, by the schema's cascade, everything under it. A tree that
// kept orphaned children would be a tree somebody has to go find them in.
func (s *Store) DeleteDocument(ctx context.Context, id string, expectedVersion int64) error {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM documents WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete document: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := s.GetDocumentByID(ctx, id); err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}

func scanDocument(row scanner) (*domain.Document, error) {
	var item domain.Document
	err := row.Scan(&item.ID, &item.OwnerID, &item.GroupID, &item.ParentID, &item.Position,
		&item.Title, &item.Slug, &item.Format, &item.Visibility, &item.Body, &item.BodySHA256,
		&item.Version, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan document: %w", err)
	}
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

func textOr(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

const draftColumns = `document_id, owner_id, title, body, body_sha256, base_version, seq, updated_at`

func (s *Store) GetDocumentDraft(ctx context.Context, documentID, ownerID string) (*domain.DocumentDraft, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+draftColumns+` FROM document_drafts WHERE document_id = $1 AND owner_id = $2`,
		documentID, ownerID)
	return scanDraft(row)
}

// SaveDocumentDraft is an upsert, not an insert: a draft is written over and over while somebody
// types, and only the latest one is worth anything.
//
// `expected` is how the second writer is kept honest. Nil means "nobody else is writing this" — the
// editor, where the person's keystrokes are the truth. Zero means "I read a page with no draft on
// it": the insert only lands if that is still true. A number means "I read the draft at this seq",
// and a write that arrives after another one is refused rather than applied over it.
func (s *Store) SaveDocumentDraft(ctx context.Context, documentID, ownerID, title, body string,
	baseVersion int64, expected *int64) (*domain.DocumentDraft, error) {
	var expect any
	if expected != nil {
		expect = *expected
	}
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO document_drafts (document_id, owner_id, title, body, body_sha256, base_version,
			seq, updated_at)
		VALUES ($1, $2, $3, $4, `+bodyDigestSQL("$4")+`, $5, 1, $6)
		ON CONFLICT (document_id, owner_id) DO UPDATE SET
			title        = EXCLUDED.title,
			body         = EXCLUDED.body,
			body_sha256  = EXCLUDED.body_sha256,
			seq          = document_drafts.seq + 1,
			updated_at   = EXCLUDED.updated_at
		WHERE $7::bigint IS NULL OR document_drafts.seq = $7`,
		documentID, ownerID, title, body, baseVersion, time.Now().UTC(), expect)
	if err != nil {
		return nil, fmt.Errorf("save draft: %w", err)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return nil, ErrConflict
	}
	return s.GetDocumentDraft(ctx, documentID, ownerID)
}

// DocumentDraftsOf says which pages this person has an unfinished copy of. The tree marks them, and
// a run asks before it reads a page: a page with a draft reads as the draft, not as what was
// published.
func (s *Store) DocumentDraftsOf(ctx context.Context, ownerID string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT document_id FROM document_drafts WHERE owner_id = $1`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("list drafts: %w", err)
	}
	defer rows.Close()
	drafts := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan draft id: %w", err)
		}
		drafts[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list drafts: %w", err)
	}
	return drafts, nil
}

func (s *Store) DeleteDocumentDraft(ctx context.Context, documentID, ownerID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM document_drafts WHERE document_id = $1 AND owner_id = $2`,
		documentID, ownerID); err != nil {
		return fmt.Errorf("delete draft: %w", err)
	}
	return nil
}

func scanDraft(row scanner) (*domain.DocumentDraft, error) {
	var item domain.DocumentDraft
	err := row.Scan(&item.DocumentID, &item.OwnerID, &item.Title, &item.Body, &item.BodySHA256,
		&item.BaseVersion, &item.Seq, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan draft: %w", err)
	}
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}
