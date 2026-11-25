package data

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

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

const (
	askDefaultLimit = 1000
	askMaxLimit     = 20000
	// Sources nested this deep are refused. A `with` chain is nesting too — every step reads the
	// one before it — so the number has to hold a chain somebody would actually write, not only the
	// brackets they typed.
	askMaxDepth          = 12
	sourceDataset        = "dataset"
	answerTTL            = 60 * time.Second
	answerCacheLimit     = 256 * 1024
	queryCompilerVersion = "lineage-v4-fields"
)

type askedQuestion struct {
	dataset *domain.Dataset
	source  *domain.DataSource
	written dialect.Dialect
	query   dialect.Asked
	// question is what was asked, before it was written out. The answer is remembered against this and
	// not against the statement, because a window of time is written as the instant it means: the
	// statement of "the last seven days" is a different string every second, and the question is not.
	question domain.Question
	read     *scopeSet
	// local is true when nothing in the question reads a connection: every dataset in it keeps its
	// own rows, so this process answers — no server is opened and nothing is sent.
	local bool
}

// statement writes the question, wrapped in one more layer when conditions arrive.
//
// A condition is about what the picture shows, not about the rows it read: it names a column of the
// answer and is applied outside, so a grouped question, a nested one and a flat one all behave the
// same way. The layer is what makes `orders >= 100` mean the number on the chart rather than a count
// that was never selected.
func (q *askedQuestion) statement() (string, error) {
	written, err := dialect.Render(q.query, q.written)
	if err != nil {
		return "", httpx.NewError(422, "unsupported", err.Error())
	}
	return written, nil
}

func (s *DatasetService) askBound(ctx context.Context, actor *domain.User, question domain.Question,
	declared map[string]*domain.Dataset) (*domain.QueryResult, error) {
	// Authorize and bind before cache reads; caching never replaces permission checks.
	asked, err := s.prepareBound(ctx, actor, question, declared)
	if err != nil {
		return nil, err
	}
	// A local answer has no statement: rendering one only to throw it away would put a sentence in
	// the log that nothing ever ran.
	statement := ""
	if !asked.local {
		rendered, err := asked.statement()
		if err != nil {
			return nil, err
		}
		statement = rendered
	}
	key := asked.answerKey()
	if cached, err := s.repo.CachedAnswer(ctx, key); err == nil && cached != nil {
		s.refreshBehind(ctx, actor, key, cached, asked)
		return cached, nil
	}
	return s.answerLocked(ctx, key, timeoutOf(asked.dataset), func() (*domain.QueryResult, error) {
		answer, err := s.sources.queryChecked(ctx, actor, asked)
		if err != nil {
			return nil, err
		}
		answer.SQL, answer.Source = statement, asked.source.Slug
		s.remember(ctx, key, answer, asked.read.answerTTLOf())
		return answer, nil
	})
}

func (s *DatasetService) answerLocked(ctx context.Context, key string, wait time.Duration, run func() (*domain.QueryResult, error)) (*domain.QueryResult, error) {
	unlock, err := s.repo.LockAnswer(ctx, key, wait)
	if err != nil {
		if errors.Is(err, ErrAnswerBusy) {
			return nil, httpx.NewError(http.StatusServiceUnavailable, "answer_busy", "another reader has been computing this answer for longer than this dataset's wall clock; the next attempt will read what they wrote")
		}
		return nil, err
	}
	defer unlock()
	if cached, err := s.repo.CachedAnswer(ctx, key); err == nil && cached != nil {
		return cached, nil
	}
	return run()
}

func (s *DatasetService) refreshBehind(ctx context.Context, actor *domain.User, key string, cached *domain.QueryResult, asked *askedQuestion) {
	if asked.read.refreshOf() <= 0 || cached.ComputedAt.IsZero() || time.Since(cached.ComputedAt) < asked.read.refreshOf() {
		return
	}
	statement, err := asked.statement()
	if err != nil {
		return
	}
	background, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeoutOf(asked.dataset))
	go func() {
		defer cancel()
		unlock, err := s.repo.LockAnswer(background, key, 0)
		if err != nil {
			return
		}
		defer unlock()
		if current, err := s.repo.CachedAnswer(background, key); err == nil && current != nil && time.Since(current.ComputedAt) < asked.read.refreshOf() {
			return
		}
		answer, err := s.sources.queryChecked(background, actor, asked)
		if err != nil {
			return
		}
		answer.SQL, answer.Source = statement, asked.source.Slug
		s.remember(background, key, answer, asked.read.answerTTLOf())
	}()
}

