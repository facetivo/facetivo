package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/datasource"
	"github.com/facetivo/facetivo/server/internal/dialect"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// What one answer may hold when the question names no ceiling, and how deep a question may be
// written out of other questions. Both are here rather than in the store because they are about a
// question, not about a row.
const (
	askDefaultLimit = 1000
	askMaxLimit     = 20000
	askMaxDepth     = 4
)

// sourceDataset is what the query log calls a statement a dataset generated, as opposed to one a
// person typed. The two are told apart because "who asked this" is the first question about a number.
const sourceDataset = "dataset"

// askedQuestion is a question that has passed every check and been written as its source would read
// it, but has not been run.
//
// It exists so that what a run executed is exactly what was resolved: a condition bolted onto a
// statement somebody else wrote is a way to answer a different question than the one that was
// checked.
type askedQuestion struct {
	dataset *domain.Dataset
	source  *domain.DataSource
	written dialect.Dialect
	query   dialect.Asked
	// read is every dataset this question touched, at the version it read. The same text over
	// different definitions is not the same question, and this is how that is written down — the
	// answer cache lives as long as the shortest-lived definition it read can afford.
	//
	// It is also where the answer's bounds come from, because they are properties of the datasets
	// rather than of the question: a join against a table that may be a minute stale cannot make the
	// answer outlive the one that may not be stale at all.
	read *scopeSet
}

// statement renders the question as this source would read it, or says why it cannot.
func (q *askedQuestion) statement() (string, error) {
	written, err := dialect.Render(q.query, q.written)
	if err != nil {
		return "", httpx.NewError(422, "unsupported", err.Error())
	}
	return written, nil
}

// Ask answers one question about one dataset.
//
// Two checks come before any SQL. The capability says this person may ask datasets at all; the
// dataset's own grants say they may ask this one. Both are needed and neither implies the other: a
// dataset is a narrower door than the connection under it, not a replacement for that door.
//
// The question arrives as a tree rather than as text, so nothing is parsed and nothing is trusted:
// the analysis walks it, the dialect writes it, and a name the dataset does not declare is refused
// before any database is asked anything.
func (s *DatasetService) Ask(ctx context.Context, actor *domain.User,
	question domain.Question) (*domain.QueryResult, error) {
	asked, err := s.prepare(ctx, actor, question)
	if err != nil {
		return nil, err
	}
	statement, err := asked.statement()
	if err != nil {
		return nil, err
	}

	// The cache comes last, after every refusal: a question this person may not ask must not be
	// answered out of a cache that somebody else filled. What it saves is the round trip to the
	// source, which is the only expensive part of the rest.
	//
	// The key is the question and what it resolved against, not the question alone: a lifetime a
	// dataset may now set to a day has to be a lifetime of the *same* answer, and an answer computed
	// before somebody changed a measure answered a question that no longer exists.
	key := answerKey(&question)
	if cached, err := s.store.CachedAnswer(ctx, key); err == nil && cached != nil {
		s.refreshBehind(ctx, actor, key, cached, asked)
		return cached, nil
	}
	// One question asked by four people at once is one statement, and the database is what decides
	// which of them runs it: an advisory lock on the question's digest, held for as long as the
	// statement takes. An in-process map would only have serialised the readers of one replica.
	return s.answerLocked(ctx, key, timeoutOf(asked.dataset), func() (*domain.QueryResult, error) {
		answer, err := s.datasources.QueryAsDataset(ctx, actor, asked.source.Slug, statement,
			asked.dataset)
		if err != nil {
			// A question the source refused is not an answer: caching it would make one bad minute
			// last as long as the entry.
			return nil, err
		}
		answer.SQL = statement
		answer.Source = asked.source.Slug
		s.remember(ctx, key, answer, asked.read.answerTTLOf())
		return answer, nil
	})
}

// answerLocked runs one question's statement under the database's lock on it.
//
// The second look at the cache is the point of the lock: between the first look and this one
// somebody else — a reader in this process, or in another replica — may have computed exactly this
// answer, and running the statement again would be paying twice for it.
func (s *DatasetService) answerLocked(ctx context.Context, key string, wait time.Duration,
	run func() (*domain.QueryResult, error)) (*domain.QueryResult, error) {
	unlock, err := s.store.LockAnswer(ctx, key, wait)
	if err != nil {
		if errors.Is(err, store.ErrAnswerBusy) {
			return nil, httpx.NewError(http.StatusServiceUnavailable, "answer_busy",
				"another reader has been computing this answer for longer than this dataset's wall "+
					"clock; the next attempt will read what they wrote")
		}
		return nil, err
	}
	defer unlock()
	if cached, err := s.store.CachedAnswer(ctx, key); err == nil && cached != nil {
		return cached, nil
	}
	return run()
}

// refreshBehind starts one refresh when the answer on hand is older than the dataset said is
// acceptable, and returns without waiting for it.
//
// The reader is not made to pay for it: they hold an answer, and what the number decides is whether
// the *next* reader gets a newer one. The run is detached from the request — the response is about
// to be written, and a refresh that died with it would never finish — and bounded by the dataset's
// own wall clock, which is what that setting is for.
func (s *DatasetService) refreshBehind(ctx context.Context, actor *domain.User, key string,
	cached *domain.QueryResult, asked *askedQuestion) {
	if asked.read.refreshOf() <= 0 || cached.ComputedAt.IsZero() {
		return
	}
	if time.Since(cached.ComputedAt) < asked.read.refreshOf() {
		return
	}
	statement, err := asked.statement()
	if err != nil {
		return
	}
	background, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeoutOf(asked.dataset))
	go func() {
		defer cancel()
		// A refresh does not wait for the lock: if somebody — here or in another replica — is already
		// computing this question, the work is being done and this reader's attempt is simply not
		// needed. That is what makes a served answer a trigger rather than a queue.
		unlock, err := s.store.LockAnswer(background, key, 0)
		if err != nil {
			return
		}
		defer unlock()
		// Somebody may have refreshed it while this goroutine was starting.
		if current, err := s.store.CachedAnswer(background, key); err == nil && current != nil &&
			time.Since(current.ComputedAt) < asked.read.refreshOf() {
			return
		}
		answer, err := s.datasources.QueryAsDataset(background, actor, asked.source.Slug,
			statement, asked.dataset)
		if err != nil {
			return
		}
		answer.SQL = statement
		answer.Source = asked.source.Slug
		s.remember(background, key, answer, asked.read.answerTTLOf())
	}()
}

