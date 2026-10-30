package sqlparse

// Expr 是解析阶段的表达式节点；种类与操作符直接使用平台已有名称。
// 解析树与执行 IR 分离，转换阶段负责明确拒绝尚未支持的表达式子查询。
type Expr struct {
	Kind  string
	Name  string
	From  string
	Grain string
	Type  string
	Value string
	Fn    string
	Op    string
	Args  []Expr
	Whens []When
	Else  *Expr
	// Query 保留树的既有结构，但解析器不生成它，转换器也明确拒绝它。
	Query *Query
}

// When is one arm of a `case`.
type When struct {
	Cond Expr
	Then Expr
}