func (s *DatasetService) prepareBound(ctx context.Context, actor *domain.User, question domain.Question,
	declared map[string]*domain.Dataset) (*askedQuestion, error) {
	if actor == nil {
		return nil, httpx.NewError(http.StatusForbidden, "forbidden", "A dataset query needs an authenticated user.")
	}
	named := datasetsOf(&question)
	if len(named) == 0 {
		return nil, httpx.ValidationError(map[string]string{"from.dataset": "a question starts from a dataset"})
	}
	scope := newScope()
	var item *domain.Dataset
	// Load each slug once and resolve against this request's authorized snapshot.
	for _, slug := range named {
		if _, ok := scope.bound[slug]; ok {
			continue
		}
		loaded := declared[slug]
		if declared != nil && loaded == nil {
			return nil, httpx.ValidationError(map[string]string{"from.dataset": "The SQL names a dataset outside its authorized binding."})
		}
		if loaded == nil {
			var err error
			loaded, err = s.loadDataset(ctx, actor, slug, "")
			if err != nil {
				return nil, err
			}
		}
		if mismatch := scope.accepts("from.dataset", loaded); len(mismatch) != 0 {
			return nil, httpx.ValidationError(mismatch)
		}
		if err := scope.add(loaded); err != nil {
			return nil, httpx.ValidationError(map[string]string{"from.dataset": err.Error()})
		}
		if item == nil {
			item = loaded
		}
	}
	// Which engine a question runs on is decided by the datasets that read one. A table dataset keeps
	// its rows here, so the connection may come from the joined side — and a question that names only
	// local tables has no engine at all, which is said rather than guessed.
	sourceID := item.DataSourceID
	if sourceID == "" {
		sourceID = scope.datasource
	}
	local := sourceID == ""
	var source *domain.DataSource
	var written dialect.Dialect
	if local {
		// Rows the platform keeps are answered in this process: the statement is a select over values
		// written into it, so there is no connection to open and nothing to send anywhere.
		source = &domain.DataSource{}
		written = dialect.Local()
	} else {
		loaded, err := s.repo.GetDataSource(ctx, sourceID)
		if err != nil {
			return nil, err
		}
		source = loaded
		var ok bool
		written, ok = dialect.For(datasource.Engine(source.Engine))
		if !ok {
			return nil, httpx.NewError(422, "dialect_unknown", fmt.Sprintf("this build cannot write %s", source.Engine))
		}
	}
	asked, fields := s.resolveQuestion(ctx, actor, &question, nil, written, 1, nil, scope)
	if len(fields) != 0 {
		return nil, httpx.ValidationError(fields)
	}
	return &askedQuestion{dataset: item, source: source, written: written, query: asked,
		question: question, read: scope, local: local}, nil
}

