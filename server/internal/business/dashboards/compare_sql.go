package dashboards

import (
	"context"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

type sqlPanelQuery struct {
	SQL      string                        `json:"sql"`
	DomainID string                        `json:"domainId,omitempty"`
	TimeZone string                        `json:"timezone,omitempty"`
	Filters  []domain.DashboardPanelFilter `json:"filters,omitempty"`
}

func (s *Service) compareSQLPanel(ctx context.Context, actor *domain.User, groupID string,
	panel sqlPanelQuery, bounds []panelCondition, spec compareSpec, now time.Time) (*compareResult, error) {
	statement, err := s.declarations.PinDataDefinitions(ctx, actor, groupID, panel.DomainID, panel.SQL)
	if err != nil {
		return nil, err
	}
	field := strings.TrimSpace(spec.TimeField)
	return comparePeriods(spec, panel.TimeZone, panelConditions(panel.Filters, bounds), now,
		func(period *span) (*domain.QueryResult, error) {
			sql := statement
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
	return "SELECT * FROM (" + inner + ") AS \"answer\" WHERE " +
		column + " >= " + quoteText(period.From) + " AND " + column + " < " + quoteText(period.To)
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func quoteText(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}
