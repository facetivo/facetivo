package domain

import "encoding/json"

// ToolSpec is how a tool is described to a model: a name to call, a sentence to choose
// it by, and a JSON Schema over the arguments.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ToolCall is one invocation the model asked for. Arguments stay raw: a provider sends
// them as a JSON string, and re-encoding them here would only lose what the model wrote.
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolResult is what a tool hands back to the model. An error is a result too — the model
// gets to read it and decide what to do next.
type ToolResult struct {
	Content string
	IsError bool
}

// ToolStatus is what happened to one call. `awaiting_input` is the odd one: the call is
// not finished, it is waiting on a person, and the run is suspended with it.
type ToolStatus string

const (
	ToolPending  ToolStatus = "pending"
	ToolOK       ToolStatus = "ok"
	ToolFailed   ToolStatus = "failed"
	ToolAwaiting ToolStatus = "awaiting_input"
)
