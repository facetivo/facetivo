package domain

import "time"

type MessageRole string

const (
	RoleUser      MessageRole = "user"
	RoleAssistant MessageRole = "assistant"
	// RoleReasoning is what the model worked out before it said anything. It is a message of its
	// own because the order between a thought and the sentence it led to is the transcript.
	RoleReasoning MessageRole = "reasoning"
	// RoleToolCall is the model asking a tool to act. It carries no text: the name and the
	// arguments are on the call row it points at, and this message is where that call happened.
	RoleToolCall MessageRole = "tool_call"
	// RoleToolResult is what the tool answered. Its ToolCallID names the call it answers.
	RoleToolResult MessageRole = "tool_result"
)

func (r MessageRole) Valid() bool {
	return r == RoleUser || r == RoleAssistant || r == RoleReasoning ||
		r == RoleToolCall || r == RoleToolResult
}

// Conversation is one workbench thread. It pins the model and the tier it runs
// at: switching a live thread from a 200K budget to a 1M one would silently
// change what the earlier messages were generated against.
type Conversation struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// GroupID is the scope the thread works in; empty is personal.
	GroupID  string `json:"groupId,omitempty"`
	Provider string `json:"providerId"`

	ModelID         string          `json:"modelId"`
	ContextWindow   int             `json:"contextWindow"`
	ReasoningEffort ReasoningEffort `json:"reasoningEffort"`

	SystemPrompt string `json:"systemPrompt"`

	// AgentID is where this thread's settings came from, when it was started from an agent. The
	// configuration beside it is a copy, not a pointer: editing an agent changes what the next
	// thread is made of, never a thread that already exists. AgentID is nullable because an agent
	// may be deleted while its threads stay; AgentName and AgentVersion survive on the row.
	AgentID          string `json:"agentId,omitempty"`
	AgentName        string `json:"agentName,omitempty"`
	AgentVersion     int64  `json:"agentVersion,omitempty"`
	DataScopeAgentID string `json:"-"`
	ExternalThread   bool   `json:"externalThread,omitempty"`
	ChannelPrivate   bool   `json:"-"`
	// HandbookDefaults holds the selection captured when this conversation was started.
	HandbookDefaults HandbookDefaults `json:"-"`
	// Tools is the allowlist copied from the agent. Nil means every tool and an empty list means
	// none; Asks is whether this conversation may stop and ask a person, and Starters are what a
	// blank thread suggests.
	Tools         []string `json:"tools"`
	ExternalTools []string `json:"-"`
	Asks          bool     `json:"asks"`
	// Starters is the agent's language map, copied whole. AgentDefaultLocale is the language the
	// page falls back to when the reader's language has no set; both are copies, so later edits to
	// the agent do not change this thread's suggestions.
	Starters           map[string][]string `json:"starters,omitempty"`
	AgentDefaultLocale string              `json:"agentDefaultLocale,omitempty"`

	CreatedBy string    `json:"createdBy"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ConversationCheckpoint identifies the immutable completed transcript a trigger may branch from.
type ConversationCheckpoint struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversationId"`
	AgentID        string    `json:"agentId,omitempty"`
	Name           string    `json:"name"`
	CreatedAt      time.Time `json:"createdAt"`
}

// MessageStatus is the lifecycle of one turn's reply. `streaming` means the row was
// opened for a reply that has not arrived in full yet — its text lives in
// message_chunks until the turn is compacted.
type MessageStatus string

const (
	MessageStreaming MessageStatus = "streaming"
	MessageComplete  MessageStatus = "complete"
	MessagePartial   MessageStatus = "partial"
)