// prepare checks a question and works out what it means, without asking the source anything.
func (s *DatasetService) prepare(ctx context.Context, actor *domain.User,
	question domain.Question) (*askedQuestion, error) {
	if question.From.Dataset != "" && question.From.Query != nil {
		return nil, httpx.ValidationError(map[string]string{
			"from": "A source is a dataset or a question, not both: drop one of `dataset` and `query`.",
		})
	}
	// Every dataset the question names, not only the one at the top: a statement runs on one
	// connection, so a question that reaches two databases is a question that cannot be answered —
	// and finding that out here is cheaper than finding it out in the SQL.
	named := datasetsOf(&question)
	if len(named) == 0 {
		return nil, httpx.ValidationError(map[string]string{
			"from.dataset": "A question starts from a dataset. Name one here, or put the question it " +
				"starts from under `from.query`.",
		})
	}
	item, err := s.loadDataset(ctx, actor, named[0], "")
	if err != nil {
		return nil, err
	}
	for _, slug := range named[1:] {
		other, err := s.loadDataset(ctx, actor, slug, "")
		if err != nil {
			return nil, err
		}
		if other.DataSourceID != item.DataSourceID {
			return nil, httpx.ValidationError(map[string]string{
				"from.dataset": fmt.Sprintf(
					"dataset %q lives on another connection; a question reads one database, so join "+
						"it inside a dataset instead", other.Slug),
			})
		}
	}
	source, err := s.store.GetDataSource(ctx, item.DataSourceID)
	if err != nil {
		return nil, err
	}
	written, ok := dialect.For(datasource.Engine(source.Engine))
	if !ok {
		return nil, httpx.NewError(422, "dialect_unknown",
			fmt.Sprintf("this build cannot write %s", source.Engine))
	}
	scope := newScope()
	scope.datasource = item.DataSourceID
	// A question that starts from another one is resolved from that one; the dataset found above is
	// here only to say which connection the statement runs on.
	seed := item
	if question.From.Dataset == "" {
		seed = nil
	}
	asked, fields := s.resolveQuestion(ctx, actor, &question, seed, written, 1, nil, scope)
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	return &askedQuestion{
		dataset: item, source: source, written: written, query: asked,
		read: scope,
	}, nil
}

// Answers are reused for a minute by default. Long enough that a dashboard moving a filter is one
// query rather than ten, short enough that "refresh" means something. A dataset may say otherwise —
// a slow one wants a longer life, a row that must be this second wants none — and the strictest
// dataset a question read decides for the question.
const answerTTL = 60 * time.Second

// An answer too big to be worth keeping is also the answer that would hurt most to keep: rows are
// what makes the cache table grow, and a 20k-row export is not something a second reader wants
// served stale.
const answerCacheLimit = 256 * 1024

// answerKey is the question itself, digested. The tree names the dataset it reads, so this key is the
// whole identity of an answer — two readers asking the same thing get the same key, which is the
// point of caching at this layer rather than per page.
func answerKey(question *domain.Question) string {
	encoded, err := json.Marshal(question)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// scopeSet is every dataset one question read, at the version it read it. It is a set rather than a
// list because a question that joins a dataset twice read it once, and because ordering has to be the
// id's rather than the walk's: the same question resolved in a different order is the same question.
type scopeSet struct {
	// datasource is the connection this question runs on, taken from the dataset it starts at. Every
	// other dataset it reaches has to live on the same one: one statement runs on one connection,
	// and a table from another would either not be there or — worse — be a different table with the
	// same name, answering a question nobody asked.
	datasource string
	versions   map[string]int64
	// ttl is the strictest answer lifetime among the datasets this question read. A question that
	// joins a table allowed to be a minute stale to one that may not be stale at all may not be
	// stale: the shortest lifetime is the only one that keeps both promises, and it is also what
	// the reader of the shorter one was promised.
	ttl    time.Duration
	ttlSet bool
	// refresh is the same idea one step earlier: the shortest "this is old now" among the datasets
	// read, and zero when none of them said.
	refresh    time.Duration
	refreshSet bool
}

func newScope() *scopeSet {
	return &scopeSet{versions: map[string]int64{}}
}

// accepts reports whether this dataset lives on the connection the question is already reading, and
// names the field that put it somewhere else.
func (s *scopeSet) accepts(path string, item *domain.Dataset) map[string]string {
	if s == nil || item == nil {
		return nil
	}
	if s.datasource == "" {
		s.datasource = item.DataSourceID
		return nil
	}
	if item.DataSourceID == s.datasource {
		return nil
	}
	return map[string]string{path: fmt.Sprintf(
		"dataset %q lives on another connection; a question reads one database, so join it inside a dataset instead",
		item.Slug)}
}

func (s *scopeSet) add(item *domain.Dataset) {
	if s == nil || item == nil {
		return
	}
	if was, ok := s.versions[item.ID]; !ok || item.Version > was {
		s.versions[item.ID] = item.Version
	}
	if item.AnswerTTLSeconds != nil {
		seconds := time.Duration(*item.AnswerTTLSeconds) * time.Second
		if !s.ttlSet || seconds < s.ttl {
			s.ttl, s.ttlSet = seconds, true
		}
	}
	if item.RefreshSeconds != nil {
		seconds := time.Duration(*item.RefreshSeconds) * time.Second
		if !s.refreshSet || seconds < s.refresh {
			s.refresh, s.refreshSet = seconds, true
		}
	}
}

// refreshOf is how old this question's answer may be before it is worth recomputing, or zero when
// nobody said — a dataset that never refreshes is a dataset whose answers only change on expiry.
func (s *scopeSet) refreshOf() time.Duration {
	if s != nil && s.refreshSet {
		return s.refresh
	}
	return 0
}

// answerTTLOf is how long this question's answer may be reused: the strictest dataset it read, or
// the platform's default when none of them set one.
func (s *scopeSet) answerTTLOf() time.Duration {
	if s != nil && s.ttlSet {
		return s.ttl
	}
	return answerTTL
}

// remember writes the answer back, and says nothing when it cannot: a cache that fails is a cache
// that is not there, not a question that failed. A lifetime of zero is a dataset saying its answers
// are not to be reused, which is a decision rather than a missing setting.
func (s *DatasetService) remember(ctx context.Context, key string, answer *domain.QueryResult,
	ttl time.Duration) {
	if key == "" || answer == nil || ttl <= 0 {
		return
	}
	payload, err := json.Marshal(answer)
	if err != nil || len(payload) > answerCacheLimit {
		return
	}
	computedAt := answer.ComputedAt
	if computedAt.IsZero() {
		computedAt = time.Now().UTC()
	}
	// The write outlives the question: a client that hangs up should not stop the answer being
	// kept for the next reader asking the same thing.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = s.store.CacheAnswer(ctx, key, *answer, len(payload), computedAt, computedAt.Add(ttl))
}

// loadDataset reads one dataset a question names, and refuses the ones this person may not ask.
//
// Every dataset in a question goes through here, including the ones a join or a subquery reads: a
// question that reached a second dataset without the same check would be a way around the first.
// canManageDatasets is whether this actor looks after datasets as a whole. Such an actor may reach
// any dataset, including one somebody built in a conversation: managing them means managing all of
// them, and splitting that by where a row was made would be a second rule to keep in step.
func canManageDatasets(ctx context.Context, s *store.Store, actor *domain.User) bool {
	manages, err := holdsCapability(ctx, s, actor, domain.PermDatasetsUpdate)
	return err == nil && manages
}

func (s *DatasetService) loadDataset(ctx context.Context, actor *domain.User,
	slug, groupID string) (*domain.Dataset, error) {
	item, err := s.store.DatasetBySlug(ctx, slug)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, httpx.NewError(404, "dataset_not_found", fmt.Sprintf("no dataset named %q", slug))
		}
		return nil, err
	}
	if !item.Enabled {
		return nil, httpx.NewError(409, "dataset_disabled", fmt.Sprintf("dataset %q is turned off", item.Slug))
	}
	// A dataset built in a conversation is not a shared thing somebody was granted: it belongs to
	// whoever made it, or to the group it was made for. Reach is the whole of the rule — its maker
	// and that group's members, nobody else.
	if item.Origin == "workbench" && !canManageDatasets(ctx, s.store, actor) {
		mine := actor != nil && item.CreatedBy == actor.ID
		if !mine && item.GroupID != nil && actor != nil {
			member, err := s.store.IsGroupMember(ctx, *item.GroupID, actor.ID)
			if err != nil {
				return nil, err
			}
			mine = member
		}
		if !mine {
			return nil, httpx.NewError(403, "forbidden",
				fmt.Sprintf("you do not have access to dataset %q", item.Slug))
		}
		return item, nil
	}
	if item.Restricted {
		allowed, err := s.store.CanQueryDataset(ctx, item.ID, actor.ID, groupID)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, httpx.NewError(403, "forbidden",
				fmt.Sprintf("you do not have access to dataset %q", item.Slug))
		}
	}
	return item, nil
}

