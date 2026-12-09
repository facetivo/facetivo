package querylang

// SQLCapability is the description shared by the Dataset editor and the Agent's language guide.
type SQLCapability struct {
	Name      string `json:"name"`
	Signature string `json:"signature"`
}

type Syntax string

const (
	CTE          Syntax = "WITH"
	UnionAll     Syntax = "UNION ALL"
	SelectUnique Syntax = "SELECT DISTINCT"
	Rollup       Syntax = "ROLLUP"
	GroupingSets Syntax = "GROUPING SETS"
	ArrayUnnest  Syntax = "UNNEST"
	WindowOver   Syntax = "OVER"
	FilterRows   Syntax = "FILTER"
)

type syntaxSpec struct {
	Syntax
	signature string
	engines   string
}

var syntax = []syntaxSpec{
	{CTE, "WITH name AS (SELECT ...) SELECT ... FROM name", "!local"},
	{UnionAll, "SELECT ... UNION ALL SELECT ...", "!local"},
	{SelectUnique, "SELECT DISTINCT value FROM dataset", ""},
	{Rollup, "GROUP BY ROLLUP(key, ...)", "!local"},
	{GroupingSets, "GROUP BY GROUPING SETS ((key), ())", "postgresql starrocks doris clickhouse"},
	{ArrayUnnest, "CROSS JOIN UNNEST(dataset.array) AS alias(item)", "postgresql starrocks doris clickhouse"},
	{WindowOver, "OVER (PARTITION BY ... ORDER BY ... ROWS BETWEEN ... AND ...)", "!local"},
	{FilterRows, "FILTER (WHERE row_condition)", "!local"},
}

func SyntaxAvailable(feature Syntax, engine string) bool {
	for _, entry := range syntax {
		if entry.Syntax == feature {
			return supportsEngine(entry.engines, engine)
		}
	}
	return false
}

func SyntaxCapabilities(engine string) []SQLCapability {
	available := make([]SQLCapability, 0, len(syntax))
	for _, entry := range syntax {
		if supportsEngine(entry.engines, engine) {
			available = append(available, SQLCapability{Name: string(entry.Syntax), Signature: entry.signature})
		}
	}
	return available
}

// OutputAliasesCanReplaceSources identifies engines whose SELECT aliases can shadow input fields.
func OutputAliasesCanReplaceSources(engine string) bool { return engine == "clickhouse" }
