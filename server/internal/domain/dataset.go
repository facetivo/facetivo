package domain

import (
	"encoding/json"
	"strings"
	"time"
)

// DatasetKind is where a dataset's rows come from: a table somebody already has, or a query that
// stands in for one.
type DatasetKind string

type DatasetResultMode string

const (
	DatasetResultDetail    DatasetResultMode = "detail"
	DatasetResultAggregate DatasetResultMode = "aggregate"
)

const (
	DatasetPhysical DatasetKind = "physical"
	DatasetVirtual  DatasetKind = "virtual"
	// DatasetTable is rows the platform keeps and a form edits: an enumeration or a mapping, inlined
	// into the statement a question sends rather than materialised anywhere.
	DatasetTable DatasetKind = "table"
)

type DatasetDomainKind string

const (
	DatasetDomainSingle  DatasetDomainKind = "single"
	DatasetDomainSharded DatasetDomainKind = "sharded"
)

// DatasetDomain is the business query boundary for datasets with a connection or shared routing.
type DatasetDomain struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Description  string            `json:"description"`
	Kind         DatasetDomainKind `json:"kind"`
	DataSourceID string            `json:"dataSourceId,omitempty"`
	Version      int64             `json:"version,omitempty"`
	DatasetCount int               `json:"datasetCount"`
	Sharding     *DomainSharding   `json:"sharding,omitempty"`
}

type DomainSharding struct {
	Keys        []string                `json:"keys"`
	Script      string                  `json:"script,omitempty"`
	Engine      string                  `json:"engine,omitempty"`
	AllowFanout bool                    `json:"allowFanout,omitempty"`
	Tables      map[string][]ShardTable `json:"tables,omitempty"`
}

func (s *DomainSharding) Route(table string) *DatasetShardRoute {
	if s == nil || len(s.Tables[table]) == 0 {
		return nil
	}
	return &DatasetShardRoute{Script: s.Script, Engine: s.Engine, AllowFanout: s.AllowFanout, Tables: s.Tables[table]}
}

