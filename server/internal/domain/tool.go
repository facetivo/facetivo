package domain

import (
	"encoding/json"
	"time"
)

// ToolSpec is how a tool is described to a model: a name to call, a sentence to choose
// it by, and a JSON Schema over the arguments.
type ToolSpec struct {
	// DestinationNames is recorded in channel history only, outside the model schema.
	DestinationNames map[string]string `json:"destinationNames,omitempty"`
	Name             string            `json:"name"`
	Description      string            `json:"description"`
	Parameters       json.RawMessage   `json:"parameters"`
}

// ToolInfo is how a tool is described to a person choosing between them: its name, the sentence
// its author wrote, the domain that contributed it, and the glyph the domain named for it.
//
// It is the same knowledge the catalogue carries, read for a different reader. Nothing here is
// written by the page: a list of tools kept in a page would be the domains' business written down
// a second time by somebody who did not write the tool.
type ToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Provider is the domain that contributed the tool, not a model provider.
	Provider string `json:"provider"`
	Icon     string `json:"icon,omitempty"`
}

// ToolDisclosure is one tool's place in a conversation: the turn it was first disclosed, and the
// turn it was last read or called.
//
// The two numbers answer different questions, which is why there are two. The window — how long a
// tool stays callable — is measured from the last. The order of the tools in a request is decided
// by the first, because that order is a cache prefix: a tool that has been around longest should
// keep its position, and a tool disclosed just now should be appended rather than inserted, so the
// bytes before it stay the bytes they were.
type ToolDisclosure struct {
	First int64 `json:"first"`
	Last  int64 `json:"last"`
}

// ToolCall is one invocation the model asked for. Arguments stay raw: a provider sends
// them as a JSON string, and re-encoding them here would only lose what the model wrote.
type ToolCall struct {
	ID              string     `json:"id"`
	ConversationID  string     `json:"conversationId"`
	TurnID          string     `json:"turnId,omitempty"`
	Name            string     `json:"name"`
	Arguments       string     `json:"arguments"`
	Result          string     `json:"result,omitempty"`
	ResultMessageID string     `json:"resultMessageId,omitempty"`
	Status          ToolStatus `json:"status"`
	ErrorCode       string     `json:"errorCode,omitempty"`
	Version         int64      `json:"version"`
	CreatedAt       time.Time  `json:"createdAt"`
	FinishedAt      *time.Time `json:"finishedAt,omitempty"`
}

// ToolCallView is the invocation behind a result, as a page draws it: which tool, the glyph its
// author named for it, and the arguments that author said were worth a reader's eye — already
// read out of the raw arguments, because the page has no business knowing which field to look in.
//
// It travels beside the result rather than in a catalogue the page has to join: a result row is
// the one place that knows what was called, and a tool the page has never been told about still
// renders correctly.
type ToolCallView struct {
	Name      string   `json:"name"`
	Icon      string   `json:"icon,omitempty"`
	Summary   []string `json:"summary,omitempty"`
	Arguments string   `json:"arguments"`
}

// ToolResult is what a tool hands back to the model. An error is a result too — the model
// gets to read it and decide what to do next.
type ToolResult struct {
	Content string
	IsError bool
}

// ToolStatus is what happened to one call. `awaiting_input` is the odd one: the call is
// not finished, it is waiting on a person, and the run is suspended with it.
const (
	ToolErrorDeliveryUnconfirmed = "delivery_unconfirmed"
	ToolErrorDeliveryRejected    = "delivery_rejected"
)

type ToolStatus string

const (
	ToolPending     ToolStatus = "pending"
	ToolOK          ToolStatus = "ok"
	ToolFailed      ToolStatus = "failed"
	ToolAwaiting    ToolStatus = "awaiting_input"
	ToolCancelled   ToolStatus = "cancelled"
	ToolInterrupted ToolStatus = "interrupted"
)
