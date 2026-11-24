package domain

import "time"

type Connector struct {
	ID        string    `json:"id"`
	OwnerID   string    `json:"ownerId"`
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

// IMConnector is the IM category's own settings. A webhook exposes the URL it
// sends to, because that address is configuration a person edits, not a
// password; a bot adds a bot, an agent and the members allowed to reach it.
type IMConnector struct {
	BotID        string   `json:"botId"`
	SecretHint   string   `json:"secretHint"`
	WebhookURL   string   `json:"webhookUrl,omitempty"`
	AgentID      string   `json:"agentId"`
	AllowedUsers []string `json:"allowedUsers"`
	AllowedChats []string `json:"allowedChats"`
	MentionName  string   `json:"mentionName"`
}

type IMDestination struct {
	ChatType   string    `json:"chatType"`
	ChatID     string    `json:"chatId"`
	LastSeenAt time.Time `json:"lastSeenAt"`
}
