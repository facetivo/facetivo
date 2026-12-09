package documents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// The digest is computed by the statement that writes the text, not by the caller: a body and its
// digest are one fact, and two ways of producing them are two facts that can disagree.
func bodyDigestSQL(column string) string {
	return `encode(sha256(convert_to(` + column + `, 'UTF8')), 'hex')`
}

// Repo is this module's own access to its tables.
type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

const documentColumns = `id, owner_id, group_id, parent_id, position, title, slug, format, visibility,
	body, body_sha256, published, version, created_at, updated_at`

// DocumentWrite is what one save carries. Pointers are what the caller left out rather than what
// they set to empty: clearing a title and not mentioning it are different edits, and a save that
// renamed a page to "" because a form omitted the field would be a data loss nobody asked for.
type DocumentWrite struct {
	ActorID string
	Title   *string
	Body    *string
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
	// DraftRevision identifies the actor's draft when publishing it.
	DraftRevision *DocumentDraftRevision
	DraftOnly     bool
}

// ListDocumentNodes is every page the reader may see: their own, and the pages of the groups they
// are in. Each node says which tree it belongs to, because the panel draws one tree per home rather
// than one mixed list.
//
// Flat rather than nested, because the tree is the page's to assemble and a server that decided a
// nesting shape would have to decide what happens to an orphan. Nothing here is recursive: a page
// appears once, under its parent, and the client walks it.
// DocumentListParams is one page of one home's tree. A home is either the reader's own or a group
// they are in, and it is named because the two are different trees that happen to share a table —
// paging across both would cut each of them at an arbitrary point.
type DocumentListParams struct {
	OwnerID       string
	GroupID       string
	VisibleGroups []string
	Page          int
	PageSize      int
}

// DocumentListResult is a page of top-level pages, each with everything filed under it.
type DocumentListResult struct {
	Nodes    []domain.DocumentNode
	Total    int
	Page     int
	PageSize int
}

// documentHome is which pages belong to one home. The personal tree is the reader's own pages that
// sit in no group; a group's tree is that group's pages, and only for somebody in it.
const documentHome = `(($3 = '' AND d.group_id IS NULL AND d.owner_id = $1)
	   OR ($3 <> '' AND d.group_id = NULLIF($3, '')::uuid AND d.group_id = ANY($2::uuid[])))`

// DocumentNodesIn is the whole of one home's tree, without paging.
//
// Moving a page is a decision about a tree — is the destination inside the page being moved, is it
// the same home, what order are the siblings in — and a page of it can answer none of those. It is
// read for the two homes a move could touch, which is as far as the decision reaches.
func (r *Repo) DocumentNodesIn(ctx context.Context, ownerID string, visibleGroups []string,
	groupID string) ([]domain.DocumentNode, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, owner_id, group_id, parent_id, position, title, slug, format, visibility, version,
		       updated_at
		FROM documents d
		WHERE `+documentHome+`
		ORDER BY d.position, d.created_at, d.id`,
		ownerID, platformdb.UUIDArray(visibleGroups), groupID)
	if err != nil {
		return nil, fmt.Errorf("read document tree: %w", err)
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

func (r *Repo) ListDocumentNodes(ctx context.Context, p DocumentListParams) (DocumentListResult, error) {
	// The page counts top-level pages, not rows: a tree cut in the middle of a branch arrives with
	// children whose parent is on another page, and the tree has no honest way to draw that.
	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM documents d WHERE d.parent_id IS NULL AND `+documentHome,
		p.OwnerID, platformdb.UUIDArray(p.VisibleGroups), p.GroupID).Scan(&total); err != nil {
		return DocumentListResult{}, fmt.Errorf("count documents: %w", err)
	}

	page, pageSize := platformdb.ClampPage(p.Page, p.PageSize)
	rows, err := r.db.QueryContext(ctx, `
		WITH RECURSIVE roots AS (
			SELECT d.id FROM documents d
			WHERE d.parent_id IS NULL AND `+documentHome+`
			ORDER BY d.position, d.created_at, d.id
			LIMIT $4 OFFSET $5
		), tree AS (
			SELECT d.* FROM documents d WHERE d.id IN (SELECT id FROM roots)
			UNION ALL
			SELECT child.* FROM documents child JOIN tree parent ON child.parent_id = parent.id
		)
		SELECT node.id, node.owner_id, node.group_id, node.parent_id, node.position,
		       COALESCE(mine.title, node.title), node.slug, node.format, node.visibility, node.version,
		       node.updated_at
		FROM tree node
		LEFT JOIN document_drafts mine ON mine.document_id = node.id AND mine.owner_id = $1
		  AND NOT node.published
		ORDER BY node.position, node.created_at, node.id`,
		p.OwnerID, platformdb.UUIDArray(p.VisibleGroups), p.GroupID, pageSize, (page-1)*pageSize)
	if err != nil {
		return DocumentListResult{}, fmt.Errorf("list documents: %w", err)
	}
	defer rows.Close()

	nodes := make([]domain.DocumentNode, 0, pageSize)
	for rows.Next() {
		var node domain.DocumentNode
		if err := rows.Scan(&node.ID, &node.OwnerID, &node.GroupID, &node.ParentID, &node.Position,
			&node.Title, &node.Slug, &node.Format, &node.Visibility, &node.Version,
			&node.UpdatedAt); err != nil {
			return DocumentListResult{}, fmt.Errorf("scan document node: %w", err)
		}
		node.UpdatedAt = node.UpdatedAt.UTC()
		nodes = append(nodes, node)
	}
	if err := rows.Err(); err != nil {
		return DocumentListResult{}, err
	}
	return DocumentListResult{Nodes: nodes, Total: total, Page: page, PageSize: pageSize}, nil
}

