package promquery

import (
	"context"
	"slices"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type metricInput struct {
	ConnectionID string `json:"connectionId" desc:"The connection ID returned by prometheus_list."`
	PatternID    string `json:"patternId,omitempty" desc:"Optional pattern ID returned by prometheus_list. Select it to look at just that domain."`
	Search       string `json:"search,omitempty" desc:"Search metric names by substring."`
	Cursor       string `json:"cursor,omitempty" desc:"Use nextCursor from the previous page with the same connection, pattern and search."`
}

type toolInput struct {
	ConnectionID string `json:"connectionId" desc:"The connection ID returned by prometheus_list."`
	RunInput
}

type toolResult struct {
	Name string `json:"name"`
	Result
}

func Tools(s *Service) tooling.Provider {
	list := tooling.Define("prometheus_list", "List the Prometheus connections available in this workspace.",
		func(ctx context.Context, _ struct{}) (any, error) {
			rt, _ := tooling.RuntimeFrom(ctx)
			items, err := s.visibleConnections(ctx, rt.Actor, rt.GroupID)
			if err != nil {
				return nil, err
			}
			limited, patterns, err := s.patternsForRun(ctx, rt.Actor, rt.GroupID, rt.AgentID)
			if err != nil {
				return nil, err
			}
			catalog := make([]discoveredPattern, 0, len(patterns))
			for _, item := range patterns {
				if slices.ContainsFunc(items, func(conn ConnectionRef) bool { return conn.ID == item.ConnectionID }) {
					catalog = append(catalog, discoveredPattern{ID: item.ID, ConnectionID: item.ConnectionID,
						Name: item.Name, Guidance: item.Guidance})
				}
			}
			return map[string]any{"connections": items, "metricPatterns": catalog, "discoveryLimited": limited}, nil
		}, tooling.Appearance{Icon: "chart"})
	metrics := tooling.Define("prometheus_metrics", "Find metric names seen in the last 24 hours on an available connection.",
		func(ctx context.Context, in metricInput) (any, error) {
			rt, _ := tooling.RuntimeFrom(ctx)
			source, err := s.visibleConnection(ctx, rt.Actor, rt.GroupID, in.ConnectionID)
			if err != nil {
				return nil, err
			}
			limited, patterns, err := s.patternsForRun(ctx, rt.Actor, rt.GroupID, rt.AgentID)
			if err != nil {
				return nil, err
			}
			if in.PatternID == "" && !limited {
				return s.metrics(ctx, source, in.Search, in.Cursor)
			}
			matchers := make([]string, 0, len(patterns))
			for _, pattern := range patterns {
				if pattern.ConnectionID == source.ID && (in.PatternID == "" || in.PatternID == pattern.ID) {
					matchers = append(matchers, pattern.Pattern)
				}
			}
			if len(matchers) == 0 {
				if in.PatternID != "" {
					return nil, httpx.ErrNotFound
				}
				return MetricList{Names: []string{}}, nil
			}
			return s.metrics(ctx, source, in.Search, in.Cursor, matchers...)
		}, tooling.Appearance{Icon: "chart", Summary: []string{"search"}})
	query := tooling.Define("prometheus_query",
		"Run a read-only PromQL expression on an available connection. "+
			"Run an instant query for a point in time or a range query for a trend.",
		func(ctx context.Context, in toolInput) (any, error) {
			rt, _ := tooling.RuntimeFrom(ctx)
			source, err := s.visibleConnection(ctx, rt.Actor, rt.GroupID, in.ConnectionID)
			if err != nil {
				return nil, err
			}
			result, err := s.run(ctx, source, in.RunInput, agentSeriesLimit, false)
			return toolResult{Name: source.Name, Result: result}, err
		}, tooling.Appearance{Icon: "chart", Summary: []string{"expression"}})
	return tooling.ProviderOf("prometheus",
		"For monitoring questions, use prometheus_list to discover authorized connections and the active metric patterns. "+
			"Read the selected patterns' guidance as domain reference and pass the most relevant patternId to prometheus_metrics "+
			"to find candidate names on its connection. If more candidates are needed, pass nextCursor as cursor with the same discovery inputs. "+
			"When discoveryLimited is true, use discovered metric names or names "+
			"explicitly supplied by the user. Use native PromQL with prometheus_query on an authorized connection. "+
			"PromQL is independent of dataset SQL. "+
			"Samples carry Unix seconds and string values (including NaN and infinities). "+
			"For a regular series, values[i] is the sample at start + i * stepSeconds, indexed from zero. A range result has a time-series chart in the tool details. Report truncation and warnings.",
		list, metrics, query)
}
