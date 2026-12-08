package queryplan

// A Plan holds a resolved query with expressions in either bound or emitted form.
type Plan[E any] struct {
	UnionAll  []Plan[E]
	Distinct  bool
	With      []With[E]
	Select    []Selection[E]
	From      Base[E]
	FromAlias string
	Joins     []Join[E]
	Where     []E
	Group     []int
	GroupKeys []E
	GroupSets [][]E
	Having    []E
	Order     []Sort[E]
	Limit     int
	LimitZero bool
	Offset    int
}

// Base represents a published table, a trusted Admin query, local data, or a derived plan.
type Base[E any] struct {
	Catalog string
	Schema  string
	Table   string
	SQL     string
	Query   *Plan[E]
	Local   *LocalTable
}

type Join[E any] struct {
	Base   *Base[E]
	Right  *Plan[E]
	Unnest E
	Alias  string
	Kind   string
	On     E
}

type Selection[E any] struct {
	Expression E
	Alias      string
	Returns    string
}

type Sort[E any] struct {
	Expression E
	Desc       bool
	Nulls      string
	Returns    string `json:"Returns,omitempty"`
}

type With[E any] struct {
	Name string
	Body Plan[E]
}

type Bound = Plan[*Expr]

type LocalTable struct {
	Columns []LocalColumn
	Rows    [][]any
}

// LocalColumn is one column of that table: what it is called, and which of the four kinds of value it
// holds. The kind is the platform's, not an engine's; the engine's own spelling is looked up where it
// is written.
type LocalColumn struct {
	Name string
	Type string
}
