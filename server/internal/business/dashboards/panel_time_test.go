package dashboards

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

func TestPanelAsksForHourlyBigIntPartitions(t *testing.T) {
	var body panelAskBody
	if err := json.Unmarshal([]byte(`{"panel":{"dataset":"events","question":{
		"select":[{"expr":{"kind":"column","name":"partition_time","grain":"hour"},"key":"partition_time_hour"},
			{"expr":{"kind":"call","fn":"count","args":[]},"key":"row_count"}],
		"group":[1],"order":[{"expr":{"kind":"column","name":"partition_time","grain":"hour"},"desc":false}]},
		"filters":[{"field":"partition_time","op":"last","values":["now-24h"]}]}}`), &body); err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		name, format string
		filter       domain.DashboardPanelFilter
		from, to     string
	}{
		{"relative in UTC", `{"kind":"layout","layout":"2006010215"}`, body.Panel.Filters[0], "2026120803", "<= 2026120903"},
		{"relative in the declared zone", `{"kind":"layout","layout":"2006010215","tz":"Asia/Shanghai"}`, body.Panel.Filters[0], "2026120811", "<= 2026120911"},
		{"whole days", `{"kind":"layout","layout":"2006010215"}`,
			domain.DashboardPanelFilter{Field: "partition_time", Op: "range", Values: []string{"2026-12-08", "2026-12-09"}},
			"2026120800", "< 2026121000"},
	} {
		t.Run(one.name, func(t *testing.T) {
			panel := body.Panel
			panel.Filters = []domain.DashboardPanelFilter{one.filter}
			panel, err := structuredPanelOf(panel)
			if err != nil {
				t.Fatal(err)
			}
			item := &domain.Dataset{ID: "events", Slug: "events", Kind: domain.DatasetPhysical,
				DataSourceID: "source", Table: "events", Schema: "warehouse",
				Columns: []domain.DatasetColumn{{
					Name: "partition_time", NativeType: "BIGINT", DataType: datasource.TypeNumber,
					Temporal: true, Filterable: true, Dimension: true, Format: []byte(one.format),
				}},
			}
			question, err := panelQuestion(panel, nil, item)
			if err != nil {
				t.Fatal(err)
			}
			question.From.Dataset = panel.Dataset
			for _, engine := range []datasource.Engine{datasource.PostgreSQL, datasource.MySQL, datasource.StarRocks, datasource.Doris, datasource.ClickHouse} {
				written, _ := dialect.For(engine)
				plan, fields := compiler.Bind(&question, written.Name, map[string]*domain.Dataset{panel.Dataset: item}, false)
				if len(fields) != 0 {
					t.Errorf("%s rejected the panel: %v", engine, fields)
					continue
				}
				if plan.Select[0].Returns != datasource.TypeDateTime {
					t.Errorf("%s returned %q for the hour bucket, want datetime", engine, plan.Select[0].Returns)
				}
				now := time.Date(2026, 12, 9, 3, 27, 0, 0, time.UTC)
				if fields := queryplan.RewriteTime(plan, now); len(fields) != 0 {
					t.Errorf("%s could not encode relative time: %v", engine, fields)
					continue
				}
				asked, fields := dialect.Lower(plan, written)
				if len(fields) != 0 {
					t.Errorf("%s could not lower hourly grouping: %v", engine, fields)
					continue
				}
				sql, err := dialect.Render(asked, written)
				unquoted := strings.NewReplacer(`"`, "", "`", "").Replace(sql)
				if err != nil || !strings.Contains(unquoted, "WHERE partition_time >= "+one.from) ||
					!strings.Contains(unquoted, "AND partition_time "+one.to) ||
					!strings.Contains(unquoted, "GROUP BY") || !strings.Contains(unquoted, "ORDER BY") {
					t.Errorf("%s did not filter and group the hourly partition: %s, %v", engine, sql, err)
				}
			}
		})
	}
}
