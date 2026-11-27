package sqlparse

// Expr is a parsed node using platform kind and operator names.
// Conversion to execution IR rejects unsupported expression subqueries.
type Expr struct {
	Kind  string
	Name  string
	Field string
	From  string
	Grain string
	Zone  string
	Type  string
	Value string
	Fn    string
	Op    string
	Args  []Expr
	Whens []When
	Else  *Expr
	// Query preserves the tree shape but is neither parsed nor accepted by conversion.
	Query *Query
}

// When is one arm of a `case`.
type When struct {
	Cond Expr
	Then Expr
}