type LibraryEntry struct {
	ID       string                `json:"id"`
	Title    string                `json:"title"`
	Slug     string                `json:"slug"`
	Format   domain.DocumentFormat `json:"format"`
	HasDraft bool                  `json:"hasDraft"`
	EditedAt time.Time             `json:"editedAt"`
}

type LibraryResult struct {
	Items    []LibraryEntry `json:"items"`
	Total    int            `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
}

func (r *Repo) Library(ctx context.Context, p DocumentListParams, search, filter string) (LibraryResult, error) {
	// Only the current writer's draft contributes a title, timestamp or match.
	// Reading uses the published version whenever one exists, just like the document reader.
	source := ` FROM documents d
		LEFT JOIN document_drafts mine ON mine.document_id = d.id AND mine.owner_id = $1
			  AND ($4 <> 'reading' OR NOT d.published)
		WHERE ` + documentHome + `
		AND ($4 <> 'drafts' OR mine.document_id IS NOT NULL)
		AND ($5 = '' OR strpos(lower(d.slug), lower($5)) > 0 OR strpos(lower(d.title), lower($5)) > 0
		      OR strpos(lower(mine.title), lower($5)) > 0)`
	page, pageSize := platformdb.ClampPage(p.Page, p.PageSize)
	result := LibraryResult{Items: []LibraryEntry{}, Page: page, PageSize: pageSize}
	args := []any{p.OwnerID, platformdb.UUIDArray(p.VisibleGroups), p.GroupID, filter, search}
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*)"+source, args...).Scan(&result.Total); err != nil {
		return result, fmt.Errorf("count document library: %w", err)
	}
	rows, err := r.db.QueryContext(ctx, `SELECT d.id, COALESCE(mine.title, d.title), d.slug, d.format,
		mine.document_id IS NOT NULL, GREATEST(d.updated_at, mine.updated_at) AS edited_at`+source+`
		ORDER BY edited_at DESC, d.id LIMIT $6 OFFSET $7`, append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return result, fmt.Errorf("list document library: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item LibraryEntry
		if err := rows.Scan(&item.ID, &item.Title, &item.Slug, &item.Format, &item.HasDraft, &item.EditedAt); err != nil {
			return result, fmt.Errorf("scan document library: %w", err)
		}
		item.EditedAt = item.EditedAt.UTC()
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

// GetDocumentInHome reads a page by the name people use for it, in the one home that name can mean:
// a group's tree, or — when the group is nil — the caller's own. Two people may both have a "notes"
// in their own tree, and a group may have one of its own; the home is what tells them apart.
func (r *Repo) GetDocumentInHome(ctx context.Context, ownerID string, groupID *string,
	slug string) (*domain.Document, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT `+documentColumns+` FROM documents
		WHERE lower(slug) = lower($1)
		  AND ((group_id IS NULL AND owner_id = $2 AND NULLIF($3, '')::uuid IS NULL) OR group_id = NULLIF($3, '')::uuid)`,
		slug, ownerID, groupID)
	return scanDocument(row)
}

