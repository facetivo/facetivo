package compiler

import (
	"github.com/facetivo/facetivo/server/internal/domain"
)

// rowRelease describes the result of a query level. It survives derived sources even when
// every selected field is omitted by the next level, because row cardinality is observable.
type rowRelease struct {
	required   bool
	summarized bool
}

func (r rowRelease) join(right rowRelease, kind string) rowRelease {
	lookup := kind == domain.JoinSemi || kind == domain.JoinAnti
	return rowRelease{
		required:   r.required || right.required,
		summarized: r.summarized && (right.summarized || lookup && !right.required),
	}
}

const aggregateResultRequired = "This query reads an Aggregate only dataset. Return an aggregate or a published measure."

func selectedStatistic(values []expression, foldsRows bool) bool {
	for _, value := range values {
		if value.statisticResult && !value.window && (!foldsRows || value.aggregate) {
			return true
		}
	}
	return false
}
