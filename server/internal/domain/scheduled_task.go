package domain

import "time"

// ScheduledTask is an unattended turn on a local wall-clock timetable. Its
// result is pushed through a connector when the run completes.
type ScheduledTask struct {
	ID                string     `json:"id"`
	OwnerID           string     `json:"ownerId"`
	Name              string     `json:"name"`
	Prompt            string     `json:"prompt"`
	AgentID           string     `json:"agentId"`
	NotifyConnectorID string     `json:"notifyConnectorId"`
	NotifyChatType    string     `json:"notifyChatType"`
	NotifyChatID      string     `json:"notifyChatId"`
	Timezone          string     `json:"timezone"`
	Hour              int        `json:"hour"`
	Minute            int        `json:"minute"`
	Weekdays          []int      `json:"weekdays"`
	CronExpression    string     `json:"cronExpression"`
	Enabled           bool       `json:"enabled"`
	NextRunAt         *time.Time `json:"nextRunAt"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

// ScheduledTaskRun is one execution and the address its result was pushed to.
// The delivery address is snapshotted here so editing a task cannot redirect a
// run that is already in flight.
type ScheduledTaskRun struct {
	ID                  string     `json:"id"`
	TaskID              string     `json:"taskId"`
	ScheduledFor        time.Time  `json:"scheduledFor"`
	Status              string     `json:"status"`
	ConversationID      string     `json:"conversationId"`
	Result              string     `json:"result"`
	Error               string     `json:"error"`
	DeliveryStatus      string     `json:"deliveryStatus"`
	StartedAt           time.Time  `json:"startedAt"`
	FinishedAt          *time.Time `json:"finishedAt"`
	DeliveryConnectorID string     `json:"-"`
	DeliveryChatType    string     `json:"-"`
	DeliveryChatID      string     `json:"-"`
}