// DocumentSlugTaken answers whether a name is already in use in a home, for the checks a create, a
// rename and a move have to make before the unique index has to. `exceptID` is the page doing the
// asking, so keeping your own name is not a conflict.
func (r *Repo) DocumentSlugTaken(ctx context.Context, ownerID string, groupID *string,
	slug, exceptID string) (bool, error) {
	var taken bool
	err := r.db.QueryRowContext(ctx, `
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
func (r *Repo) NextDocumentPosition(ctx context.Context, ownerID string, groupID *string,
	parentID *string) (int, error) {
	var next int
	// The sibling set is the home's, not the account's: pages under a group belong to the group's
	// tree, and a page's position only means something among the pages beside it.
	err := r.db.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(position), -1) + 1 FROM documents
		WHERE parent_id IS NOT DISTINCT FROM $3
		  AND group_id IS NOT DISTINCT FROM $2
		  AND ($2 IS NOT NULL OR owner_id = $1)`, ownerID, groupID, parentID).Scan(&next)
	if err != nil {
		return 0, fmt.Errorf("next document position: %w", err)
	}
	return next, nil
}

func (r *Repo) CreateDocument(ctx context.Context, ownerID string, groupID *string, slug string,
	position int, in DocumentWrite) (*domain.Document, error) {
	id := platformdb.NewID()
	now := time.Now().UTC()
	format := domain.DocumentMarkdown
	if in.Format != nil {
		format = *in.Format
	}
	visibility := domain.DocumentPrivate
	if in.Visibility != nil {
		visibility = *in.Visibility
	}
	// The transaction applies the Agent turn's write fence to the returning insert.
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	body := textOr(in.Body)
	if in.DraftOnly {
		body = ""
	}
	row := tx.QueryRowContext(ctx, `
		INSERT INTO documents (id, owner_id, group_id, parent_id, position, title, slug, format,
				visibility, body, body_sha256, published, version, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, `+bodyDigestSQL("$10")+`, $12, 1, $11, $11)
		RETURNING `+documentColumns,
		id, ownerID, groupID, in.ParentID, position, textOr(in.Title), slug, string(format),
		string(visibility), body, now, !in.DraftOnly)
	created, err := scanDocument(row)
	if err != nil {
		switch {
		case platformdb.IsUniqueViolation(err):
			return nil, ErrSlugTaken
		case platformdb.IsForeignKeyViolation(err):
			return nil, fmt.Errorf("unknown parent: %w", platformdb.ErrNotFound)
		}
		return nil, fmt.Errorf("create document: %w", err)
	}
	if created.Published {
		if err := insertDocumentVersion(ctx, tx, created, ownerID, nil); err != nil {
			return nil, err
		}
	} else if in.Body != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO document_drafts
			(document_id, owner_id, title, body, body_sha256, base_version, seq, updated_at)
			VALUES ($1, $2, $3, $4, `+bodyDigestSQL("$4")+`, $5, 1, $6)`, id, ownerID, created.Title,
			*in.Body, created.Version, now); err != nil {
			return nil, fmt.Errorf("create initial draft: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit document creation: %w", err)
	}
	return created, nil
}

// UpdateDocument writes the fields the caller sent and bumps the version in the same statement, so
// two tabs saving at once cannot both win: the second one finds a version that is no longer there
// and is told to re-read rather than quietly overwriting the first.
func (r *Repo) UpdateDocument(ctx context.Context, id string, in DocumentWrite,
	expectedVersion int64) (*domain.Document, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	previous, err := loadDocumentForWrite(ctx, tx, id, expectedVersion)
	if err != nil {
		return nil, err
	}
	if in.Title != nil || in.Body != nil {
		var revision DocumentDraftRevision
		if in.DraftRevision != nil {
			revision = *in.DraftRevision
		}
		if err := discardDocumentDraft(ctx, tx, id, in.ActorID, revision, true); err != nil {
			return nil, err
		}
	}
	row := tx.QueryRowContext(ctx, `
		UPDATE documents SET
			title       = COALESCE($1, title),
			body        = COALESCE($2, body),
			body_sha256 = CASE WHEN $2::text IS NULL THEN body_sha256
			                   ELSE `+bodyDigestSQL("$2::text")+` END,
			format      = COALESCE($3, format),
			slug        = COALESCE($8, slug),
			visibility  = COALESCE($7, visibility),
			published   = published OR $1::text IS NOT NULL OR $2::text IS NOT NULL,
			version     = version + 1,
			-- Deciding who may read a page is not writing it: the text was published when it was
			-- published, and a flip that moved that time would be the page claiming an edit.
			updated_at  = CASE WHEN $1::text IS NULL AND $2::text IS NULL AND $3::text IS NULL
			                   THEN updated_at ELSE $4 END
		WHERE id = $5 AND version = $6
		RETURNING `+documentColumns,
		in.Title, in.Body, in.Format, time.Now().UTC(), id, expectedVersion, in.Visibility, in.Slug)
	updated, err := scanDocument(row)
	if err != nil {
		return nil, fmt.Errorf("update document: %w", err)
	}
	if previous.Published != updated.Published || previous.Title != updated.Title || previous.Body != updated.Body || previous.Format != updated.Format {
		if err := insertDocumentVersion(ctx, tx, updated, in.ActorID, nil); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit document update: %w", err)
	}
	return updated, nil
}

func (r *Repo) GetDocumentByID(ctx context.Context, id string) (*domain.Document, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+documentColumns+` FROM documents WHERE id = $1`, id)
	return scanDocument(row)
}

// MoveDocument puts a page under a parent and renumbers that parent's children in one
// transaction. Renumbering is not tidiness: positions are what a drag changes, and a list that is
// reordered by overwriting two numbers drifts into duplicates as soon as it is used.
func (r *Repo) MoveDocument(ctx context.Context, id string, groupID, parentID *string, order []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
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
func (r *Repo) DeleteDocument(ctx context.Context, id string, expectedVersion int64) error {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM documents WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete document: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := r.GetDocumentByID(ctx, id); err != nil {
			return err
		}
		return platformdb.ErrConflict
	}
	return nil
}

func scanDocument(row scanner) (*domain.Document, error) {
	var item domain.Document
	err := row.Scan(&item.ID, &item.OwnerID, &item.GroupID, &item.ParentID, &item.Position,
		&item.Title, &item.Slug, &item.Format, &item.Visibility, &item.Body, &item.BodySHA256,
		&item.Published, &item.Version, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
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

// A document can change its slug or audience without publishing new content.
const draftNeedsReview = `EXISTS (SELECT 1 FROM document_versions v
	WHERE v.document_id = document_drafts.document_id AND v.version > document_drafts.base_version)`
const draftColumns = `document_id, owner_id, title, body, body_sha256, base_version, seq, updated_at, ` + draftNeedsReview

func (r *Repo) GetDocumentDraft(ctx context.Context, documentID, ownerID string) (*domain.DocumentDraft, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+draftColumns+` FROM document_drafts WHERE document_id = $1 AND owner_id = $2`,
		documentID, ownerID)
	return scanDraft(row)
}

// SaveDocumentDraft serializes draft updates with publication and checks the draft generation.
func (r *Repo) SaveDocumentDraft(ctx context.Context, documentID, ownerID, title, body string,
	baseVersion int64, expected DocumentDraftRevision, rebase bool) (*domain.DocumentDraft, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	currentVersion, err := lockDocumentDraftParent(ctx, tx, documentID)
	if err != nil {
		return nil, err
	}
	if currentVersion != baseVersion {
		return nil, platformdb.ErrConflict
	}
	draft, err := scanDraft(tx.QueryRowContext(ctx, `
		INSERT INTO document_drafts (document_id, owner_id, title, body, body_sha256, base_version,
			seq, updated_at)
		SELECT $1, $2, $3, $4, `+bodyDigestSQL("$4")+`, $5, 1, $6
		WHERE $7::bigint = 0 OR EXISTS (SELECT 1 FROM document_drafts
			WHERE document_id = $1 AND owner_id = $2 AND seq = $7 AND updated_at = $8)
		ON CONFLICT (document_id, owner_id) DO UPDATE SET
			title        = EXCLUDED.title,
			body         = EXCLUDED.body,
			body_sha256  = EXCLUDED.body_sha256,
			base_version = CASE WHEN $9 THEN EXCLUDED.base_version ELSE document_drafts.base_version END,
			seq          = document_drafts.seq + 1,
			updated_at   = EXCLUDED.updated_at
		WHERE document_drafts.seq = $7 AND document_drafts.updated_at = $8
		RETURNING `+draftColumns,
		documentID, ownerID, title, body, baseVersion, time.Now().UTC(), expected.Seq, expected.UpdatedAt, rebase))
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, platformdb.ErrConflict
	}
	if err != nil {
		return nil, fmt.Errorf("save draft: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return draft, nil
}

func lockDocumentDraftParent(ctx context.Context, tx *sql.Tx, documentID string) (int64, error) {
	var version int64
	err := tx.QueryRowContext(ctx, `SELECT version FROM documents WHERE id = $1 FOR UPDATE`, documentID).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, platformdb.ErrNotFound
	}
	return version, err
}

// DocumentDraftsOf says which pages this person has an unfinished copy of. The tree marks them, and
// a run asks before it reads a page: a page with a draft reads as the draft, not as what was
// published.
func (r *Repo) DocumentDraftsOf(ctx context.Context, ownerID string) (map[string]bool, error) {
	rows, err := r.db.QueryContext(ctx,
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

// The parent lock serializes first-draft abandonment with publication, draft writes and child creation.
func (r *Repo) DiscardDocumentDraft(ctx context.Context, documentID, ownerID string, revision DocumentDraftRevision, expectedVersion int64) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	currentVersion, err := lockDocumentDraftParent(ctx, tx, documentID)
	if err != nil {
		return false, err
	}
	if expectedVersion > 0 && currentVersion != expectedVersion {
		return false, platformdb.ErrConflict
	}
	if err := discardDocumentDraft(ctx, tx, documentID, ownerID, revision, false); err != nil {
		return false, err
	}
	var removed bool
	if expectedVersion > 0 {
		result, err := tx.ExecContext(ctx, `DELETE FROM documents d
			WHERE d.id = $1 AND d.owner_id = $2 AND NOT d.published
			AND NOT EXISTS (SELECT 1 FROM documents WHERE parent_id = d.id)
			AND NOT EXISTS (SELECT 1 FROM document_drafts WHERE document_id = d.id)`, documentID, ownerID)
		if err != nil {
			return false, fmt.Errorf("remove unpublished document: %w", err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return false, err
		}
		removed = count == 1
	}
	return removed, tx.Commit()
}

func discardDocumentDraft(ctx context.Context, tx *sql.Tx, documentID, ownerID string, revision DocumentDraftRevision, publishing bool) error {
	if revision.Seq == 0 {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM document_drafts
			WHERE document_id = $1 AND owner_id = $2)`, documentID, ownerID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return platformdb.ErrConflict
		}
		return nil
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM document_drafts
		WHERE document_id = $1 AND owner_id = $2 AND seq = $3 AND updated_at = $4
		AND (NOT $5 OR NOT `+draftNeedsReview+`)`,
		documentID, ownerID, revision.Seq, revision.UpdatedAt, publishing)
	if err != nil {
		return fmt.Errorf("discard document draft: %w", err)
	}
	affected, err := result.RowsAffected()
	if err == nil && affected == 0 {
		return platformdb.ErrConflict
	}
	return err
}

func scanDraft(row scanner) (*domain.DocumentDraft, error) {
	var item domain.DocumentDraft
	err := row.Scan(&item.DocumentID, &item.OwnerID, &item.Title, &item.Body, &item.BodySHA256,
		&item.BaseVersion, &item.Seq, &item.UpdatedAt, &item.NeedsReview)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan draft: %w", err)
	}
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

// scanner is one row, read column by column: a query and the scan of its result share a reader.
type scanner interface {
	Scan(dest ...any) error
}
