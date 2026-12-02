package domain

type DataDefinition struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	Expression  string `json:"expression"`
	Version     int64  `json:"version"`
}

// DataDefinitionRef pins the workspace definition a structured panel was configured against.
type DataDefinitionRef struct {
	Name    string `json:"name"`
	Version int64  `json:"version"`
}
