package data

import (
	"cmp"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

type shardSort struct {
	alias     string
	kind      string
	index     int
	desc      bool
	nullFirst bool
}

func prepareShardOrder(plan *queryplan.Bound, item *domain.Dataset) ([]shardSort, error) {
	used := make(map[string]bool, len(plan.Select)+len(item.Columns))
	for _, column := range item.Columns {
		used[column.Name] = true
	}
	for _, selection := range plan.Select {
		used[selection.Alias] = true
	}
	sorts := make([]shardSort, 0, len(plan.Order))
	for i, order := range plan.Order {
		kind := order.Returns
		switch kind {
		case datasource.TypeNumber, datasource.TypeText, datasource.TypeBoolean, datasource.TypeDate,
			datasource.TypeTime, datasource.TypeDateTime, datasource.TypeInstant, domain.TypeNull:
		default:
			return nil, fmt.Errorf("multi-shard ORDER BY requires a scalar value")
		}
		expr := order.Expression
		alias := ""
		if expr.Op == queryplan.Column && expr.Qualifier == "" {
			for _, selection := range plan.Select {
				if selection.Alias == expr.Name {
					alias = selection.Alias
					break
				}
			}
		}
		if alias == "" {
			for _, selection := range plan.Select {
				if expr.Identity() == selection.Expression.Identity() {
					alias = selection.Alias
					break
				}
			}
		}
		if alias == "" {
			if plan.Distinct {
				return nil, fmt.Errorf("ORDER BY with DISTINCT must use an output column")
			}
			alias = unusedShardAlias(used, i)
			plan.Select = append(plan.Select, queryplan.Selection[*queryplan.Expr]{Expression: expr, Alias: alias, Returns: kind})
		}
		nulls := order.Nulls
		if nulls == "" {
			nulls = "last"
			switch item.ShardRoute.Engine {
			case string(datasource.PostgreSQL):
				if order.Desc {
					nulls = "first"
				}
			case string(datasource.MySQL), string(datasource.StarRocks), string(datasource.Doris):
				if !order.Desc {
					nulls = "first"
				}
			}
		}
		sorts = append(sorts, shardSort{alias: alias, kind: kind, desc: order.Desc, nullFirst: nulls == "first"})
	}
	return sorts, nil
}

func unusedShardAlias(used map[string]bool, start int) string {
	for {
		name := fmt.Sprintf("__facetivo_shard_sort_%d", start)
		if !used[name] {
			used[name] = true
			return name
		}
		start++
	}
}

// Order on the same sort keys on each engine and at the coordinator. The outer SELECT keeps
// hidden ORDER BY values out of the inner query's DISTINCT semantics and the returned columns.
func shardOrderedSQL(query dialect.Asked, written dialect.Dialect, orders []shardSort, columns []string) dialect.Asked {
	inner := query
	inner.Limit = 0
	query = dialect.Asked{From: dialect.Base{Query: &inner}, FromAlias: "facetivo_results", Limit: query.Limit}
	used := make(map[string]bool, len(inner.Select)+len(orders))
	for _, selection := range inner.Select {
		used[selection.Alias] = true
	}
	for _, name := range columns {
		query.Select = append(query.Select, dialect.Selection{Expression: written.Quote(name), Alias: name})
	}
	for i, order := range orders {
		alias := unusedShardAlias(used, i)
		key := written.Quote(order.alias)
		if order.kind == datasource.TypeText {
			switch written.Name {
			case "postgresql":
				key = "convert_to(CAST(" + key + " AS text), 'UTF8')"
			case "mysql":
				key = "CAST(CONVERT(" + key + " USING utf8mb4) AS BINARY)"
			case "starrocks", "doris":
				key = "CAST(" + key + " AS VARCHAR)"
			case "clickhouse":
				key = "toString(" + key + ")"
			}
		}
		nulls := "last"
		if order.nullFirst {
			nulls = "first"
		}
		query.Select = append(query.Select, dialect.Selection{Expression: key, Alias: alias})
		if written.Name == "mysql" {
			// The dialect can sort by a bare alias, but expressions around aliases in ORDER BY can
			// change name resolution on MySQL. Use the validated sort expression directly.
			query.Order = append(query.Order, dialect.Sort{Expression: "(" + key + ") IS NULL", Desc: order.nullFirst},
				dialect.Sort{Expression: written.Quote(alias), Desc: order.desc})
		} else {
			query.Order = append(query.Order, dialect.Sort{Expression: written.Quote(alias), Desc: order.desc, Nulls: nulls})
		}
	}
	return query
}

type shardSortRow struct {
	values []any
	keys   []shardSortValue
	bytes  int
}

type shardSortValue struct {
	null   bool
	text   string
	number *big.Rat
	time   time.Time
}

func shardKeyValue(value any, kind string) (shardSortValue, error) {
	if value == nil {
		return shardSortValue{null: true}, nil
	}
	text := fmt.Sprint(value)
	switch kind {
	case datasource.TypeNumber:
		if number, ok := new(big.Rat).SetString(text); ok {
			return shardSortValue{number: number}, nil
		}
	case datasource.TypeBoolean:
		switch text {
		case "false", "0":
			return shardSortValue{text: "0"}, nil
		case "true", "1":
			return shardSortValue{text: "1"}, nil
		}
	case datasource.TypeDate, datasource.TypeDateTime, datasource.TypeInstant:
		for _, layout := range []string{time.RFC3339Nano, time.DateTime, time.DateOnly} {
			if parsed, err := time.Parse(layout, text); err == nil {
				return shardSortValue{time: parsed}, nil
			}
		}
	case datasource.TypeTime:
		if number, ok := shardClockValue(text); ok {
			return shardSortValue{number: number}, nil
		}
	case datasource.TypeText:
		return shardSortValue{text: text}, nil
	}
	return shardSortValue{}, fmt.Errorf("a shard returned a value that cannot be ordered as %s", kind)
}

func shardClockValue(text string) (*big.Rat, bool) {
	clock := strings.Split(strings.TrimPrefix(text, "-"), ":")
	if len(clock) != 3 {
		return nil, false
	}
	hours, hErr := strconv.ParseInt(clock[0], 10, 32)
	minutes, mErr := strconv.ParseInt(clock[1], 10, 8)
	seconds, ok := new(big.Rat).SetString(clock[2])
	if hErr != nil || mErr != nil || !ok {
		return nil, false
	}
	seconds.Add(seconds, new(big.Rat).SetInt64(hours*3600+minutes*60))
	if strings.HasPrefix(text, "-") {
		seconds.Neg(seconds)
	}
	return seconds, true
}

func (q *shardQuery) compareRows(left, right shardSortRow) int {
	for i, order := range q.order {
		a, b := left.keys[i], right.keys[i]
		if a.null || b.null {
			if a.null == b.null {
				continue
			}
			if a.null == order.nullFirst {
				return -1
			}
			return 1
		}
		comparison := 0
		switch {
		case a.number != nil:
			comparison = a.number.Cmp(b.number)
		case order.kind == datasource.TypeDate || order.kind == datasource.TypeDateTime || order.kind == datasource.TypeInstant:
			comparison = a.time.Compare(b.time)
		default:
			comparison = cmp.Compare(a.text, b.text)
		}
		if comparison != 0 {
			if order.desc {
				return -comparison
			}
			return comparison
		}
	}
	return 0
}
