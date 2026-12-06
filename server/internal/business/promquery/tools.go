package promquery

import (
	"context"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type metricInput struct {
	ConnectionID string `json:"connectionId" desc:"The connection ID returned by prometheus_list."`
	Search       string `json:"search,omitempty" desc:"Search metric names by substring. Refine the search if the result is truncated."`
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
			return map[string]any{"connections": items}, err
		}, tooling.Appearance{Icon: "chart"})
	metrics := tooling.Define("prometheus_metrics", "Find metric names seen in the last 24 hours on an available connection.",
		func(ctx context.Context, in metricInput) (any, error) {
			rt, _ := tooling.RuntimeFrom(ctx)
			source, err := s.visibleConnection(ctx, rt.Actor, rt.GroupID, in.ConnectionID)
			if err != nil {
				return nil, err
			}
			return s.metrics(ctx, source, in.Search)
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
		"For monitoring questions, discover connections with prometheus_list, find metric names with prometheus_metrics, "+
			"then use native PromQL with prometheus_query. PromQL is independent of dataset SQL. "+
			"Samples carry Unix seconds and string values (including NaN and infinities). "+
			"A range result has a time-series chart in the tool details. Report truncation and warnings.",
		list, metrics, query)
}
