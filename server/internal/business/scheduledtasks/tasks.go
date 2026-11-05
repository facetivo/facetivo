package scheduledtasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/agents"
	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/messagepush"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/robfig/cron/v3"
)

type ScheduledTaskInput struct {
	Name              string `json:"name"`
	Prompt            string `json:"prompt"`
	AgentID           string `json:"agentId"`
	NotifyConnectorID string `json:"notifyConnectorId"`
	NotifyChatType    string `json:"notifyChatType"`
	NotifyChatID      string `json:"notifyChatId"`
	Timezone          string `json:"timezone"`
	Hour              int    `json:"hour"`
	Minute            int    `json:"minute"`
	Weekdays          []int  `json:"weekdays"`
	CronExpression    string `json:"cronExpression"`
	Enabled           *bool  `json:"enabled"`
}

type ScheduledTaskService struct {
	store      *Repo
	connectors *connectors.Repo
	users      *accounts.UserService
	agents     *agents.Service
	threads    *conversations.Service
	pushes     *messagepush.Service
	root       context.Context
}

func New(root context.Context, repo *Repo, connectorRepo *connectors.Repo, users *accounts.UserService,
	agents *agents.Service, threads *conversations.Service, pushes *messagepush.Service) *ScheduledTaskService {
	return &ScheduledTaskService{store: repo, connectors: connectorRepo, users: users, agents: agents,
		threads: threads, pushes: pushes, root: root}
}

// NextTaskTime uses the user's IANA zone and local wall clock. DST gaps are
// skipped rather than silently running at a different hour.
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

// nextScheduledTime prefers a five-field Cron expression in the task's own time
// zone; without one it falls back to the weekday wall-clock schedule. On a
// fall-back DST day the same local hour occurs twice, so repeated slots within
// that hour are skipped rather than running the task twice.
func nextScheduledTime(after time.Time, t *domain.ScheduledTask) (time.Time, error) {
	if t.CronExpression == "" {
		next := NextTaskTime(after, t.Timezone, t.Hour, t.Minute, t.Weekdays)
		if next.IsZero() {
			return time.Time{}, errors.New("no next run for weekday schedule")
		}
		return next, nil
	}
	if len(t.CronExpression) > 256 || len(strings.Fields(t.CronExpression)) != 5 {
		return time.Time{}, errors.New("Cron must have five fields: minute hour day month weekday")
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
	for !next.IsZero() && next.Before(localAfter.AddDate(0, 0, 1)) {
		localNext := next.In(loc)
		if localNext.Year() != localAfter.Year() || localNext.YearDay() != localAfter.YearDay() ||
			localNext.Hour()*60+localNext.Minute() > localAfter.Hour()*60+localAfter.Minute() {
			break
		}
		next = schedule.Next(next)
	}
	if next.IsZero() {
		return time.Time{}, errors.New("Cron expression has no upcoming run")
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
	return s.store.TaskRuns(ctx, id, actor.ID)
}

// Save validates the whole chain before storing anything: the agent that runs,
// the connector that sends, and the destination that connector has approved.
func (s *ScheduledTaskService) Save(ctx context.Context, actor *domain.User, id string, input ScheduledTaskInput) (*domain.ScheduledTask, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return nil, httpx.ValidationError(map[string]string{"name": "A task name is required and must be at most 100 characters"})
	}
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" || utf8.RuneCountInString(prompt) > 4000 {
		return nil, httpx.ValidationError(map[string]string{"prompt": "A prompt is required and must be at most 4000 characters"})
	}
	if input.AgentID == "" {
		return nil, httpx.ValidationError(map[string]string{"agentId": "Choose an agent to run this task"})
	}
	if _, err := s.agents.Get(ctx, actor, input.AgentID); err != nil {
		return nil, httpx.ValidationError(map[string]string{"agentId": "Choose an agent to run this task"})
	}
	if input.Timezone == "" {
		input.Timezone = "Asia/Shanghai"
	}
	if _, err := time.LoadLocation(input.Timezone); err != nil {
		return nil, httpx.ValidationError(map[string]string{"timezone": "Invalid time zone"})
	}
	input.CronExpression = strings.TrimSpace(input.CronExpression)
	if input.CronExpression != "" {
		if _, err := nextScheduledTime(time.Now(), &domain.ScheduledTask{
			CronExpression: input.CronExpression, Timezone: input.Timezone,
		}); err != nil {
			return nil, httpx.ValidationError(map[string]string{"cronExpression": err.Error()})
		}
		if len(input.Weekdays) == 0 {
			input.Weekdays = []int{0, 1, 2, 3, 4, 5, 6}
		}
	}
	if input.Hour < 0 || input.Hour > 23 || input.Minute < 0 || input.Minute > 59 ||
		(input.CronExpression == "" && len(input.Weekdays) == 0) {
		return nil, httpx.ValidationError(map[string]string{"weekdays": "Choose a valid local time and at least one weekday"})
	}
	for _, day := range input.Weekdays {
		if day < 0 || day > 6 {
			return nil, httpx.ValidationError(map[string]string{"weekdays": "Choose a valid local time and at least one weekday"})
		}
	}
	if input.NotifyConnectorID == "" {
		return nil, httpx.ValidationError(map[string]string{"notifyConnectorId": "Choose a connector to send the result"})
	}
	c, err := s.connectors.Connector(ctx, input.NotifyConnectorID, actor.ID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ValidationError(map[string]string{"notifyConnectorId": "Choose a connector to send the result"})
	}
	if err != nil {
		return nil, err
	}
	if !c.Enabled {
		return nil, httpx.ValidationError(map[string]string{"notifyConnectorId": "The connector is disabled"})
	}
	chatType, chatID := input.NotifyChatType, input.NotifyChatID
	if c.Kind != "wecom" {
		chatType, chatID = "webhook", ""
	} else {
		if (chatType != "single" && chatType != "group") || chatID == "" {
			return nil, httpx.ValidationError(map[string]string{"notifyChatId": "Choose a chat to send the result to"})
		}
		known, err := s.connectors.KnownDestination(ctx, c.ID, chatType, chatID)
		if err != nil {
			return nil, err
		}
		if !known || !connectorAllows(c, chatType, chatID) {
			return nil, httpx.ValidationError(map[string]string{"notifyChatId": "Choose a chat to send the result to"})
		}
	}
	enabled := input.Enabled == nil || *input.Enabled
	task := domain.ScheduledTask{
		ID: id, OwnerID: actor.ID, Name: name, Prompt: prompt, AgentID: input.AgentID,
		NotifyConnectorID: c.ID, NotifyChatType: chatType, NotifyChatID: chatID,
		Timezone: input.Timezone, Hour: input.Hour, Minute: input.Minute,
		Weekdays: input.Weekdays, CronExpression: input.CronExpression, Enabled: enabled,
	}
	next, err := nextScheduledTime(time.Now(), &task)
	if err != nil {
		return nil, httpx.ValidationError(map[string]string{"schedule": err.Error()})
	}
	if enabled {
		task.NextRunAt = &next
	}
	if err := s.store.SaveTask(ctx, task); err != nil {
		return nil, err
	}
	return s.store.Task(ctx, task.ID, actor.ID)
}

