package dashboards

import (
	"context"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

type sqlPanelQuery struct {
	SQL      string                        `json:"sql"`
	DomainID string                        `json:"domainId,omitempty"`
	TimeZone string                        `json:"timezone,omitempty"`
	Filters  []domain.DashboardPanelFilter `json:"filters,omitempty"`
}

func (s *Service) compareSQLPanel(ctx context.Context, actor *domain.User, groupID string,
	panel sqlPanelQuery, bounds []panelCondition, spec compareSpec, now time.Time) (*compareResult, error) {
	ctx = data.WithDataDefinitionSnapshot(ctx)
	field := strings.TrimSpace(spec.TimeField)
	return comparePeriods(spec, panel.TimeZone, panelConditions(panel.Filters, bounds), now, queryplan.Moment{},
		func(period *span, _ *comparisonRows) (*domain.QueryResult, error) {
			sql := panel.SQL
			if period != nil {
				sql = wrapStatement(sql, field, *period)
			}
			return s.declarations.AskSQLInDomain(ctx, actor, groupID, panel.DomainID, sql)
		})
}

// wrapStatement applies the period to the output of the SQL panel's query.
func wrapStatement(statement, field string, s span) string {
	inner := strings.TrimRight(strings.TrimSpace(statement), "; \n\t")
	period := s.period()
	column := `"answer".` + quoteIdent(field)
	lower, upper := ">=", "<"
	if s.fromExclusive {
		lower = ">"
	}
	if s.toInclusive {
		upper = "<="
	}
	return "SELECT * FROM (" + inner + ") AS \"answer\" WHERE " +
		column + " " + lower + " " + quoteText(period.From) + " AND " + column + " " + upper + " " + quoteText(period.To)
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func quoteText(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}