// Message is one turn. The model fields record what actually answered, so a
// transcript stays honest after the conversation's model is changed.
//
// Seq is the conversation's offset, not a global one: a thread reads 1, 2, 3 in the
// order it happened, which is what keeps two turns created within the same second
// from sorting by uuid.
type Message struct {
	ID             string      `json:"id"`
	ConversationID string      `json:"conversationId"`
	TurnID         string      `json:"turnId,omitempty"`
	StepIndex      *int        `json:"stepIndex,omitempty"`
	Role           MessageRole `json:"role"`
	Seq            int64       `json:"seq"`
	// ReplacesThrough marks a summary: this message stands in for every message up to that
	// seq, and a request begins at the newest one that carries it. Zero on an ordinary turn.
	ReplacesThrough int              `json:"replacesThrough,omitempty"`
	ToolCallID      string           `json:"toolCallId,omitempty"`
	Content         string           `json:"content"`
	Briefs          []BriefReference `json:"briefs,omitempty"`
	// Call is what was invoked, on `role = 'tool'` rows: read from the call table when the
	// transcript is served, never stored on the row. A result that does not say what produced it
	// is a paragraph of JSON with no subject.
	Call *ToolCallView `json:"call,omitempty"`
	// Reasoning is the working-out some models keep on its own channel. It is part of the
	// turn, not a separate answer: a vendor in thinking mode refuses to continue unless the
	// assistant turns hand their own reasoning back, so it is stored next to the text.
	Reasoning string `json:"reasoning,omitempty"`
	// ReasoningSignature is what the vendor signed that working-out with. Bedrock refuses an
	// assistant turn that hands its reasoning back without it, so the two travel together.
	ReasoningSignature string        `json:"-"`
	Status             MessageStatus `json:"status"`
	ErrorCode          string        `json:"errorCode,omitempty"`
	// Provider is who answered, copied at write time: two providers can serve the same model
	// name, and a thread can be moved between them.
	Provider        string          `json:"provider"`
	ModelID         string          `json:"modelId"`
	ReasoningEffort ReasoningEffort `json:"reasoningEffort"`
	ContextWindow   int             `json:"contextWindow"`
	Usage           Usage           `json:"usage"`
	// Feedback is what the reader said about this reply: 1, -1, or 0 for nothing said.
	// Absence is the state, so a withdrawn rating is indistinguishable from one never given.
	Feedback  int       `json:"feedback"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
}

// BriefReference is the published source the message's author chose to cite.
type BriefReference struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Version int64  `json:"version"`
	Href    string `json:"href"`
	Source  string `json:"source,omitempty"`
}

// BriefEvidence captures the contents selected for the turn. The transcript exposes only its
// reference. Model requests recheck access before using the contents.
type BriefEvidence struct {
	BriefReference
	Body           string `json:"body,omitempty"`
	Applicability  string `json:"applicability,omitempty"`
	EffectiveFrom  string `json:"effectiveFrom,omitempty"`
	EffectiveUntil string `json:"effectiveUntil,omitempty"`
}

// Usage is what one step cost, as the endpoint reported it. It is recorded per message
// rather than per conversation: after a model is switched mid-thread, "what did this reply
// cost" is a question only the row itself can answer.
//
// CachedTokens is part of PromptTokens, not additional to it: it says how much of what was
// sent was already known, which is the number that explains a cheap turn. CacheWriteTokens is
// the other side of that — what was stored for later — and is zero on vendors that only
// report reads.
type Usage struct {
	PromptTokens     int `json:"promptTokens"`
	CompletionTokens int `json:"completionTokens"`
	CachedTokens     int `json:"cachedTokens"`
	CacheWriteTokens int `json:"cacheWriteTokens"`
}

// Memory is one thing the assistant was asked to remember, kept for its owner across threads.
// It is a note rather than a document: matched as text, never embedded.
type Memory struct {
	ID                   string    `json:"id"`
	OwnerID              string    `json:"ownerId"`
	Content              string    `json:"content"`
	SourceConversationID string    `json:"sourceConversationId,omitempty"`
	CreatedAt            time.Time `json:"createdAt"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

// Note is a conversation's own scratchpad row: searched, never injected. It goes when the
// thread goes, which is the whole difference between it and a memory.
type Note struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversationId"`
	Content        string    `json:"content"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}