// Dataset is one table, or one query, described well enough to be asked about.
//
// It is not a copy of the data and not a saved result: it is the meaning of a table — which of its
// columns is a time, which may be grouped by, which may be summed, what the numbers are called.
// The connection it belongs to is where the rows are.
type Dataset struct {
	ID           string            `json:"id"`
	Slug         string            `json:"slug"`
	Name         string            `json:"name"`
	DataSourceID string            `json:"dataSourceId"`
	DomainID     string            `json:"domainId,omitempty"`
	DomainName   string            `json:"domainName,omitempty"`
	DomainKind   DatasetDomainKind `json:"-"`
	ResultMode   DatasetResultMode `json:"resultMode"`
	// CreatedBy is who made it, which is worth knowing and never decides access on its own.
	CreatedBy string `json:"createdBy,omitempty"`
	// GrantedToMe and GrantedToGroup say how this dataset reached the reader — granted to them as
	// themselves, granted to a group they are in. Visibility, not ownership: the catalogue reads them
	// as "mine" and "my group's", and a dataset can be both.
	GrantedToMe    bool `json:"grantedToMe,omitempty"`
	GrantedToGroup bool `json:"grantedToGroup,omitempty"`
	CanQuery       bool `json:"canQuery"`
	// SourceEngine is the physical engine behind the connection, carried because a question is
	// written in that engine's dialect: which functions exist, and what a percentile costs, are its
	// answers rather than the platform's.
	SourceEngine string `json:"sourceEngine"`
	// SourceCatalog is the external catalog the source reads through, on the engines that have one.
	// It is carried here because a table's name has three parts there, and the question is written
	// from the dataset alone.
	SourceCatalog string `json:"sourceCatalog"`
	// Catalog optionally overrides the physical connection's default catalog for this dataset.
	Catalog string      `json:"catalog"`
	Kind    DatasetKind `json:"kind"`
	// Schema and Table are the physical source; Statement is the virtual one. Which pair is
	// filled is decided by Kind, and the row's CHECK constraint says the same thing.
	Schema    string `json:"schema"`
	Table     string `json:"table"`
	Statement string `json:"statement"`
	// ShardKeys are the source columns whose values together route a read to one physical table.
	ShardKeys  []string           `json:"shardKeys,omitempty"`
	ShardRoute *DatasetShardRoute `json:"shardRoute,omitempty"`
	Routed     bool               `json:"routed,omitempty"`
	// Rows is the content of a table dataset, row-major and aligned to Columns. Empty for the other
	// kinds, whose rows live in the engine.
	Rows        [][]any `json:"rows,omitempty"`
	Description string  `json:"description"`
	// DefaultLocale is the language the columns' labels are written in by default, and therefore
	// what a reader whose own language has no label falls back to. It is the same idea as an
	// agent's default locale: a real language, visible and editable, rather than a '*' bucket.
	DefaultLocale string `json:"defaultLocale"`
	Enabled       bool   `json:"enabled"`
	// Restricted decides who may query this dataset, on top of who may reach the connection.
	Restricted bool  `json:"restricted"`
	Version    int64 `json:"version"`

	// QueryTimeoutSeconds and AnswerTTLSeconds are this dataset's own bounds, because it is the only
	// thing that knows what its rows cost: a wall clock in milliseconds for one statement, and a
	// number of seconds an answer may be served again before the source is asked.
	//
	// Nil is the platform's default, and so is zero — a form that clears the box sends nothing
	// rather than a lifetime, and a second is the shortest lifetime worth writing down.
	QueryTimeoutSeconds *int `json:"queryTimeoutSeconds"`
	AnswerTTLSeconds    *int `json:"answerTtlSeconds"`
	// RefreshSeconds is how old an answer may be before a refresh is started behind it, in seconds. It is
	// not the lifetime: a served answer older than this is still served, and replaced in the
	// background so the next reader does not wait for the source. Nil means never.
	RefreshSeconds *int `json:"refreshSeconds"`

	// Joined in for a list, so a page can say which connection a dataset belongs to without a
	// second request per row.
	DataSourceSlug string `json:"dataSourceSlug"`
	DataSourceName string `json:"dataSourceName"`
	ColumnCount    int    `json:"columnCount"`
	MeasureCount   int    `json:"measureCount"`

	// Columns and Measures are filled by a read of one dataset, and empty in a listing: they are
	// the detail, and a list of forty datasets carrying every column of each is a list nobody
	// reads.
	Columns  []DatasetColumn  `json:"columns"`
	Measures []DatasetMeasure `json:"measures"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// DatasetShardRoute binds a routing function to the physical tables it may select.
type DatasetShardRoute struct {
	Script      string       `json:"script"`
	Tables      []ShardTable `json:"tables"`
	Engine      string       `json:"engine,omitempty"`
	AllowFanout bool         `json:"allowFanout,omitempty"`
}

type ShardTable struct {
	DataSourceID string `json:"dataSourceId"`
	ShardCoordinate
}

type ShardCoordinate struct {
	DataSource string `json:"datasource"`
	Catalog    string `json:"catalog,omitempty"`
	Database   string `json:"database"`
	Schema     string `json:"schema,omitempty"`
	Table      string `json:"table"`
}

// DatasetColumn is one column's meaning.
//
// The flags are the semantic layer, and each answers a different question about a column:
//
//   - Temporal: is a point in time. The other three follow from it — a time is filtered by, shown
//     raw and aggregated (min/max) without being told to — and what varies at query time is only
//     the grain it is bucketed into.
//   - Filterable: may a question carry a condition on it.
//   - Dimension: may its own value appear in the result. Not "may I group by it" — every column may
//     be grouped by — but whether that value is an answer, which an id or an amount is not.
//   - Aggregatable: may a measure sum, count or average it.
//
// They are stored rather than inferred, because the type is the engine's opinion and these are the
// platform's: a numeric `status_code` is not a quantity, and a `varchar` date is still a date.
type DatasetColumn struct {
	Name string `json:"name"`
	// NativeType is the engine's own word for the type — `timestamptz`, `DECIMAL(18,2)`,
	// `Nullable(Int32)`. It is shown and it is what a dialect needs; nothing else reads it.
	NativeType string `json:"nativeType"`
	// DataType is the platform's classification of that word (see datasource.TypeOf): text,
	// number, boolean, date, time, datetime, array, json, bitmap, hll, percentile, other.
	//
	// Every rule is written against this one rather than against the native name, because the two
	// answer different questions: the native name says how a value is stored, this says what may be
	// done with it. A test for "is this a time" over native names is a guess that is wrong the
	// moment a fourth engine is added.
	DataType string `json:"dataType"`
	// Keep Fields local to STRUCT so nested identifiers are not mistaken for root paths.
	Fields     []DatasetColumn `json:"fields,omitempty"`
	Element    *DatasetColumn  `json:"element,omitempty"`
	Key        *DatasetColumn  `json:"key,omitempty"`
	Value      *DatasetColumn  `json:"value,omitempty"`
	Expression string          `json:"expression"`
	Temporal   bool            `json:"temporal"`
	// Filterable is whether a condition may be written on this column. It follows Dimension: a
	// column a question may print has already shown every value it holds, and a predicate on it
	// reveals less than that.
	Filterable   bool `json:"filterable"`
	Dimension    bool `json:"dimension"`
	Aggregatable bool `json:"aggregatable"`
	// AllowMapKeys is whether a question may enumerate a map's keys. It is not implied by anything:
	// looking up one value and learning every key name are different questions, and a key can name
	// a condition a value alone would not reveal.
	AllowMapKeys bool `json:"allowMapKeys"`
	// Format is how this column's values are written, as a bag of specs: a time's `kind` and
	// `layout` or `unit` and `tz`, and whatever else a format needs later — a currency, a number
	// pattern. One bag rather than a field per setting, and keys the platform does not know are
	// kept as written.
	//
	// For a time it is what a filter has to be written in. The direction matters: a constant is
	// rendered in the column's own representation, never the column cast into a time, because a
	// cast in a predicate is an index nobody can use.
	// For a time, Format may also say what the engine holds: kind is `instant` (an absolute moment,
	// such as timestamptz) or `wall` (a local clock reading, such as timestamp without time zone),
	// and tz is the IANA zone it is held in. Both are absent on columns declared before zones were
	// configurable, and an absent kind means the statement is written exactly as it always was.
	Format json.RawMessage `json:"format"`

	// Description is what the column means, per interface language — the same map keyed by a real
	// language that Labels is, because a sentence a reader reads is authored text like any other.
	Description map[string]string `json:"description"`
	// Labels is this column's display name per interface language: what a table prints over it and
	// what a panel prints when it draws it. The name above stays the machine's — an expression is
	// written with it and a question refers to it — so a label is never a rename, and a column with
	// no label in the reader's language prints its name.
	Labels map[string]string `json:"labels,omitempty"`
	// Tags are free-form labels a reader or a model browses by: 'currency', 'pii', 'revenue'.
	Tags     []string `json:"tags"`
	Position int      `json:"position"`
}

// DatasetMeasure is an aggregation over the dataset's own columns — SUM(amount * fx_rate), not a
// column. The name is what a question calls it; the expression is what the engine runs.
type DatasetMeasure struct {
	Name       string `json:"name"`
	Expression string `json:"expression"`
	// Bound is the published semantic expression. Legacy measures have only engine SQL.
	Bound *Expr `json:"-"`
	// BindExpression allows an administrator to explicitly republish an unchanged legacy formula.
	BindExpression bool `json:"bindExpression"`
	// Labels is the display name per language, for the same reason a column has one: an answer
	// carries `sum_amount` and a reader should read "Revenue".
	Labels map[string]string `json:"labels,omitempty"`
	// Description says what the number is made of, per language, like a column's.
	Description map[string]string `json:"description"`
	Tags        []string          `json:"tags"`
	Position    int               `json:"position"`
}

// DatasetSummary is what a listing says about one dataset: enough to choose it, and nothing that
// only reading it can answer.
//
// A listing is not a dataset with fields left out — it is a different answer. Columns and measures
// are counts here, because twenty datasets carrying every column of each is a list nobody reads; and
// the rows' location is absent because a person choosing a dataset is choosing a meaning, not a
// table.
type DatasetSummary struct {
	DomainID    string      `json:"domainId,omitempty"`
	DomainName  string      `json:"domainName,omitempty"`
	Slug        string      `json:"slug"`
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Kind        DatasetKind `json:"kind"`
	// DataSource is the slug of the connection the rows live in, which is what tells two datasets
	// with alike names apart.
	DataSource   string `json:"dataSource"`
	ColumnCount  int    `json:"columnCount"`
	MeasureCount int    `json:"measureCount"`
}

// TimeZone is the zone a reading was written in, as somebody declared it. It is a question only a
// reading has: an instant carries its own zone in the value, and a day or a time of day has no clock
// to place. The empty answer means nobody has said, which leaves the statement written exactly as it
// always was.
func (c DatasetColumn) TimeZone() string {
	if len(c.Format) == 0 {
		return ""
	}
	var bag map[string]any
	if err := json.Unmarshal(c.Format, &bag); err != nil {
		return ""
	}
	zone, _ := bag["tz"].(string)
	return strings.TrimSpace(zone)
}

// BindingIdentity identifies the same dataset across query declarations and cached answers.
func (item *Dataset) BindingIdentity() string {
	if item.ID != "" {
		return item.ID
	}
	return "slug:" + item.Slug
}
