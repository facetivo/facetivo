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

// Message is one turn. The model fields record what actually answered, so a
// transcript stays honest after the conversation's model is changed.
type Message struct {
	ID             string          `json:"id"`
	ConversationID string          `json:"conversationId"`
	Role           MessageRole     `json:"role"`
	Content        string          `json:"content"`
	ModelID        string          `json:"modelId"`
	ReasoningEffort ReasoningEffort `json:"reasoningEffort"`
	ContextWindow  int             `json:"contextWindow"`
	CreatedAt      time.Time       `json:"createdAt"`
}
