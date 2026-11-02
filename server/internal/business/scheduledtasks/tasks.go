package scheduledtasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/agents"
	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/providers"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/robfig/cron/v3"
)

type ScheduledTaskInput struct {
	Name              string                 `json:"name"`
	Prompt            string                 `json:"prompt"`
	AgentID           string                 `json:"agentId"`
	ProviderID        string                 `json:"providerId"`
	ModelID           string                 `json:"modelId"`
	ContextWindow     int                    `json:"contextWindow"`
	ReasoningEffort   domain.ReasoningEffort `json:"reasoningEffort"`
	SystemPrompt      string                 `json:"systemPrompt"`
	GroupID           string                 `json:"groupId"`
	PresetKeys        []string               `json:"presetKeys"`
	NotifyConnectorID string                 `json:"notifyConnectorId"`
	NotifyChatType    string                 `json:"notifyChatType"`
	NotifyChatID      string                 `json:"notifyChatId"`
	Timezone          string                 `json:"timezone"`
	Hour              int                    `json:"hour"`
	Minute            int                    `json:"minute"`
	Weekdays          []int                  `json:"weekdays"`
	CronExpression    string                 `json:"cronExpression"`
	Enabled           *bool                  `json:"enabled"`
}

type ScheduledTaskService struct {
	store         *Repo
	connectors    *connectors.Repo
	users         *accounts.UserService
	agents        *agents.Service
	conversations *conversations.Service
	providers     *providers.Service
	root          context.Context
}

func New(root context.Context, repo *Repo, connectorRepo *connectors.Repo, users *accounts.UserService,
	agents *agents.Service, threads *conversations.Service, providers *providers.Service) *ScheduledTaskService {
	return &ScheduledTaskService{store: repo, connectors: connectorRepo, users: users, agents: agents,
		conversations: threads, providers: providers, root: root}
}

// NextTaskTime uses the user's IANA zone and local wall clock. DST gaps are skipped rather
// than silently running at a different hour; the first occurrence wins at a repeated hour.
func NextTaskTime(after time.Time, zone string, hour, minute int, weekdays []int) time.Time {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}
	}
	local := after.In(loc)
	for i := 0; i < 9; i++ {
		day := local.AddDate(0, 0, i)
		allowed := false
		for _, w := range weekdays {
			if int(day.Weekday()) == w {
				allowed = true
				break
			}
		}
		if !allowed {
			continue
		}
		candidate := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
		wall := candidate.In(loc)
		if wall.Hour() != hour || wall.Minute() != minute || wall.Day() != day.Day() {
			continue
		}
		if candidate.After(after) {
			return candidate.UTC()
		}
	}
	return time.Time{}
}

var taskCronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

func nextScheduledTime(after time.Time, t *domain.ScheduledTask) (time.Time, error) {
	if t.CronExpression == "" {
		next := NextTaskTime(after, t.Timezone, t.Hour, t.Minute, t.Weekdays)
		if next.IsZero() {
			return time.Time{}, fmt.Errorf("no next run for weekday schedule")
		}
		return next, nil
	}
	if len(t.CronExpression) > 256 || len(strings.Fields(t.CronExpression)) != 5 {
		return time.Time{}, fmt.Errorf("Cron must have five fields: minute hour day month weekday")
	}
	loc, err := time.LoadLocation(t.Timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid time zone: %w", err)
	}
	schedule, err := taskCronParser.Parse(t.CronExpression)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid Cron expression: %w", err)
	}
	localAfter := after.In(loc)
	next := schedule.Next(localAfter)
	// On the fall-back DST day, the same local hour occurs twice. Once a
	// task has run in the first hour, skip the repeated wall-clock slots.
	for !next.IsZero() && next.Before(localAfter.AddDate(0, 0, 1)) {
		localNext := next.In(loc)
		if localNext.Year() != localAfter.Year() || localNext.YearDay() != localAfter.YearDay() ||
			localNext.Hour()*60+localNext.Minute() > localAfter.Hour()*60+localAfter.Minute() {
			break
		}
		next = schedule.Next(next)
	}
	if next.IsZero() {
		return time.Time{}, fmt.Errorf("Cron expression has no upcoming run")
	}
	return next.UTC(), nil
}

