package domain

import "time"

type IMDestination struct {
	ChatType   string    `json:"chatType"`
	ChatID     string    `json:"chatId"`
	LastSeenAt time.Time `json:"lastSeenAt"`
}

type IMConnector struct {
	ID           string     `json:"id"`
	OwnerID      string     `json:"ownerId"`
	Kind         string     `json:"kind"`
	Name         string     `json:"name"`
	BotID        string     `json:"botId"`
	SecretHint   string     `json:"secretHint"`
	AgentID      string     `json:"agentId"`
	AllowedUsers []string   `json:"allowedUsers"`
	AllowedChats []string   `json:"allowedChats"`
	MentionName  string     `json:"mentionName"`
	Enabled      bool       `json:"enabled"`
	Status       string     `json:"status"`
	LastError    string     `json:"lastError"`
	ConnectedAt  *time.Time `json:"connectedAt"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}
