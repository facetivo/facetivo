package domain

// MetricRequirements constrains the rows on which a metric may be used.
// It never contributes a predicate to the query.
type MetricRequirements struct {
	Mode       string   `json:"mode"`
	Conditions []string `json:"conditions"`
}

type DataDefinition struct {
	Requires    *MetricRequirements `json:"requires,omitempty"`
	Name        string              `json:"name"`
	Kind        string              `json:"kind"`
	Description string              `json:"description"`
	Expression  string              `json:"expression"`
	Labels      map[string]string   `json:"labels,omitempty"`
	Version     int64               `json:"version"`
}

// DataDefinitionRef names a workspace definition in the panel's dataset.
type DataDefinitionRef struct {
	Name          string `json:"name"`
	LegacyVersion int64  `json:"version,omitempty"`
}