func digestAnswer(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// answerKey is what an answer is remembered by: the question, the declarations it was resolved
// against, and the compiler that wrote it. The statement is deliberately not part of it. A moving
// window is written as the moment it stands for, so the same panel a second later is the same
// question with a different statement — keyed by the statement it would never read its own answer.
// The conditions are part of the question: a narrowed answer and a whole one are two answers.
func (q *askedQuestion) answerKey() string {
	return digestAnswer(struct {
		Compiler      string
		Question      domain.Question
		Source        string
		SourceVersion int64
		Engine        string
		Versions      map[string]int64
	}{queryCompilerVersion, q.question, q.source.ID, q.source.Version, q.written.Name, q.read.versions})
}

type scopeSet struct {
	datasource string
	// withs is what this statement has named so far, and named is the body each name stands for:
	// a name read twice is one `with` entry, not two.
	withs []dialect.With
	// named is the statement each name stands for, written out: the same name written twice with one
	// body is one entry, and a name standing for a different body is given a name of its own.
	named      map[string]string
	versions   map[string]int64
	bound      map[string]*domain.Dataset
	ttl        time.Duration
	ttlSet     bool
	refresh    time.Duration
	refreshSet bool
}

func newScope() *scopeSet {
	return &scopeSet{versions: map[string]int64{}, bound: map[string]*domain.Dataset{}}
}

func (s *scopeSet) accepts(path string, item *domain.Dataset) map[string]string {
	if s == nil || item == nil {
		return nil
	}
	if item.DataSourceID == "" {
		// A table dataset keeps its rows here: it is a literal relation in whatever question names it,
		// not a second connection, so it neither sets nor constrains which connection is read.
		return nil
	}
	if s.datasource == "" {
		s.datasource = item.DataSourceID
		return nil
	}
	if s.datasource == item.DataSourceID {
		return nil
	}
	return map[string]string{path: fmt.Sprintf("dataset %q lives on another connection; a question reads one database, so join it inside a dataset instead", item.Slug)}
}

func datasetIdentity(item *domain.Dataset) string {
	if item.ID != "" {
		return item.ID
	}
	return "slug:" + item.Slug
}

func (s *scopeSet) add(item *domain.Dataset) error {
	if s == nil || item == nil {
		return nil
	}
	id := datasetIdentity(item)
	if was, ok := s.versions[id]; ok && was != item.Version {
		return fmt.Errorf("dataset %q changed version while binding (%d != %d)", item.Slug, was, item.Version)
	}
	if was, ok := s.bound[item.Slug]; item.Slug != "" && ok && (datasetIdentity(was) != id || was.Version != item.Version) {
		return fmt.Errorf("dataset %q changed identity or version while binding", item.Slug)
	}
	s.versions[id] = item.Version
	if item.Slug != "" {
		s.bound[item.Slug] = item
	}
	// A dataset that keeps its own rows issues no query, so it does not decide how long an answer is
	// kept or when it is refreshed: those are facts about the connection, and it has none.
	if item.AnswerTTLSeconds != nil && item.Kind != domain.DatasetTable {
		seconds := time.Duration(*item.AnswerTTLSeconds) * time.Second
		if !s.ttlSet || seconds < s.ttl {
			s.ttl, s.ttlSet = seconds, true
		}
	}
	if item.RefreshSeconds != nil && item.Kind != domain.DatasetTable {
		seconds := time.Duration(*item.RefreshSeconds) * time.Second
		if !s.refreshSet || seconds < s.refresh {
			s.refresh, s.refreshSet = seconds, true
		}
	}
	return nil
}

func (s *scopeSet) refreshOf() time.Duration {
	if s != nil && s.refreshSet {
		return s.refresh
	}
	return 0
}
func (s *scopeSet) answerTTLOf() time.Duration {
	if s != nil && s.ttlSet {
		return s.ttl
	}
	return answerTTL
}

func (s *DatasetService) remember(ctx context.Context, key string, answer *domain.QueryResult, ttl time.Duration) {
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
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = s.repo.CacheAnswer(ctx, key, *answer, len(payload), computedAt, computedAt.Add(ttl))
}

func (s *DatasetService) loadDataset(ctx context.Context, actor *domain.User, slug, groupID string) (*domain.Dataset, error) {
	return s.loadDatasetProjection(ctx, actor, slug, groupID, true)
}

func (s *DatasetService) loadDatasetMetadata(ctx context.Context, actor *domain.User, slug, groupID string) (*domain.Dataset, error) {
	return s.loadDatasetProjection(ctx, actor, slug, groupID, false)
}

func (s *DatasetService) loadDatasetProjection(ctx context.Context, actor *domain.User, slug, groupID string, content bool) (*domain.Dataset, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	var item *domain.Dataset
	var err error
	if content {
		item, err = s.repo.DatasetBySlug(ctx, slug)
	} else {
		item, err = s.repo.DatasetMetadataBySlug(ctx, slug)
	}
	if err != nil {
		if errors.Is(err, platformdb.ErrNotFound) {
			return nil, httpx.NewError(404, "dataset_not_found", fmt.Sprintf("no dataset named %q", slug))
		}
		return nil, err
	}
	if !item.Enabled {
		return nil, httpx.NewError(409, "dataset_disabled", fmt.Sprintf("dataset %q is turned off", item.Slug))
	}
	if item.Restricted {
		if actor == nil {
			return nil, httpx.NewError(403, "forbidden", "a dataset requires an actor")
		}
		// Whoever made it, and the space it was made in, are its people: a restricted dataset is
		// closed to strangers, not to its own — and a space open to everyone is everybody's.
		mine := actor.ID == item.CreatedBy
		if !mine && item.GroupID != nil {
			member, err := s.groups.CanSee(ctx, *item.GroupID, actor.ID)
			if err != nil {
				return nil, err
			}
			mine = member
		}
		if !mine {
			// The workspace the question was asked in, which requireQueryGroup already checked this
			// person may ask in; the grant is then a match against that workspace.
			allowed, err := s.repo.CanQueryDataset(ctx, item.ID, actor.ID, groupID)
			if err != nil {
				return nil, err
			}
			if !allowed {
				return nil, httpx.NewError(403, "forbidden", fmt.Sprintf("you do not have access to dataset %q", item.Slug))
			}
		}
	}
	return item, nil
}

func datasetsOf(question *domain.Question) []string { return collectDatasets(question, nil, 1) }
func collectDatasets(question *domain.Question, out []string, depth int) []string {
	if question == nil || depth > askMaxDepth {
		return out
	}
	if question.From.Dataset != "" {
		out = append(out, question.From.Dataset)
	}
	if question.From.Query != nil {
		out = collectDatasets(question.From.Query, out, depth+1)
	}
	for _, join := range question.Joins {
		if join.Source.Dataset != "" {
			out = append(out, join.Source.Dataset)
		}
		if join.Source.Query != nil {
			out = collectDatasets(join.Source.Query, out, depth+1)
		}
	}
	return out
}

// momentOf is how a column's moments are read: its type says whether the value is an instant or a
// reading, and the one thing left for a person to say is which clock a reading came from — an
// instant carries its own zone, so nothing is asked of it.
func momentOf(column domain.DatasetColumn) dialect.Moment {
	at := dialect.Moment{DataType: column.DataType}
	if column.DataType == datasource.TypeDateTime {
		at.Zone = column.TimeZone()
	}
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
func grainsFor(column domain.DatasetColumn) []string {
	if !column.Temporal {
		return nil
	}
	switch column.DataType {
	case datasource.TypeDate:
		return []string{domain.GrainDay, domain.GrainWeek, domain.GrainMonth, domain.GrainQuarter, domain.GrainYear}
	case datasource.TypeTime:
		return []string{domain.GrainSecond, domain.GrainMinute, domain.GrainHour}
	case datasource.TypeDateTime, datasource.TypeInstant, datasource.TypeNumber:
		return domain.Grains()
	case datasource.TypeText:
		return []string{domain.GrainDay, domain.GrainMonth, domain.GrainYear}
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
func oneSided(op string) bool {
	return op == domain.OpNot || op == domain.OpIsNull || op == domain.OpIsNotNull
}

func prefixedFields(prefix string, fields map[string]string) map[string]string {
	out := make(map[string]string, len(fields))
	for path, message := range fields {
		if path != "" {
			path = "." + path
		}
		out[prefix+path] = message
	}
	return out
}

func clampLimit(asked int) int {
	if asked <= 0 {
		return askDefaultLimit
	}
	if asked > askMaxLimit {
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

func selectionKey(one domain.Select) string {
	if key := strings.TrimSpace(one.Key); key != "" {
		return key
	}
	if key := strings.TrimSpace(one.As); key != "" {
		return key
	}
	return strings.TrimSpace(one.Expr.OutputName())
}

func baseOf(item *domain.Dataset) dialect.Base {
	if item.Kind == domain.DatasetTable {
		// Rows the platform keeps: written as constants, so the engine reads them like any small table.
		return dialect.Base{Local: localOf(item)}
	}
	if item.Statement != "" {
		return dialect.Base{SQL: item.Statement}
	}
	return dialect.Base{Catalog: item.SourceCatalog, Schema: item.Schema, Table: item.Table}
}

// localOf is a table dataset as the dialect reads it: the columns it declares, and the rows it holds,
// in the order the columns are declared.
func localOf(item *domain.Dataset) *dialect.LocalTable {
	columns := make([]dialect.LocalColumn, len(item.Columns))
	for i, column := range item.Columns {
		columns[i] = dialect.LocalColumn{Name: column.Name, Type: column.DataType}
	}
	return &dialect.LocalTable{Columns: columns, Rows: item.Rows}
}

// keepWith registers a named question and answers the name the SQL reads it by. A name written twice
// with the same body is one entry — that is what makes `from b l join b r` one materialized result
// rather than two — and a name that already stands for a different body is given a name of its own
// rather than silently replacing the first.
func (s *scopeSet) keepWith(name, written string, asked dialect.Asked) string {
	if s.named == nil {
		s.named = map[string]string{}
	}
	final := name
	for at := 2; ; at++ {
		previous, taken := s.named[final]
		if !taken {
			break
		}
		if previous == written {
			return final
		}
		final = fmt.Sprintf("%s_%d", name, at)
	}
	s.named[final] = written
	s.withs = append(s.withs, dialect.With{Name: final, Body: asked})
	return final
}
