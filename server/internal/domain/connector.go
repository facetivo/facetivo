package domain

import "time"

type Connector struct {
	ID        string    `json:"id"`
	OwnerID   string    `json:"ownerId"`
	GroupID   string    `json:"groupId,omitempty"`
	Category  string    `json:"category"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Enabled   bool      `json:"enabled"`
	Status    string    `json:"status"`
	LastError string    `json:"lastError"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`

	IM *IMConnector `json:"im,omitempty"`
}

// IMConnector is the IM category's own settings. A webhook keeps only its
// credential hint. A bot includes its ID, mention name and approved group chats.
type IMConnector struct {
	BotID        string   `json:"botId"`
	SecretHint   string   `json:"secretHint"`
	AllowedChats []string `json:"allowedChats"`
	MentionName  string   `json:"mentionName"`
}

type IMDestination struct {
	Approved   bool      `json:"approved"`
	ChatType   string    `json:"chatType"`
	ChatID     string    `json:"chatId"`
	LastSeenAt time.Time `json:"lastSeenAt"`
}
