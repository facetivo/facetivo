package domain

import "time"

type MessageRole string

const (
	RoleUser      MessageRole = "user"
	RoleAssistant MessageRole = "assistant"
)

func (r MessageRole) Valid() bool {
	return r == RoleUser || r == RoleAssistant
}

// Conversation is one workbench thread. It pins the model and the tier it runs
// at: switching a live thread from a 200K budget to a 1M one would silently
// change what the earlier messages were generated against.
type Conversation struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Provider string `json:"providerId"`

	ModelID         string          `json:"modelId"`
	ContextWindow   int             `json:"contextWindow"`
	ReasoningEffort ReasoningEffort `json:"reasoningEffort"`

	SystemPrompt string `json:"systemPrompt"`

	CreatedBy string    `json:"createdBy"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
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
	ID             string          `json:"id"`
	ConversationID string          `json:"conversationId"`
	Role           MessageRole     `json:"role"`
	Seq            int64           `json:"seq"`
	Content        string          `json:"content"`
	Status         MessageStatus   `json:"status"`
	ErrorCode      string          `json:"errorCode,omitempty"`
	ModelID        string          `json:"modelId"`
	ReasoningEffort ReasoningEffort `json:"reasoningEffort"`
	ContextWindow  int             `json:"contextWindow"`
	Version        int64           `json:"version"`
	CreatedAt      time.Time       `json:"createdAt"`
}
