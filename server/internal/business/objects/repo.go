package objects

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// Repo is this module's own access to its table.
type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

type CreateParams struct {
	OwnerID     string
	GroupID     string
	Kind        string
	ContentType string
	Body        []byte
	// OriginKind and OriginID are what it came from. They are stored as one coordinate, `kind:id`;
	// two names here because that is how a caller knows them, one column because that is how they
	// mean anything. An empty id is a row written down with no origin — by hand, on purpose — which
	// no sweep ever reclaims.
	OriginKind string
	OriginID   string
	// Prefix is the string it goes under, and Meta the rest of what it is. The name it is given is
	// appended here. Empty for bytes put away only to be drawn in the reply that asked for them.
	Prefix string
	Meta   map[string]string
}

// originOf is the coordinate these two make, empty when there is nothing to point at.
func originOf(kind, id string) string {
	if kind == "" || id == "" {
		return ""
	}
	return kind + ":" + id
}

// The body is deliberately absent: every read of an object that is not asking for its contents is a
// read that should not pay for them.
const objectColumns = `id, owner_id, COALESCE(group_id::text, ''), kind, content_type,
	COALESCE(prefix, ''), meta, size, created_at`

func (r *Repo) Create(ctx context.Context, in CreateParams) (*domain.Object, error) {
	meta, err := json.Marshal(in.Meta)
	if err != nil {
		return nil, fmt.Errorf("encode meta: %w", err)
	}
	if in.Meta == nil {
		meta = []byte("{}")
	}
	// A name that points at no space is absent, not empty: an empty string is not a uuid.
	var group, origin, key any
	if in.GroupID != "" {
		group = in.GroupID
	}
	if coordinate := originOf(in.OriginKind, in.OriginID); coordinate != "" {
		origin = coordinate
	}
	id := platformdb.NewID()
	// The caller's prefix, then the name this row gets. Appended as it stands: no separator is
	// inserted, because a prefix is a string and a caller that wants a slash on the end writes one.
	// The name is the id with the dashes out — random because the id is, unique because it is a key —
	// so two runs of one job land beside each other instead of overwriting each other.
	if in.Prefix != "" {
		key = in.Prefix + strings.ReplaceAll(id, "-", "")
	}
	// Not rounded to the second: "the newest thing put under this part" is a question this column
	// answers, and a run putting two objects away in one second would otherwise make them a tie.
	now := time.Now().UTC()
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO objects (id, owner_id, group_id, kind, content_type,
			size, body, created_at, origin, prefix, meta)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		id, in.OwnerID, group, in.Kind, in.ContentType,
		len(in.Body), in.Body, now, origin, key, meta); err != nil {
		return nil, fmt.Errorf("create object: %w", err)
	}
	return r.Get(ctx, id)
}

