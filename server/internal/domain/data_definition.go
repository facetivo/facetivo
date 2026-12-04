package domain

type DataDefinition struct {
	Name        string            `json:"name"`
	Kind        string            `json:"kind"`
	Description string            `json:"description"`
	Expression  string            `json:"expression"`
	Labels      map[string]string `json:"labels,omitempty"`
	Version     int64             `json:"version"`
}

// DataDefinitionRef names a workspace definition in the panel's dataset.
type DataDefinitionRef struct {
	Name          string `json:"name"`
	LegacyVersion int64  `json:"version,omitempty"`
}