// name is one thing a question may refer to: a column of some dataset, a measure it declares, or a
// name another question's answer carries.
type name struct {
	sql string
	// column is set for a column of a dataset, and empty for a measure — a measure is an expression
	// somebody wrote, and its columns were checked when it was written.
	column *domain.DatasetColumn
	// aggregates is whether referring to this name already folds rows — a measure does, a column
	// does not.
	aggregates bool
	// returns is the classification of what it holds.
	returns string
	// qualified is whether the SQL names the side it comes from. It matters the moment a name is
	// read from an enclosing question: inside a subquery an unqualified name means the subquery's own
	// source, so only a qualified one still means what it says.
	qualified bool
}

// resolver is one question being resolved, with the names it can see. A nested question keeps a
// link to the one around it, which is what makes a correlated condition expressible: the inner
// question resolves its own names first and the outer question's after.
type resolver struct {
	service *DatasetService
	actor   *domain.User
	dialect dialect.Dialect
	fields  map[string]string
	depth   int

	// sources is what each source in scope is called, and the names it offers. The question's own
	// source is under `own`; a joined answer is under its `as`.
	sources map[string]map[string]name
	own     string
	outer   *resolver
	// scope is where every dataset this question read is recorded, shared with the questions nested
	// inside it so that the outer question knows everything the answer depended on.
	scope *scopeSet

	// refs are the columns one expression touched, and whether an aggregate was above them. It is
	// reset per expression, because what a column is allowed to be depends on the expression it is
	// in, not on the question as a whole.
	refs []reference
}

// reference is one column an expression used, and how it was folded — if it was.
type reference struct {
	column domain.DatasetColumn
	fold   fold
}

// fold is what, if anything, an aggregate above a column is doing to it. The two are not the same
// question: `sum(x)` needs a quantity and `count(x)` needs only a name, which is why counting a
// label is ordinary and adding one up is refused.
type fold int

const (
	notFolded fold = iota
	// counted is under `count` or `count_distinct`: the column is being looked at, not measured.
	counted
	// measured is under `sum`, `avg` or a percentile: the column is being treated as a quantity.
	measured
)