func connectorAllows(c *domain.Connector, chatType, chatID string) bool {
	if c.IM == nil {
		return false
	}
	allowed := c.IM.AllowedUsers
	if chatType == "group" {
		allowed = c.IM.AllowedChats
	}
	if len(allowed) == 0 {
		return true
	}
	for _, item := range allowed {
		if item == chatID {
			return true
		}
	}
	return false
}

func (s *ScheduledTaskService) Delete(ctx context.Context, actor *domain.User, id string) error {
	if err := s.store.DeleteTask(ctx, id, actor.ID); errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	} else {
		return err
	}
}

// RunNow starts the same execution as the scheduler, for checking a task
// without waiting for its slot.
func (s *ScheduledTaskService) RunNow(ctx context.Context, actor *domain.User, id string) (*domain.ScheduledTaskRun, error) {
	t, err := s.store.Task(ctx, id, actor.ID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	run, err := s.store.BeginTaskRun(ctx, *t, time.Now().UTC())
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return nil, httpx.ValidationError(map[string]string{"run": "A run is already in progress"})
		}
		return nil, err
	}
	go s.execute(*run, *t)
	return run, nil
}

// execute runs one unattended turn and hands its result to the push queue.
// The connector is only called through messagepush, never written to directly.
func (s *ScheduledTaskService) execute(run domain.ScheduledTaskRun, t domain.ScheduledTask) {
	ctx, cancel := context.WithTimeout(s.root, 10*time.Minute)
	defer cancel()
	var result, conversationID, failure string
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("scheduled run panic", "task_id", t.ID, "run_id", run.ID, "panic", rec)
			failure = fmt.Sprintf("%v", rec)
		}
		writeCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := s.store.FinishTaskRun(writeCtx, run.ID, conversationID, result, failure); err != nil {
			slog.Error("finish scheduled run", "run_id", run.ID, "error", err)
		} else if failure == "" && result != "" && run.DeliveryConnectorID != "" {
			err := s.pushes.Push(writeCtx, messagepush.PushInput{
				ID: run.ID, ConnectorID: run.DeliveryConnectorID,
				Title: t.Name, Content: result,
				ChatType: run.DeliveryChatType, ChatID: run.DeliveryChatID,
			})
			if err != nil {
				slog.Error("queue scheduled result", "run_id", run.ID, "error", err)
			}
		}
	}()
	actor, err := s.users.Get(ctx, t.OwnerID)
	if err != nil {
		failure = err.Error()
		return
	}
	if actor.Status != domain.StatusActive {
		failure = "Task owner is not active"
		return
	}
	conv, err := s.threads.Create(ctx, actor,
		conversations.CreateConversationInput{AgentID: t.AgentID, Title: t.Name}, "zh")
	if err != nil {
		failure = err.Error()
		return
	}
	conversationID = conv.ID
	if err := s.store.TaskRunConversation(ctx, run.ID, conv.ID); err != nil {
		slog.Warn("record scheduled conversation", "run_id", run.ID, "error", err)
	}
	if err := s.threads.DisableAsks(ctx, actor, conv.ID); err != nil {
		failure = err.Error()
		return
	}
	result, err = s.threads.RunUnattended(ctx, actor, conv.ID, t.Prompt, "zh")
	if err != nil {
		failure, result = err.Error(), ""
		return
	}
	if result == "" {
		failure = "The agent produced no reply"
	}
}

func (s *ScheduledTaskService) Start() {
	go func() {
		if err := s.store.ExpireTaskRuns(s.root); err != nil {
			slog.Warn("expire interrupted runs", "error", err)
		}
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-s.root.Done():
				return
			case <-ticker.C:
			}
			run, task, err := s.store.ClaimDue(s.root, time.Now().UTC(), func(t *domain.ScheduledTask) (time.Time, error) {
				return nextScheduledTime(time.Now().UTC(), t)
			})
			if err != nil {
				slog.Warn("claim scheduled task", "error", err)
				continue
			}
			if run == nil {
				continue
			}
			go s.execute(*run, *task)
		}
	}()
}
