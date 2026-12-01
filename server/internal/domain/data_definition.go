package domain

type DataDefinition struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	Expression  string `json:"expression"`
	Version     int64  `json:"version"`
}