func (s *DatasetService) resolveQuestion(ctx context.Context, actor *domain.User, question *domain.Question,
	item *domain.Dataset, written dialect.Dialect, depth int,
	outer *resolver, scope *scopeSet) (dialect.Asked, map[string]string) {
	fields := map[string]string{}
	if depth > askMaxDepth {
		return dialect.Asked{}, map[string]string{"": "this question is written out of too many others"}
	}
	// A question may start from another question rather than from a dataset: what that one selects
	// stands where a table would, and the name it is read under is the one this question gave it.
	var nested *dialect.Asked
	if item == nil {
		if question.From.Query != nil {
			inner, innerFields := s.resolveQuestion(ctx, actor, question.From.Query, nil,
				written, depth+1, nil, scope)
			if len(innerFields) > 0 {
				return dialect.Asked{}, atSource(innerFields)
			}
			nested = &inner
		} else {
			loaded, err := s.reach(ctx, actor, question.From.Dataset)
			if err != nil {
				return dialect.Asked{}, map[string]string{"from": err.Error()}
			}
			if mismatch := scope.accepts("from.dataset", loaded); mismatch != nil {
				return dialect.Asked{}, mismatch
			}
			item = loaded
		}
	}
	// Every dataset a question reads is part of what it means, so each one is recorded as it is
	// loaded — the root here, the rest as a join or a subquery reaches for them.
	if item != nil {
		scope.add(item)
	}

	// The question's own source is named only if the question named it. One source needs no name —
	// a bare column is unambiguous — but two do, and then the platform will not invent one: a name
	// nobody wrote is a name nobody can refer to.
	own := strings.TrimSpace(question.From.As)
	if own != "" && !dialect.PlainName(own) {
		return dialect.Asked{}, map[string]string{"from.as": fmt.Sprintf("%q is not a name", own)}
	}
	if len(question.Joins) > 0 && own == "" {
		return dialect.Asked{}, map[string]string{
			"from.as": "a question with a join has to name its own source too, or `id` names a column of both",
		}
	}
	// A name goes into the statement quoted: a dataset may hold a column called `groups`, and a
	// column that cannot be written is a dataset that cannot be asked. A computed column is written
	// as its expression, which is somebody's own SQL and not something this layer may edit.
	write := func(column domain.DatasetColumn) string {
		if column.Expression != "" {
			return column.Expression
		}
		if own == "" {
			return written.Quote(column.Name)
		}
		return written.Quote(own) + "." + written.Quote(column.Name)
	}
	r := &resolver{
		service: s, actor: actor, dialect: written, fields: fields, depth: depth,
		sources: map[string]map[string]name{own: {}},
		own:     own,
		outer:   outer,
		scope:   scope,
	}
	if nested != nil {
		// What a question started from offers is exactly what it selected: the dataset underneath is
		// out of reach from here, the same way the other side of a join is.
		for _, one := range nested.Select {
			sql := written.Quote(one.Alias)
			if own != "" {
				sql = written.Quote(own) + "." + written.Quote(one.Alias)
			}
			r.sources[own][one.Alias] = name{sql: sql, returns: one.Returns, qualified: own != ""}
		}
	} else {
		for _, one := range item.Columns {
			column := one
			r.sources[own][column.Name] = name{
				sql:    write(column),
				column: &column,
				// A computed column is written as its own expression, so it is never qualified — which
				// is why it cannot be read from an enclosing question.
				qualified: own != "" && column.Expression == "",
				returns:   column.DataType,
			}
		}
		for _, one := range item.Measures {
			// A measure is an expression somebody wrote against this dataset's own columns, so it is
			// trusted as written; what it is *for* — a number, not a label — is what it declares here.
			r.sources[own][one.Name] = name{
				sql:        one.Expression,
				aggregates: true,
				returns:    datasource.TypeNumber,
			}
		}
	}

	// A limit is a window onto an answer, and only the question that somebody asked has one. A joined
	// answer and a subquery are read whole: truncating one would drop rows the outer question then
	// reports as if they had never been there.
	if depth > 1 && (question.Limit > 0 || question.Offset > 0) {
		return dialect.Asked{}, map[string]string{
			"limit": "a nested question is read whole; a limit or an offset belongs to the question that asks",
		}
	}
	asked := dialect.Asked{FromAlias: own}
	if nested != nil {
		sql, err := dialect.Render(*nested, written)
		if err != nil {
			fields["from.query"] = err.Error()
			return asked, fields
		}
		asked.From = dialect.Base{SQL: sql}
	} else {
		asked.From = baseOf(item)
	}
	if depth == 1 {
		asked.Limit = clampLimit(question.Limit)
		asked.Offset = clampOffset(question.Offset)
	}
	if message := r.resolveJoins(ctx, question, &asked); message != "" {
		fields["joins"] = message
		return asked, fields
	}
	if message := r.resolveSelect(question, &asked); message != "" {
		fields["select"] = message
	}
	if len(fields) > 0 {
		return asked, fields
	}
	r.resolveWhereHaving(question, &asked)
	r.resolveOrder(question, &asked)
	return asked, fields
}

// resolveJoins reads each joined question and folds its answer's names into this one. Only what the
// other side is *grouped by* becomes nameable: those are the columns a condition can be written
// against without asking which row of a group it came from.
func (r *resolver) resolveJoins(ctx context.Context, question *domain.Question,
	asked *dialect.Asked) string {
	if len(question.Joins) == 0 {
		return ""
	}
	if len(question.Joins) > 1 {
		// One relation is all a plan carries. A second would need a second plan, and pretending
		// otherwise would silently drop it.
		return "a question may join one answer; write the rest into a dataset"
	}
	join := question.Joins[0]
	alias := strings.TrimSpace(join.As)
	if alias == "" {
		// The name is not decoration: `on a.id = c.id` says which side each column is from, and the
		// platform cannot invent one a question would have had to guess.
		return "a join needs an `as` — the name an expression uses to say which side it means"
	}
	if !dialect.PlainName(alias) {
		return fmt.Sprintf("%q is not a name", alias)
	}
	if alias == r.own {
		return fmt.Sprintf("%q is already this question's own source", alias)
	}
	if _, taken := r.sources[alias]; taken {
		return fmt.Sprintf("%q already names a source of this question", alias)
	}
	if join.Kind != "" && join.Kind != domain.JoinLeft && join.Kind != domain.JoinInner {
		// Writing an unknown kind as a left join would answer a different question without saying so.
		return fmt.Sprintf("%q is not a kind of join; it is `left` or `inner`", join.Kind)
	}
	if join.Source.Query == nil {
		return "a join reads a question, not a bare dataset: write what it selects"
	}
	// Resolved on its own: the other side may not read this question's columns, or the join would be
	// deciding what it is joined to.
	right, fields := r.service.resolveQuestion(ctx, r.actor, join.Source.Query, nil, r.dialect,
		r.depth+1, nil, r.scope)
	for path, message := range fields {
		at := "source"
		if path != "" {
			at += "." + path
		}
		return fmt.Sprintf("%s: %s", at, message)
	}
	// An answer has to be an answer, not a row set: grouping is what keeps it to one row per value
	// it names, which is the most a join can be promised without knowing the key is unique. It does
	// not make the join key unique — only whoever wrote `on` knows that — so this stops the common
	// accident rather than every fan-out.
	if len(right.Group) == 0 {
		return "a joined answer has to be grouped, so that it holds one row for each value it is matched on"
	}
	table := make(map[string]name, len(right.Select))
	for _, one := range right.Select {
		table[one.Alias] = name{
			sql:       r.dialect.Quote(alias) + "." + r.dialect.Quote(one.Alias),
			returns:   one.Returns,
			qualified: true,
		}
	}
	r.sources[alias] = table

	r.refs = nil
	condition, ok := r.expr(join.On, "joins[0].on", notFolded)
	if !ok {
		return "joins[0].on: the condition could not be written"
	}
	// The condition narrows rows like a where, and is held to the same flag: joining on a column the
	// dataset does not allow a condition on would compare it without ever naming it in a filter.
	if message := r.checkRefs(r.refs, false, inCondition, "joins[0].on"); message != "" {
		r.fields["joins[0].on"] = message
		return "joins[0].on: the condition could not be written"
	}
	asked.Join = &dialect.Join{Right: &right, Alias: alias, Kind: join.Kind, On: condition}
	return ""
}