func (r *Repo) Get(ctx context.Context, id string) (*domain.Object, error) {
	item, err := scanObject(r.db.QueryRowContext(ctx,
		`SELECT `+objectColumns+` FROM objects WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read object: %w", err)
	}
	return item, nil
}

// Body is the stored bytes, and only them. It is a second read because it is a second decision: a
// listing costs what its metadata costs, and a reader that wants the contents has said so.
func (r *Repo) Body(ctx context.Context, id string) ([]byte, error) {
	var body []byte
	err := r.db.QueryRowContext(ctx, `SELECT body FROM objects WHERE id = $1`, id).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read object body: %w", err)
	}
	return body, nil
}

// Page is one window of a listing, and whether there is another.
//
// `More` is said rather than inferred from "it came back full": a page that fills its limit exactly is
// indistinguishable from one that ended there, and the only way to tell would be a second request
// that comes back empty.
type Page struct {
	Items []domain.Object
	More  bool
}

// ListReadable is what one reader may read, newest first, with a prefix and a set of meta pairs as
// optional filters over it.
//
// A prefix asked for is everything that starts with it, because that is what a prefix is. Nothing
// splits it on anything: `document/<id>/revenue/` finds the rows written under exactly that string,
// and a reader that wants one of them by name asks for the whole key instead. The meta pairs are how
// a reader narrows further inside one prefix.
//
// Paging is by `before` — the creation time of the last row the reader has — and not by an offset. The
// list is newest first and rows keep arriving at its head, so an offset would count past rows that
// were not there when the count started and show somebody the same result twice. A time cursor
// names a place in a list that only grows at one end.
//
// The reader is part of the question, not a filter applied afterwards: an object in a space is read
// by the space, and one in somebody's personal space is theirs alone. What a prefix names is a subset
// of that — a page narrowing the listing to its own rows is choosing, not asking for more — so the
// two are not the same kind of condition and neither can widen the other.
func (r *Repo) ListReadable(ctx context.Context, prefix string, meta map[string]string,
	readerID string, before time.Time, limit int) (Page, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	// Containment, so every pair asked for has to be there and nothing else has to be: a page that
	// names one part out of three still finds the row.
	wanted, err := json.Marshal(meta)
	if err != nil {
		return Page{}, fmt.Errorf("encode meta filter: %w", err)
	}
	if meta == nil {
		wanted = []byte("{}")
	}
	// Absent rather than empty: an empty prefix matches no row, and "no prefix filter" is not a
	// filter that finds nothing. The wildcards a caller may have written are escaped, because a
	// prefix is whatever they wrote — `report_2026` finds that string and not every string shaped
	// like it.
	var named, pattern, cursor any
	if prefix != "" {
		named, pattern = prefix, escapeLike(prefix)+"%"
	}
	if !before.IsZero() {
		cursor = before
	}
	// One more than asked for, so "there is more" is answered by the same query rather than by the
	// next one coming back empty.
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+objectColumns+` FROM objects a
		 WHERE ($1::text IS NULL OR a.prefix LIKE $2 ESCAPE '\')
		   AND ($3::jsonb = '{}'::jsonb OR a.meta @> $3::jsonb)
		   AND ($4::timestamptz IS NULL OR a.created_at < $4)
		   AND (a.owner_id = $5
		        OR a.group_id IN (SELECT m.group_id FROM group_members m WHERE m.user_id = $5))
		 ORDER BY a.created_at DESC, a.id
		 LIMIT $6`,
		named, pattern, wanted, cursor, readerID, limit+1)
	if err != nil {
		return Page{}, fmt.Errorf("list objects: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Object, 0, limit)
	for rows.Next() {
		item, err := scanObject(rows)
		if err != nil {
			return Page{}, fmt.Errorf("scan object: %w", err)
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	more := len(items) > limit
	if more {
		items = items[:limit]
	}
	return Page{Items: items, More: more}, nil
}

func (r *Repo) Delete(ctx context.Context, id string) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM objects WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete object: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}

// escapeLike makes a string mean itself inside LIKE. A prefix is written by a caller and stores
// verbatim, so a `%` in one is a character they asked for, not a wildcard they did not.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// MarkOrphans records the rows whose call is no longer in the transcript.
//
// The origin is the one coordinate this table can check, and it is checked by asking the table the
// kind names. A kind with no statement here is a kind nothing is reclaimed from, deliberately: what
// somebody uploaded is theirs until they say otherwise, not until a job decides its coordinate looks
// unfamiliar.
//
// The moment is recorded here rather than by a trigger, because there is no foreign key to fire one:
// the reference is a coordinate column so that any kind of producer fits in it. A prefix is not a
// coordinate of this kind — it says where a row sits, not what holds it — so a page being deleted is
// not a question this sweep can answer: rows under one are taken when their call goes, or when
// somebody deletes them.
func (r *Repo) MarkOrphans(ctx context.Context) (int64, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE objects a SET orphaned_at = now()
		WHERE a.orphaned_at IS NULL
		  AND a.origin LIKE 'tool_call:%'
		  AND NOT EXISTS (
		      SELECT 1 FROM tool_calls t WHERE t.id = split_part(a.origin, ':', 2)::uuid)`)
	if err != nil {
		return 0, fmt.Errorf("mark objects whose call is gone: %w", err)
	}
	marked, _ := result.RowsAffected()
	return marked, nil
}

// SweepOrphans removes what nothing points at any more.
//
// An object outlives what it came from — that is the point of putting one away — but only for as
// long as somebody might still want it. The row records when it lost that origin, and a loss that has
// stood for a while is a row a sweep can take: recent ones are left alone because a conversation
// being tidied up is not a reason to lose what was written out of it yesterday.
func (r *Repo) SweepOrphans(ctx context.Context, before time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `
		DELETE FROM objects WHERE orphaned_at IS NOT NULL AND orphaned_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("sweep objects: %w", err)
	}
	affected, _ := result.RowsAffected()
	return affected, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanObject(row scanner) (*domain.Object, error) {
	var item domain.Object
	var meta []byte
	if err := row.Scan(&item.ID, &item.OwnerID, &item.GroupID, &item.Kind,
		&item.ContentType, &item.Prefix, &meta, &item.Size, &item.CreatedAt); err != nil {
		return nil, err
	}
	if len(meta) > 0 {
		if err := json.Unmarshal(meta, &item.Meta); err != nil {
			return nil, fmt.Errorf("decode meta: %w", err)
		}
	}
	item.CreatedAt = item.CreatedAt.UTC()
	return &item, nil
}
