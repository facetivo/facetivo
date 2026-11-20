package domain

import "time"

// How a scheduled run treats the conversation it answers in. `new` starts a
// fresh thread for every run; `reuse` appends to the thread named by
// ConversationID, creating it on the first run.
const (
	ScheduledConversationNew   = "new"
	ScheduledConversationReuse = "reuse"
)

// ScheduledTask is an unattended turn on a local wall-clock timetable. Channels
// bound to the conversation it answers in may send during the run.
type ScheduledTask struct {
	ID      string `json:"id"`
	OwnerID string `json:"ownerId"`
	Name    string `json:"name"`
	Prompt  string `json:"prompt"`
	// AgentID starts conversations. It is empty when the task runs a
	// conversation that already exists, because that thread has its own agent.
	AgentID          string     `json:"agentId"`
	Timezone         string     `json:"timezone"`
	Hour             int        `json:"hour"`
	Minute           int        `json:"minute"`
	Weekdays         []int      `json:"weekdays"`
	CronExpression   string     `json:"cronExpression"`
	ConversationMode string     `json:"conversationMode"`
	ConversationID   string     `json:"conversationId,omitempty"`
	Enabled          bool       `json:"enabled"`
	NextRunAt        *time.Time `json:"nextRunAt"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

// ScheduledTaskRun is one execution and the conversation it answered in.
type ScheduledTaskRun struct {
	ID             string     `json:"id"`
	TaskID         string     `json:"taskId"`
	ScheduledFor   time.Time  `json:"scheduledFor"`
	Status         string     `json:"status"`
	ConversationID string     `json:"conversationId"`
	Result         string     `json:"result"`
	Error          string     `json:"error"`
	StartedAt      time.Time  `json:"startedAt"`
	FinishedAt     *time.Time `json:"finishedAt"`
}