// resolveSelect writes the select list and checks that grouping agrees with it: a selection that
// aggregates is a number, one that does not has to be something the rows are grouped by.
func (r *resolver) resolveSelect(question *domain.Question, asked *dialect.Asked) string {
	if len(question.Select) == 0 {
		return "a question that selects nothing has no answer in it"
	}
	// Two selections under one key is legal SQL and an answer nobody can read: the key is how a
	// group position, an order and a drawing all point at one of them.
	taken := make(map[string]bool, len(question.Select))
	for at, one := range question.Select {
		path := fmt.Sprintf("select[%d]", at)
		key := selectionKey(one)
		if key == "" {
			r.fields[path+".key"] = "Say what the answer carries this under: this expression has no " +
				"name of its own."
			return ""
		}
		if !dialect.PlainName(key) {
			r.fields[path+".key"] = fmt.Sprintf("%q is not a name an answer can carry", key)
			return ""
		}
		if taken[key] {
			r.fields[path+".key"] = fmt.Sprintf("%q names more than one selection", key)
			return ""
		}
		taken[key] = true

		r.refs = nil
		expression, ok := r.expr(one.Expr, path, notFolded)
		if !ok {
			return ""
		}
		// Whether this selection is a number is a fact about the tree, not about whether it touched
		// any column: `sum(amount)` is a number and touches one, `count(*)` is a number and touches
		// none.
		hasAggregate := r.aggregates(one.Expr, false)
		if message := r.checkRefs(r.refs, hasAggregate, inAnswer, path); message != "" {
			r.fields[path] = message
			return ""
		}
		asked.Select = append(asked.Select, dialect.Selection{
			Expression: expression,
			Alias:      key,
			Returns:    typeOf(one.Expr, r),
		})
	}
	// Grouping has to cover every selection that is not a number: SQL says so, and a question that
	// does not is one the database would refuse after the work was done.
	grouped := make(map[int]bool, len(question.Group))
	for _, position := range question.Group {
		if position < 1 || position > len(question.Select) {
			return fmt.Sprintf("group %d is not one of the selections", position)
		}
		if r.aggregates(question.Select[position-1].Expr, false) {
			return fmt.Sprintf("group %d is a measure; a group is made of values", position)
		}
		grouped[position] = true
		asked.Group = append(asked.Group, position)
	}
	// Only a question that adds something up has to say what a group is: with no number in it, every
	// row is its own answer and there is nothing to group.
	counting := false
	for _, one := range question.Select {
		if r.aggregates(one.Expr, false) {
			counting = true
			break
		}
	}
	if !counting {
		return ""
	}
	for at, one := range question.Select {
		if r.aggregates(one.Expr, false) || grouped[at+1] {
			continue
		}
		return fmt.Sprintf("select[%d] is a value that is not grouped by; add it to group", at)
	}
	return ""
}

// clause is where a column is being read, which decides which of its flags applies. The flags answer
// different questions — "may a condition name it", "may its value be an answer", "may a measure add
// it up" — and a clause that asked the wrong one would either publish a column the dataset does not
// expose or refuse one it does.
type clause int

const (
	// inAnswer is a value in the result: it has to be a dimension.
	inAnswer clause = iota
	// inCondition narrows rows: it has to be filterable, and need not be showable — an amount is
	// the ordinary case of a column you may compare and may not print.
	inCondition
)

// checkRefs is the semantic layer's whole reason for existing: what an expression may touch depends
// on the role it plays. A column under an aggregate is being counted, so it has to be aggregatable;
// a column in a value is being shown, so it has to be a dimension; a column in a condition is being
// compared, so it has to be filterable.
func (r *resolver) checkRefs(refs []reference, aggregated bool, at clause, path string) string {
	for _, one := range refs {
		if one.fold == measured {
			if !one.column.Aggregatable {
				return fmt.Sprintf("%q may not be aggregated; the dataset declares no measure for it",
					one.column.Name)
			}
			continue
		}
		if one.fold == counted {
			// Counting looks at whether there is a value, not at how big it is: a label may be
			// counted, and an id is counted more often than anything else.
			continue
		}
		if aggregated {
			// It is inside a measure's expression, so it is being counted rather than shown.
			continue
		}
		if at == inCondition {
			if !one.column.Filterable {
				return fmt.Sprintf("%q may not be compared; the dataset does not allow a condition on it",
					one.column.Name)
			}
			continue
		}
		if !one.column.Dimension {
			return fmt.Sprintf("%q may not appear in a result; it is not a dimension", one.column.Name)
		}
	}
	return ""
}

// expr writes one expression, and answers false when it could not. Every path into it appends to
// r.refs, which is what the checks afterwards read.
func (r *resolver) expr(e domain.Expr, path string, at fold) (string, bool) {
	switch e.Kind {
	case domain.ExprColumn:
		return r.column(e, path, at)
	case domain.ExprLiteral:
		if !datasource.KnownType(e.Type) {
			r.fields[path] = fmt.Sprintf("%q is not a kind of value", e.Type)
			return "", false
		}
		written, ok := r.dialect.Literal(e.Type, e.Value)
		if !ok {
			r.fields[path] = fmt.Sprintf("%q is not a %s", e.Value, e.Type)
		}
		return written, ok
	case domain.ExprCall:
		return r.call(e, path, at)
	case domain.ExprBinary:
		return r.binary(e, path, at)
	case domain.ExprUnary:
		return r.unary(e, path, at)
	case domain.ExprCase:
		return r.caseOf(e, path, at)
	case domain.ExprList:
		// A list is the right side of `in`, and the operator writes the brackets: a list is not a
		// value, so it never stands anywhere that would need them of its own.
		parts := make([]string, 0, len(e.Args))
		for index, one := range e.Args {
			written, ok := r.expr(one, fmt.Sprintf("%s.args[%d]", path, index), at)
			if !ok {
				return "", false
			}
			parts = append(parts, written)
		}
		return strings.Join(parts, ", "), true
	case domain.ExprExists:
		if e.Query == nil {
			r.fields[path] = "an existence test needs a question"
			return "", false
		}
		inner, fields := r.service.resolveQuestion(context.Background(), r.actor, e.Query, nil,
			r.dialect, r.depth+1, r, r.scope)
		for innerPath, message := range fields {
			at := path + ".query"
			if innerPath != "" {
				at += "." + innerPath
			}
			r.fields[at] = message
			return "", false
		}
		written, err := dialect.Render(inner, r.dialect)
		if err != nil {
			r.fields[path] = err.Error()
			return "", false
		}
		return "EXISTS (" + written + ")", true
	}
	r.fields[path] = fmt.Sprintf("%q is not a kind of expression this build knows", e.Kind)
	return "", false
}

