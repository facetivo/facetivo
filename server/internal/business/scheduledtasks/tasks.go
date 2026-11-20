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
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/robfig/cron/v3"
)

type ScheduledTaskInput struct {
	Name             string  `json:"name"`
	Prompt           string  `json:"prompt"`
	AgentID          string  `json:"agentId"`
	ConversationID   *string `json:"conversationId"`
	Timezone         string  `json:"timezone"`
	Hour             int     `json:"hour"`
	Minute           int     `json:"minute"`
	Weekdays         []int   `json:"weekdays"`
	CronExpression   string  `json:"cronExpression"`
	ConversationMode string  `json:"conversationMode"`
	Enabled          *bool   `json:"enabled"`
}

type ScheduledTaskService struct {
	store   *Repo
	users   *accounts.UserService
	agents  *agents.Service
	threads *conversations.Service
	root    context.Context
}

func New(root context.Context, repo *Repo, users *accounts.UserService,
	agents *agents.Service, threads *conversations.Service) *ScheduledTaskService {
	return &ScheduledTaskService{store: repo, users: users, agents: agents,
		threads: threads, root: root}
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

// Save validates the whole chain before storing anything. A task either names
// an agent to start its conversations, or points at a conversation that already
// exists; in the second case the conversation supplies the model and the agent,
// so the task itself needs neither.
func (s *ScheduledTaskService) Save(ctx context.Context, actor *domain.User, id string, input ScheduledTaskInput) (*domain.ScheduledTask, error) {
	var current *domain.ScheduledTask
	if id != "" {
		var err error
		current, err = s.store.Task(ctx, id, actor.ID)
		if errors.Is(err, platformdb.ErrNotFound) {
			return nil, httpx.ErrNotFound
		}
		if err != nil {
			return nil, err
		}
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return nil, httpx.ValidationError(map[string]string{"name": "A task name is required and must be at most 100 characters"})
	}
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" || utf8.RuneCountInString(prompt) > 4000 {
		return nil, httpx.ValidationError(map[string]string{"prompt": "A prompt is required and must be at most 4000 characters"})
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
	mode := strings.TrimSpace(input.ConversationMode)
	if mode == "" {
		// An older client that does not send the mode keeps the task's current one.
		mode = domain.ScheduledConversationNew
		if current != nil {
			mode = current.ConversationMode
		}
	}
	if mode != domain.ScheduledConversationNew && mode != domain.ScheduledConversationReuse {
		return nil, httpx.ValidationError(map[string]string{"conversationMode": "Choose whether each run starts a new conversation or reuses one"})
	}
	conversationID := ""
	if current != nil {
		conversationID = current.ConversationID
	}
	if input.ConversationID != nil {
		conversationID = strings.TrimSpace(*input.ConversationID)
	}
	// A run that starts fresh each time has no thread to point at.
	if mode == domain.ScheduledConversationNew {
		conversationID = ""
	}
	agentID := strings.TrimSpace(input.AgentID)
	if agentID == "" && current != nil {
		agentID = current.AgentID
	}
	// A bound conversation is the configuration: its agent, model and channel
	// bindings are already pinned. The task follows it rather than re-deciding.
	var bound *domain.Conversation
	if conversationID != "" {
		var err error
		bound, err = s.threads.Get(ctx, actor, conversationID)
		if err != nil {
			return nil, httpx.ValidationError(map[string]string{"conversationId": "Choose a conversation you can open"})
		}
		agentID = bound.AgentID
	}
	if bound == nil {
		if agentID == "" {
			return nil, httpx.ValidationError(map[string]string{"agentId": "Choose an agent to run this task"})
		}
		if _, err := s.agents.Get(ctx, actor, agentID); err != nil {
			return nil, httpx.ValidationError(map[string]string{"agentId": "Choose an agent to run this task"})
		}
	}
	enabled := input.Enabled == nil || *input.Enabled
	if id == "" {
		id = platformdb.NewID()
	}
	task := domain.ScheduledTask{
		ID: id, OwnerID: actor.ID, Name: name, Prompt: prompt, AgentID: agentID,
		Timezone: input.Timezone, Hour: input.Hour, Minute: input.Minute,
		Weekdays: input.Weekdays, CronExpression: input.CronExpression,
		ConversationMode: mode, ConversationID: conversationID, Enabled: enabled,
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

func (s *ScheduledTaskService) Delete(ctx context.Context, actor *domain.User, id string) error {
	if err := s.store.DeleteTask(ctx, id, actor.ID); errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	} else {
		return err
	}
}

// ResetConversation drops the thread a reuse task has been writing to. The next
// run starts a fresh one; earlier runs keep their own conversation id.
func (s *ScheduledTaskService) ResetConversation(ctx context.Context, actor *domain.User, id string) (*domain.ScheduledTask, error) {
	task, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if task.AgentID == "" {
		return nil, httpx.NewError(409, "conversation_bound",
			"This task runs a conversation it did not create; choose another conversation instead of resetting it.")
	}
	if err := s.store.ClearTaskConversation(ctx, id, actor.ID); err != nil {
		if errors.Is(err, platformdb.ErrNotFound) {
			return nil, httpx.ErrNotFound
		}
		return nil, err
	}
	return s.Get(ctx, actor, id)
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

// conversationFor resolves the thread a run answers in. A reuse task creates its
// thread once and keeps the pointer; a missing thread (deleted by its owner) is
// recreated on the next run rather than failing it.
func (s *ScheduledTaskService) conversationFor(ctx context.Context, actor *domain.User, t domain.ScheduledTask) (string, error) {
	if t.ConversationMode == domain.ScheduledConversationReuse && t.ConversationID != "" {
		if _, err := s.threads.Get(ctx, actor, t.ConversationID); err == nil {
			return t.ConversationID, nil
		} else if !errors.Is(err, httpx.ErrNotFound) {
			return "", err
		}
		// A task that was bound to somebody's conversation must not silently
		// replace it: that thread was the reason the task existed.
		if t.AgentID == "" {
			return "", errors.New("the conversation this task was bound to no longer exists; choose another conversation")
		}
		slog.Warn("scheduled task conversation is gone; starting another",
			"task_id", t.ID, "conversation_id", t.ConversationID)
		// The pointer is stale, not empty. Clearing it is what lets the new
		// thread be recorded below instead of every run starting another one.
		if err := s.store.ClearTaskConversation(ctx, t.ID, t.OwnerID); err != nil {
			slog.Warn("clear gone scheduled conversation", "task_id", t.ID, "error", err)
		}
	}
	if t.AgentID == "" {
		return "", errors.New("this task has no conversation and no agent to start one")
	}
	conv, err := s.threads.Create(ctx, actor,
		conversations.CreateConversationInput{AgentID: t.AgentID, Title: t.Name}, "zh")
	if err != nil {
		return "", err
	}
	if t.ConversationMode == domain.ScheduledConversationReuse {
		if err := s.store.SetTaskConversation(ctx, t.ID, t.OwnerID, conv.ID); err != nil {
			slog.Warn("record scheduled task conversation", "task_id", t.ID, "error", err)
		}
	}
	return conv.ID, nil
}

// execute runs one unattended turn. Channels bound to the conversation give the
// agent a way to send; the scheduler does not push the final answer on its behalf.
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
	cid, err := s.conversationFor(ctx, actor, t)
	if err != nil {
		failure = err.Error()
		return
	}
	conversationID = cid
	if err := s.store.TaskRunConversation(ctx, run.ID, cid); err != nil {
		slog.Warn("record scheduled conversation", "run_id", run.ID, "error", err)
	}
	if err := s.threads.DisableAsks(ctx, actor, cid); err != nil {
		failure = err.Error()
		return
	}
	result, err = s.threads.RunUnattended(ctx, actor, cid, t.Prompt, "zh")
	if err != nil {
		failure, result = err.Error(), ""
		return
	}
	if result == "" {
		failure = "The run produced no reply"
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
