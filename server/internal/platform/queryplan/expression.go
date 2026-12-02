package queryplan

import (
	"encoding/json"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// Operation identifies the meaning of a bound expression independently of its SQL spelling.
type Operation string

const (
	Column          Operation = "column"
	Native          Operation = "native" // Trusted Admin declaration.
	Literal         Operation = "literal"
	TemporalLiteral Operation = "temporal_literal"
	ClockLiteral    Operation = "clock_literal"
	TimeBoundary    Operation = "time_boundary"
	Word            Operation = "word" // Compiler-selected syntax such as a date unit.
	Parentheses     Operation = "parentheses"
	Field           Operation = "field"
	Index           Operation = "index"
	TruncateTime    Operation = "truncate_time"
	ConvertZone     Operation = "convert_zone"
	Call            Operation = "call"
	Cast            Operation = "cast"
	SetNull         Operation = "set_null"
	Grouping        Operation = "grouping"
	Extremum        Operation = "extremum"
	Compare         Operation = "compare"
	Arithmetic      Operation = "arithmetic"
	AndOr           Operation = "and_or"
	Not             Operation = "not"
	List            Operation = "list"
	Case            Operation = "case"
	Window          Operation = "window"
	ExpandArray     Operation = "expand_array"
	ExpandedField   Operation = "expanded_field"
)

// Expr is built only after resolving the input expression. Failure identifies the input location
// for an operation whose dialect cannot lower it.
type Expr struct {
	Op        Operation
	Name      string
	Qualifier string
	Value     string
	Type      string
	Types     []string
	Args      []*Expr
	Filter    *Expr
	Moment    Moment
	Shifts    []TimeShift
	Precision int
	Scale     int
	Distinct  bool
	Window    *WindowSpec
	Failure   Failure `json:"-"`
}

type WindowSpec struct {
	Partition        []*Expr
	Order            []Sort[*Expr]
	Frame            *domain.WindowFrame
	NeedsDialectCall bool
}

type Failure struct {
	Path    string
	Message string
}

func Node(op Operation, name string, args ...*Expr) *Expr {
	return &Expr{Op: op, Name: name, Args: args}
}

func Ref(alias, name string) *Expr {
	return &Expr{Op: Column, Name: name, Qualifier: alias}
}

// Identity compares structure and bound symbols. Precedence wrappers and error positions are
// ignored. Query scopes only compare expressions resolved against the same source namespace.
func (e *Expr) Identity() string {
	body, _ := json.Marshal(e)
	return string(body)
}

func (e Expr) MarshalJSON() ([]byte, error) {
	if e.Op == Parentheses {
		return json.Marshal(e.Args[0])
	}
	type node Expr
	return json.Marshal(node(e))
}