func (r *resolver) column(e domain.Expr, path string, at fold) (string, bool) {
	found, scope, ok := r.lookup(e.From, e.Name)
	if !ok {
		if e.From != "" && !r.declares(e.From) {
			// The name is not on the column, it is on the source: saying "no column named" here sends
			// whoever reads it looking through the wrong list.
			r.fields[path] = fmt.Sprintf("%q is not a source of this question", e.From)
			return "", false
		}
		r.fields[path] = fmt.Sprintf("no column or measure named %q", e.Name)
		return "", false
	}
	if scope != r && !found.qualified {
		// Inside a subquery an unqualified name is the subquery's own, so a name read from the
		// question around this one only still means what it says when it carries its source. A
		// computed column and a measure do not: they are written as the expression somebody wrote,
		// and there is no name to put in front of one.
		r.fields[path] = fmt.Sprintf(
			"%q belongs to the question around this one, which would have to name its source for that reference to mean it",
			e.Name)
		return "", false
	}
	if e.Grain == "" {
		if found.column != nil {
			r.refs = append(r.refs, reference{column: *found.column, fold: at})
		} else if found.aggregates && at != notFolded {
			// A measure is already aggregating; asking it to aggregate again is a question with
			// nothing left to add.
			r.fields[path] = fmt.Sprintf("%q is already a measure, so it may not sit inside another aggregate", e.Name)
			return "", false
		}
		return found.sql, true
	}
	if found.column == nil {
		r.fields[path] = fmt.Sprintf("%q is not a column of this dataset, so nothing is known about how it holds a moment", e.Name)
		return "", false
	}
	if !found.column.Temporal {
		r.fields[path] = fmt.Sprintf("%q is not a time, so it has no grain", e.Name)
		return "", false
	}
	if !domain.IsGrain(e.Grain) || !grainFits(*found.column, e.Grain) {
		r.fields[path] = fmt.Sprintf("%q is a %s: it is read by %s, not by the %s",
			e.Name, found.column.DataType, strings.Join(grainsFor(*found.column), ", "), e.Grain)
		return "", false
	}
	rounded, ok := r.dialect.Round(found.sql, momentOf(*found.column), e.Grain)
	if !ok {
		r.fields[path] = fmt.Sprintf("this database cannot read %q by the %s", e.Name, e.Grain)
		return "", false
	}
	r.refs = append(r.refs, reference{column: *found.column, fold: at})
	return rounded, true
}

// lookup resolves a name in one source, here first and in the question around this one after — which
// is what makes a correlated condition work: the inner question asks about a column only the outer
// one has. A name with no source is this question's own.
//
// It answers which question the name came from as well, because a name from the one around this one
// is written the way *that* question writes it, and the caller has to know whether that is something
// a subquery can still mean.
func (r *resolver) lookup(from, wanted string) (name, *resolver, bool) {
	for scope := r; scope != nil; scope = scope.outer {
		alias := from
		if alias == "" {
			alias = scope.own
		}
		if table, ok := scope.sources[alias]; ok {
			if found, ok := table[wanted]; ok {
				return found, scope, true
			}
		}
		if from != "" {
			// A named source belongs to exactly one scope: the one that declared it.
			continue
		}
	}
	return name{}, nil, false
}

// declares is whether any scope in reach calls a source this name, which is a different answer from
// "that source has no such column".
func (r *resolver) declares(alias string) bool {
	for scope := r; scope != nil; scope = scope.outer {
		if _, ok := scope.sources[alias]; ok {
			return true
		}
	}
	return false
}

// call writes a function. An aggregate inside an aggregate is refused here: SQL has no such thing,
// and the database would say so only after the work was done — `sum(count(*))` is not a number twice
// over, it is a question with no rows to ask it about.
func (r *resolver) call(e domain.Expr, path string, at fold) (string, bool) {
	declared, ok := dialect.Lookup(e.Fn)
	if !ok {
		r.fields[path] = fmt.Sprintf("%q is not a function this build knows", e.Fn)
		return "", false
	}
	if declared.Aggregates && at != notFolded {
		r.fields[path] = fmt.Sprintf("%q folds rows, and it may not sit inside another aggregate", e.Fn)
		return "", false
	}
	if declared.Arity >= 0 && len(e.Args) != declared.Arity {
		r.fields[path] = fmt.Sprintf("%q takes %d arguments, not %d", e.Fn, declared.Arity, len(e.Args))
		return "", false
	}
	inside := at
	if declared.Aggregates {
		inside = measured
		if declared.Counts {
			inside = counted
		}
	}
	args := make([]string, 0, len(e.Args))
	types := make([]string, 0, len(e.Args))
	for index, one := range e.Args {
		written, ok := r.expr(one, fmt.Sprintf("%s.args[%d]", path, index), inside)
		if !ok {
			return "", false
		}
		args = append(args, written)
		types = append(types, typeOf(one, r))
	}
	written, ok := r.dialect.Call(e.Fn, args, types)
	if !ok {
		r.fields[path] = fmt.Sprintf("this database cannot write %s", e.Fn)
		return "", false
	}
	return written, true
}
func (r *resolver) binary(e domain.Expr, path string, at fold) (string, bool) {
	if !knownOp(e.Op) {
		r.fields[path] = fmt.Sprintf("%q is not an operator this build knows", e.Op)
		return "", false
	}
	if oneSided(e.Op) {
		r.fields[path] = fmt.Sprintf("%q takes one side", e.Op)
		return "", false
	}
	if len(e.Args) != 2 {
		r.fields[path] = fmt.Sprintf("%q takes two sides", e.Op)
		return "", false
	}
	left, ok := r.expr(e.Args[0], path+".args[0]", at)
	if !ok {
		return "", false
	}
	right, ok := r.expr(e.Args[1], path+".args[1]", at)
	if !ok {
		return "", false
	}
	if operatorSymbols[e.Op] != "" {
		written := left + " " + operatorSymbols[e.Op] + " " + right
		if e.Op == domain.OpAnd || e.Op == domain.OpOr {
			// `a OR b AND c` is two conditions depending on who is reading, and the tree means one of
			// them. Brackets are how a tree says which, and they cost nothing.
			return "(" + written + ")", true
		}
		return written, true
	}
	written, ok := r.dialect.Compare(left, e.Op, right)
	if !ok {
		r.fields[path] = fmt.Sprintf("this database cannot write %q", e.Op)
	}
	return written, ok
}

