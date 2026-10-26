package domain

import "time"

// ScheduledTask snapshots an unattended turn's inputs and the user's local wall-clock schedule.
type ScheduledTask struct {
	ID                string          `json:"id"`
	OwnerID           string          `json:"ownerId"`
	Name              string          `json:"name"`
	Prompt            string          `json:"prompt"`
	AgentID           string          `json:"agentId"`
	ProviderID        string          `json:"providerId"`
	ModelID           string          `json:"modelId"`
	ContextWindow     int             `json:"contextWindow"`
	ReasoningEffort   ReasoningEffort `json:"reasoningEffort"`
	SystemPrompt      string          `json:"systemPrompt"`
	GroupID           string          `json:"groupId"`
	PresetKeys        []string        `json:"presetKeys"`
	NotifyConnectorID string          `json:"notifyConnectorId"`
	NotifyChatType    string          `json:"notifyChatType"`
	NotifyChatID      string          `json:"notifyChatId"`
	Timezone          string          `json:"timezone"`
	Hour              int             `json:"hour"`
	Minute            int             `json:"minute"`
	Weekdays          []int           `json:"weekdays"`
	CronExpression    string          `json:"cronExpression"`
	Enabled           bool            `json:"enabled"`
	NextRunAt         *time.Time      `json:"nextRunAt"`
	CreatedAt         time.Time       `json:"createdAt"`
	UpdatedAt         time.Time       `json:"updatedAt"`
}

type ScheduledTaskRun struct {
	ID               string     `json:"id"`
	TaskID           string     `json:"taskId"`
	ScheduledFor     time.Time  `json:"scheduledFor"`
	Status           string     `json:"status"`
	ConversationID   string     `json:"conversationId"`
	Result           string     `json:"result"`
	Error            string     `json:"error"`
	DeliveryStatus   string     `json:"deliveryStatus"`
	DeliveryAttempts int        `json:"deliveryAttempts"`
	DeliveryError    string     `json:"deliveryError"`
	DeliveredAt      *time.Time `json:"deliveredAt"`
	StartedAt        time.Time  `json:"startedAt"`
	FinishedAt       *time.Time `json:"finishedAt"`
}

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
