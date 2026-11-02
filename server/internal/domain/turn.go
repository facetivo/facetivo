package domain

import (
	"encoding/json"
	"time"
)

type TurnStatus string

const (
	TurnQueued      TurnStatus = "queued"
	TurnRunning     TurnStatus = "running"
	TurnWaiting     TurnStatus = "waiting"
	TurnCompleted   TurnStatus = "completed"
	TurnFailed      TurnStatus = "failed"
	TurnCancelled   TurnStatus = "cancelled"
	TurnInterrupted TurnStatus = "interrupted"
)

type Turn struct {
	ID                string     `json:"id"`
	ConversationID    string     `json:"conversationId"`
	UserMessageID     string     `json:"userMessageId"`
	ClientMessageID   string     `json:"clientMessageId"`
	Status            TurnStatus `json:"status"`
	StepIndex         int        `json:"stepIndex"`
	Version           int64      `json:"version"`
	CancelRequestedAt *time.Time `json:"cancelRequestedAt,omitempty"`
	ErrorCode         string     `json:"errorCode,omitempty"`
	ErrorMessage      string     `json:"errorMessage,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
	ActorID           string     `json:"-"`
	Locale            string     `json:"-"`
	LeaseToken        string     `json:"-"`
}

type ContextUsage struct {
	Window       int  `json:"window"`
	Used         int  `json:"used"`
	System       int  `json:"system"`
	Tools        int  `json:"tools"`
	Conversation int  `json:"conversation"`
	Measured     bool `json:"measured"`
}

type ConversationEvent struct {
	Cursor         int64         `json:"cursor"`
	ConversationID string        `json:"conversationId"`
	Type           string        `json:"type"`
	Message        *Message      `json:"message,omitempty"`
	MessageID      string        `json:"messageId,omitempty"`
	Text           string        `json:"text,omitempty"`
	Tool           *ToolCall     `json:"tool,omitempty"`
	Turn           *Turn         `json:"turn,omitempty"`
	Conversation   *Conversation `json:"conversation,omitempty"`
	Context        *ContextUsage `json:"context,omitempty"`
}

type StoredEvent struct {
	Cursor int64
	Data   json.RawMessage
}