// unary writes the operators that take one side: negation, and the two tests for nothing being there.
// The tests go through the dialect like any comparison, because `IS NULL` and `ISNULL()` are one
// meaning and two spellings.
func (r *resolver) unary(e domain.Expr, path string, at fold) (string, bool) {
	if !oneSided(e.Op) {
		r.fields[path] = fmt.Sprintf("%q is not an operator that takes one side", e.Op)
		return "", false
	}
	if len(e.Args) != 1 {
		r.fields[path] = fmt.Sprintf("%q takes one side", e.Op)
		return "", false
	}
	inner, ok := r.expr(e.Args[0], path+".args[0]", at)
	if !ok {
		return "", false
	}
	if e.Op == domain.OpNot {
		return "NOT (" + inner + ")", true
	}
	written, ok := r.dialect.Compare(inner, e.Op, "")
	if !ok {
		r.fields[path] = fmt.Sprintf("this database cannot write %q", e.Op)
	}
	return written, ok
}

// oneSided is whether an operator takes one expression rather than two. It is the axis the resolver
// branches on, so an operator cannot be offered by `Ops` and be unwritable.
func oneSided(op string) bool {
	return op == domain.OpNot || op == domain.OpIsNull || op == domain.OpIsNotNull
}

func (r *resolver) caseOf(e domain.Expr, path string, at fold) (string, bool) {
	if len(e.Whens) == 0 {
		r.fields[path] = "a case needs at least one when"
		return "", false
	}
	written := "CASE"
	for index, one := range e.Whens {
		cond, ok := r.expr(one.Cond, fmt.Sprintf("%s.whens[%d].cond", path, index), at)
		if !ok {
			return "", false
		}
		then, ok := r.expr(one.Then, fmt.Sprintf("%s.whens[%d].then", path, index), at)
		if !ok {
			return "", false
		}
		written += " WHEN " + cond + " THEN " + then
	}
	if e.Else != nil {
		otherwise, ok := r.expr(*e.Else, path+".else", at)
		if !ok {
			return "", false
		}
		written += " ELSE " + otherwise
	}
	return written + " END", true
}

// aggregates is whether an expression folds rows. It reads the same function table the renderer
// reads, so a question cannot be a measure to one and a value to the other.
func (r *resolver) aggregates(e domain.Expr, inside bool) bool {
	switch e.Kind {
	case domain.ExprCall:
		declared, ok := dialect.Lookup(e.Fn)
		if ok && declared.Aggregates {
			return true
		}
		for _, one := range e.Args {
			if r.aggregates(one, inside) {
				return true
			}
		}
		return false
	case domain.ExprColumn:
		if found, _, ok := r.lookup(e.From, e.Name); ok {
			return found.aggregates
		}
		return false
	case domain.ExprExists:
		// An existence test is a condition, not a number — whatever it does inside.
		return false
	}
	for _, one := range e.Args {
		if r.aggregates(one, inside) {
			return true
		}
	}
	for _, one := range e.Whens {
		if r.aggregates(one.Cond, inside) || r.aggregates(one.Then, inside) {
			return true
		}
	}
	if e.Else != nil {
		return r.aggregates(*e.Else, inside)
	}
	return false
}

// resolveWhereHaving writes the two clauses that narrow. Where may not aggregate — what has not been
// aggregated cannot be compared as if it had — and Having is where an aggregate belongs.
func (r *resolver) resolveWhereHaving(question *domain.Question, asked *dialect.Asked) {
	for at, one := range question.Where {
		path := fmt.Sprintf("where[%d]", at)
		r.refs = nil
		if r.aggregates(one, false) {
			r.fields[path] = "where runs before anything is aggregated, so it cannot hold a measure"
			continue
		}
		written, ok := r.expr(one, path, notFolded)
		if !ok {
			continue
		}
		if message := r.checkRefs(r.refs, false, inCondition, path); message != "" {
			r.fields[path] = message
			continue
		}
		asked.Where = append(asked.Where, written)
	}
	for at, one := range question.Having {
		path := fmt.Sprintf("having[%d]", at)
		r.refs = nil
		written, ok := r.expr(one, path, notFolded)
		if !ok {
			continue
		}
		// Having narrows groups, so a column here is being read like one: it has to be a dimension.
		// Without this, `having secret = 'x'` would compare a column the dataset said nothing may be
		// done with — one guess at a time, which is still a way to read it.
		if message := r.checkRefs(r.refs, false, inAnswer, path); message != "" {
			r.fields[path] = message
			continue
		}
		asked.Having = append(asked.Having, written)
	}
}

func (r *resolver) resolveOrder(question *domain.Question, asked *dialect.Asked) {
	for at, one := range question.Order {
		path := fmt.Sprintf("order[%d]", at)
		r.refs = nil
		// An order names what the answer carries as often as it recomputes it: `order by month` means
		// the `month` that was selected. SQL reads an output name before an input one, and so does
		// this — which also keeps the statement short when the selection was an expression.
		if one.Expr.Kind == domain.ExprColumn && one.Expr.Grain == "" && one.Expr.From == "" {
			if selected := selectionNamed(question.Select, one.Expr.Name); selected {
				asked.Order = append(asked.Order, dialect.Sort{
					Expression: r.dialect.Quote(one.Expr.Name), Desc: one.Desc,
				})
				continue
			}
		}
		written, ok := r.expr(one.Expr, path, notFolded)
		if !ok {
			continue
		}
		// Sorting by a column is reading it — a secret column's order is a secret column's contents
		// in a different order, so an order gets the same flags an answer does.
		if message := r.checkRefs(r.refs, r.aggregates(one.Expr, false), inAnswer, path); message != "" {
			r.fields[path] = message
			continue
		}
		asked.Order = append(asked.Order, dialect.Sort{Expression: written, Desc: one.Desc})
	}
}