func (s *ScheduledTaskService) List(ctx context.Context, actor *domain.User) ([]domain.ScheduledTask, error) {
	return s.store.Tasks(ctx, actor.ID)
}
func (s *ScheduledTaskService) Get(ctx context.Context, actor *domain.User, id string) (*domain.ScheduledTask, error) {
	t, err := s.store.Task(ctx, id, actor.ID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	return t, err
}
func (s *ScheduledTaskService) Runs(ctx context.Context, actor *domain.User, id string) ([]domain.ScheduledTaskRun, error) {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return nil, err
	}
	return s.store.TaskRuns(ctx, id, actor.ID)
}
func (s *ScheduledTaskService) Save(ctx context.Context, actor *domain.User, id string, in ScheduledTaskInput) (*domain.ScheduledTask, error) {
	var prior *domain.ScheduledTask
	if id != "" {
		var err error
		prior, err = s.Get(ctx, actor, id)
		if err != nil {
			return nil, err
		}
	}
	fields := map[string]string{}
	in.Name = strings.TrimSpace(in.Name)
	in.Prompt = strings.TrimSpace(in.Prompt)
	in.AgentID = strings.TrimSpace(in.AgentID)
	in.ProviderID = strings.TrimSpace(in.ProviderID)
	in.ModelID = strings.TrimSpace(in.ModelID)
	in.NotifyConnectorID = strings.TrimSpace(in.NotifyConnectorID)
	in.NotifyChatID = strings.TrimSpace(in.NotifyChatID)
	in.CronExpression = strings.TrimSpace(in.CronExpression)
	if in.NotifyConnectorID == "" {
		if in.NotifyChatID != "" {
			fields["notifyConnectorId"] = "Choose a connection for notifications."
		}
		in.NotifyChatID = ""
		in.NotifyChatType = "single"
	} else {
		var connector *domain.IMConnector
		if _, err := uuid.Parse(in.NotifyConnectorID); err != nil {
			fields["notifyConnectorId"] = "Choose a valid connector."
		} else {
			var err error
			connector, err = s.connectors.Connector(ctx, in.NotifyConnectorID, actor.ID)
			if errors.Is(err, platformdb.ErrNotFound) {
				fields["notifyConnectorId"] = "That connector is not yours."
			} else if err != nil {
				return nil, err
			}
		}
		if connector != nil {
			if !connector.Enabled {
				fields["notifyConnectorId"] = "Enable the connector first."
			}
			switch connector.Kind {
			case "wecom_webhook", "custom_webhook":
				if in.NotifyChatType != "webhook" || in.NotifyChatID != "" {
					fields["notifyChatId"] = "Webhooks send to their configured endpoint; no conversation is needed."
				} else {
					in.NotifyChatID = ""
				}
			case "wecom":
				if in.NotifyChatType != "single" && in.NotifyChatType != "group" {
					fields["notifyChatType"] = "Choose a direct message or an approved group."
				} else if in.NotifyChatID == "" {
					fields["notifyChatId"] = "Choose a conversation that already contacted the bot."
				} else {
					allow := connector.AllowedUsers
					if in.NotifyChatType == "group" {
						allow = connector.AllowedChats
					}
					permitted := false
					for _, id := range allow {
						if id == in.NotifyChatID {
							permitted = true
							break
						}
					}
					if !permitted {
						fields["notifyChatId"] = "Allow this user or group in the connector first."
					}
					known, err := s.connectors.KnownDestination(ctx, in.NotifyConnectorID, in.NotifyChatType, in.NotifyChatID)
					if err != nil {
						return nil, err
					}
					if !known {
						fields["notifyChatId"] = "The user or group must message the bot first."
					}
				}
			default:
				fields["notifyConnectorId"] = "Unknown connection type."
			}
		}
	}
	if in.Name == "" || len(in.Name) > 120 {
		fields["name"] = "Enter a name (up to 120 characters)."
	}
	if in.Prompt == "" || len(in.Prompt) > 16000 {
		fields["prompt"] = "Enter the task prompt (up to 16000 characters)."
	}
	if in.Hour < 0 || in.Hour > 23 || in.Minute < 0 || in.Minute > 59 {
		fields["hour"] = "Choose a valid local time."
	}
	if in.Timezone == "" {
		fields["timezone"] = "Choose an IANA time zone."
	} else if _, err := time.LoadLocation(in.Timezone); err != nil {
		fields["timezone"] = "Unknown time zone."
	}
	seen := map[int]bool{}
	for _, w := range in.Weekdays {
		if w < 0 || w > 6 || seen[w] {
			fields["weekdays"] = "Pick distinct days of the week."
		}
		seen[w] = true
	}
	if len(in.Weekdays) == 0 {
		if in.CronExpression == "" {
			fields["weekdays"] = "Choose at least one day."
		} else {
			in.Weekdays = []int{0, 1, 2, 3, 4, 5, 6}
		}
	}
	if in.CronExpression != "" && fields["timezone"] == "" {
		if _, err := nextScheduledTime(time.Now(), &domain.ScheduledTask{CronExpression: in.CronExpression, Timezone: in.Timezone}); err != nil {
			fields["cronExpression"] = err.Error()
		}
	}
	if len(in.PresetKeys) > 20 {
		fields["presetKeys"] = "Choose at most 20 presets."
	}
	for _, key := range in.PresetKeys {
		if strings.TrimSpace(key) == "" {
			fields["presetKeys"] = "Preset keys cannot be empty."
		}
	}
	if in.AgentID != "" {
		if _, err := s.agents.Get(ctx, actor, in.AgentID); err != nil {
			return nil, err
		}
	} else {
		if in.ProviderID == "" || in.ModelID == "" {
			fields["modelId"] = "Choose a provider and model."
		} else if provider, err := s.providers.Get(ctx, in.ProviderID); err != nil {
			return nil, err
		} else {
			valid := false
			for _, m := range provider.Models {
				if m.ID == in.ModelID && m.Enabled {
					for _, window := range m.ContextWindows {
						if window.Value == in.ContextWindow {
							valid = true
						}
					}
				}
			}
			if !provider.Enabled || !valid {
				fields["modelId"] = "Choose an enabled model and one of its context sizes."
			}
		}
		if !in.ReasoningEffort.Valid() {
			fields["reasoningEffort"] = "Unknown reasoning effort."
		}
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	task := domain.ScheduledTask{ID: uuid.NewString(), OwnerID: actor.ID, Name: in.Name, Prompt: in.Prompt, AgentID: in.AgentID,
		ProviderID: in.ProviderID, ModelID: in.ModelID, ContextWindow: in.ContextWindow, ReasoningEffort: in.ReasoningEffort, SystemPrompt: strings.TrimSpace(in.SystemPrompt),
		GroupID: strings.TrimSpace(in.GroupID), PresetKeys: in.PresetKeys, NotifyConnectorID: in.NotifyConnectorID, NotifyChatType: in.NotifyChatType,
		NotifyChatID: in.NotifyChatID, Timezone: in.Timezone, Hour: in.Hour, Minute: in.Minute, Weekdays: in.Weekdays,
		CronExpression: in.CronExpression, Enabled: enabled}
	if prior != nil {
		task.ID = prior.ID
	}
	if enabled {
		next, err := nextScheduledTime(time.Now(), &task)
		if err != nil {
			return nil, httpx.ValidationError(map[string]string{"cronExpression": err.Error()})
		}
		task.NextRunAt = &next
	}
	if err := s.store.SaveTask(ctx, task); err != nil {
		return nil, err
	}
	return s.Get(ctx, actor, task.ID)
}
func (s *ScheduledTaskService) Delete(ctx context.Context, actor *domain.User, id string) error {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return err
	}
	return s.store.DeleteTask(ctx, id, actor.ID)
}
func (s *ScheduledTaskService) RunNow(ctx context.Context, actor *domain.User, id string) (*domain.ScheduledTaskRun, error) {
	t, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	r, err := s.store.BeginTaskRun(ctx, t.ID, time.Now().UTC())
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, httpx.NewError(http.StatusConflict, "task_running", "This task already has a run in progress.")
		}
		return nil, err
	}
	go s.execute(r, t)
	return r, nil
}
func (s *ScheduledTaskService) execute(r *domain.ScheduledTaskRun, t *domain.ScheduledTask) {
	ctx, cancel := context.WithTimeout(s.root, 10*time.Minute)
	defer cancel()
	conversationID := ""
	result := ""
	failure := ""
	defer func() {
		if p := recover(); p != nil {
			failure = fmt.Sprintf("Run interrupted: %v", p)
		}
		// A completed turn remains in the conversation even when a task is deleted.
		finishCtx, finishCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer finishCancel()
		if err := s.store.FinishTaskRun(finishCtx, r.ID, conversationID, result, failure); err != nil {
			slog.Error("finish scheduled task", "task_id", t.ID, "error", err)
		}
	}()
	actor, err := s.users.Get(ctx, t.OwnerID)
	if err != nil || actor.Status != domain.StatusActive {
		failure = "Task owner is not active"
		return
	}
	input := conversations.CreateConversationInput{Title: t.Name, AgentID: t.AgentID, ProviderID: t.ProviderID, ModelID: t.ModelID, ContextWindow: t.ContextWindow,
		ReasoningEffort: t.ReasoningEffort, SystemPrompt: t.SystemPrompt, GroupID: t.GroupID}
	conversation, err := s.conversations.Create(ctx, actor, input, "zh")
	if err != nil {
		failure = err.Error()
		return
	}
	conversationID = conversation.ID
	if err = s.store.TaskRunConversation(ctx, r.ID, conversationID); err != nil {
		failure = err.Error()
		return
	}
	if err = s.conversations.DisableAsks(ctx, actor, conversationID); err != nil {
		failure = err.Error()
		return
	}
	for _, key := range t.PresetKeys {
		if _, _, err = s.conversations.Install(ctx, actor, conversationID, key); err != nil {
			failure = "Preset " + key + ": " + err.Error()
			return
		}
	}
	result, err = s.conversations.RunUnattended(ctx, actor, conversationID, t.Prompt, "zh")
	if err != nil {
		failure = err.Error()
	}
}
func (s *ScheduledTaskService) Start() {
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		slots := make(chan struct{}, 4)
		for {
			if err := s.store.ExpireTaskRuns(s.root); err != nil {
				slog.Warn("expire interrupted tasks", "error", err)
			}
			for len(slots) < cap(slots) {
				run, task, err := s.store.ClaimDue(s.root, time.Now(), func(t *domain.ScheduledTask) (time.Time, error) {
					return nextScheduledTime(time.Now(), t)
				})
				if err != nil {
					slog.Error("claim scheduled task", "error", err)
					break
				}
				if run == nil {
					break
				}
				slots <- struct{}{}
				go func() { defer func() { <-slots }(); s.execute(run, task) }()
			}
			select {
			case <-s.root.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