// selectionKey is the name one selection is carried under. Three answers, in order of how much the
// question said: the key it wrote, the older spelling of that field, and — for a column of this
// dataset — the column's own name, which is already unique and already what the question wrote.
//
// Empty means the question said nothing and there was nothing to fall back on: `sum(amount)` has no
// name of its own, and a name the platform invented would be one nothing could refer back to.
func selectionKey(one domain.Select) string {
	if key := strings.TrimSpace(one.Key); key != "" {
		return key
	}
	if key := strings.TrimSpace(one.As); key != "" {
		return key
	}
	if one.Expr.Kind == domain.ExprColumn && one.Expr.From == "" {
		return strings.TrimSpace(one.Expr.Name)
	}
	return ""
}

// selectionNamed is whether an order refers to one of the selections. A name that is both a
// selection and a column is the selection, which is what an engine does too.
func selectionNamed(selects []domain.Select, wanted string) bool {
	for _, one := range selects {
		if selectionKey(one) == wanted {
			return true
		}
	}
	return false
}

// typeOf is what an expression answers with, as far as the function table can say. It is used for the
// arguments of a function, where the dialect has to know what it was handed.
func typeOf(e domain.Expr, r *resolver) string {
	switch e.Kind {
	case domain.ExprColumn:
		if found, _, ok := r.lookup(e.From, e.Name); ok {
			return found.returns
		}
		return datasource.TypeOther
	case domain.ExprLiteral:
		return e.Type
	case domain.ExprCall:
		if declared, ok := dialect.Lookup(e.Fn); ok {
			return declared.Returns
		}
		return datasource.TypeOther
	case domain.ExprExists:
		return datasource.TypeBoolean
	}
	return datasource.TypeOther
}

// operatorSymbols is the operators written as themselves. Comparison and membership go through the
// dialect instead, because `<>` and `!=` are one operator spelled two ways.
var operatorSymbols = map[string]string{
	domain.OpAdd: "+",
	domain.OpSub: "-",
	domain.OpMul: "*",
	domain.OpDiv: "/",
	domain.OpMod: "%",
	domain.OpAnd: "AND",
	domain.OpOr:  "OR",
}

// datasetsOf is every dataset a question names, in the order it names them: the one it starts at
// or, when it starts at another question, the ones that one names — and the same again for a join.
// A question that reads two connections cannot be answered, so they are all collected before
// anything is rendered.
func datasetsOf(question *domain.Question) []string {
	return collectDatasets(question, nil, 1)
}

func collectDatasets(question *domain.Question, out []string, depth int) []string {
	if question == nil || depth > askMaxDepth {
		return out
	}
	switch {
	case question.From.Dataset != "":
		out = append(out, question.From.Dataset)
	case question.From.Query != nil:
		out = collectDatasets(question.From.Query, out, depth+1)
	}
	for index := range question.Joins {
		out = collectDatasets(question.Joins[index].Source.Query, out, depth+1)
	}
	return out
}

// atSource puts a nested question's complaints under the path it was written at, so what a caller is
// told to fix is `from.query.select[0].key` and not a path that could be anywhere in the tree.
func atSource(fields map[string]string) map[string]string {
	at := make(map[string]string, len(fields))
	for path, message := range fields {
		if path == "" {
			at["from.query"] = message
			continue
		}
		at["from.query."+path] = message
	}
	return at
}

// baseOf is where the rows come from. A physical dataset names a table; a virtual one is read through
// as a subquery, which is what makes a statement a source like any other.
func baseOf(item *domain.Dataset) dialect.Base {
	if item.Statement != "" {
		return dialect.Base{SQL: item.Statement}
	}
	return dialect.Base{Schema: item.Schema, Table: item.Table}
}

// momentOf is how a column stores a moment, as the dialect needs to know it to read one.
func momentOf(column domain.DatasetColumn) dialect.Moment {
	at := dialect.Moment{DataType: column.DataType}
	var bag map[string]any
	if len(column.Format) > 0 {
		_ = json.Unmarshal(column.Format, &bag)
	}
	if layout, ok := bag["layout"].(string); ok {
		at.Layout = layout
	}
	if unit, ok := bag["unit"].(string); ok {
		at.EpochUnit = unit
	}
	return at
}

// grainsFor is the grains a column can be read by, which follows from how it stores a moment as well
// as from what it holds: a date has no hours, a time has no days, and a moment written out in text is
// a slice — a string can be cut to a day or a month, but a week is not a substring of anything.
func grainsFor(column domain.DatasetColumn) []string {
	if !column.Temporal {
		return nil
	}
	switch column.DataType {
	case datasource.TypeDate:
		return []string{domain.GrainDay, domain.GrainWeek, domain.GrainMonth,
			domain.GrainQuarter, domain.GrainYear}
	case datasource.TypeTime:
		return []string{domain.GrainSecond, domain.GrainMinute, domain.GrainHour}
	case datasource.TypeDateTime:
		return domain.Grains()
	case datasource.TypeText:
		return []string{domain.GrainDay, domain.GrainMonth, domain.GrainYear}
	case datasource.TypeNumber:
		return domain.Grains()
	}
	return nil
}

func grainFits(column domain.DatasetColumn, grain string) bool {
	for _, one := range grainsFor(column) {
		if one == grain {
			return true
		}
	}
	return false
}

func knownOp(op string) bool {
	for _, one := range domain.Ops() {
		if one == op {
			return true
		}
	}
	return false
}

// clampLimit and clampOffset bring a window into range: the platform's own when none was named, the
// maximum when more was asked for.
func clampLimit(asked int) int {
	switch {
	case asked <= 0:
		return askDefaultLimit
	case asked > askMaxLimit:
		return askMaxLimit
	}
	return asked
}

func clampOffset(asked int) int {
	if asked < 0 {
		return 0
	}
	return asked
}
