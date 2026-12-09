package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/reminders"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/schedule"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/google/uuid"
)

func weComConversationTools(service *reminders.Service, conns *connectors.ConnectorService, peer connectors.WeComConversationPeer,
	authorize func(context.Context) error) []tooling.Tool {
	currentOrigin := func(ctx context.Context, task string) (reminders.Reminder, error) {
		runtime, hasRuntime := tooling.RuntimeFrom(ctx)
		lease, hasLease := platformdb.LeaseOf(ctx)
		if !hasRuntime || !hasLease || runtime.Actor == nil || runtime.Actor.ID != peer.ActorID ||
			runtime.AgentID != peer.AgentID || runtime.GroupID != peer.GroupID || runtime.ToolCallID == "" {
			return reminders.Reminder{}, httpx.ErrForbidden
		}
		if err := authorize(ctx); err != nil {
			return reminders.Reminder{}, err
		}
		return reminders.Reminder{ConversationID: runtime.ConversationID, OriginTurnID: lease.ID,
			ToolCallID: runtime.ToolCallID, Task: task, Locale: runtime.Locale}, nil
	}
	tools := []tooling.Tool{reminders.NewReminderTool(time.Now, func(ctx context.Context, due time.Time, task string) (reminders.Reminder, error) {
		origin, err := currentOrigin(ctx, task)
		if err != nil {
			return reminders.Reminder{}, err
		}
		origin.DueAt = due
		return conns.ScheduleInWeComConversation(ctx, service, peer, origin)
	})}
	if peer.ChatType == "group" {
		create := reminders.NewRoutineTool(time.Now, func(ctx context.Context, spec schedule.Spec, task string) (string, error) {
			origin, err := currentOrigin(ctx, task)
			if err != nil {
				return "", err
			}
			return conns.ProposeRoutineInWeComConversation(ctx, service, peer, origin, spec)
		}, func(id string) string { return "/facetivo routine confirm " + id })
		list := reminders.NewListRoutinesTool(func(ctx context.Context) ([]reminders.Routine, error) {
			if err := authorize(ctx); err != nil {
				return nil, err
			}
			return conns.ListRoutinesInWeComConversation(ctx, service, peer)
		})
		edit := reminders.NewRoutineEditTool(func(ctx context.Context, routineID, task string) (reminders.RoutineEdit, error) {
			origin, err := currentOrigin(ctx, task)
			if err != nil {
				return reminders.RoutineEdit{}, err
			}
			return conns.ProposeRoutineEditInWeComConversation(ctx, service, peer, origin, routineID)
		}, func(id string) string { return "/facetivo routine confirm-edit " + id })
		tools = append(tools, create, list, edit)
	}
	return tools
}

type wecomRoutineCommand struct {
	action string
	id     string
}

// Parse only the authenticated callback text. Quoted messages and model output never reach this parser.
func parseWeComRoutineCommand(content string) (wecomRoutineCommand, bool) {
	args := strings.Fields(content)
	if len(args) < 2 || args[0] != "/facetivo" || args[1] != "routine" {
		return wecomRoutineCommand{}, false
	}
	if len(args) == 3 && args[2] == "list" {
		return wecomRoutineCommand{action: "list"}, true
	}
	if len(args) == 4 {
		switch args[2] {
		case "confirm", "confirm-edit", "pause", "resume", "cancel":
			if id, err := uuid.Parse(args[3]); err == nil && id.String() == args[3] {
				return wecomRoutineCommand{action: args[2], id: args[3]}, true
			}
		}
	}
	return wecomRoutineCommand{}, true
}

func replyWeComRoutineCommand(ctx context.Context, service *reminders.Service, conns *connectors.ConnectorService,
	peer connectors.WeComConversationPeer, cmd wecomRoutineCommand, reply connectors.Reply) error {
	const usage = "发送 `/facetivo routine list` 查看你在本群发起的例行任务。可以直接告诉机器人要修改哪个任务及新内容。管理命令有 `confirm`、`confirm-edit`、`pause`、`resume` 和 `cancel`。"
	var body string
	var err error
	switch cmd.action {
	case "":
		body = usage
	case "list":
		var items []reminders.Routine
		items, err = conns.ListRoutinesInWeComConversation(ctx, service, peer)
		if err == nil {
			if len(items) == 0 {
				body = "你在本群还没有例行任务。"
			} else {
				lines := []string{"你在本群发起的例行任务"}
				for _, item := range items {
					lines = append(lines, formatWeComRoutine(item))
				}
				body = strings.Join(lines, "\n\n") + "\n\n" + usage
			}
		}
	default:
		var item reminders.Routine
		item, err = conns.ManageRoutineInWeComConversation(ctx, service, peer, cmd.action, cmd.id)
		if err == nil {
			body = formatWeComRoutine(item)
			if cmd.action == "confirm-edit" {
				body = "已更新任务内容\n" + body
			}
		}
	}
	if err != nil {
		var apiErr *httpx.Error
		if errors.Is(err, httpx.ErrNotFound) || errors.Is(err, httpx.ErrForbidden) ||
			(errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500) {
			body = "该任务不可操作，可能已过期或状态已变化。发送 `/facetivo routine list` 查看你在本群的任务。"
		} else {
			return err
		}
	}
	if err := reply(ctx, body, true); err != nil {
		// The command has already been applied. Retrying it by ID is safe.
		slog.WarnContext(ctx, "WeCom routine command reply failed", "connector_id", peer.ConnectorID, "error", err)
	}
	return nil
}

func formatWeComRoutine(r reminders.Routine) string {
	status := map[string]string{
		"pending_confirmation": "待确认", "active": "已启用", "paused": "已暂停", "canceled": "已取消", "expired": "已过期",
	}[r.Status]
	words := []rune(strings.Join(strings.Fields(r.Task), " "))
	if len(words) > 100 {
		words = append(words[:100], '…')
	}
	task := strings.NewReplacer("`", "'", "<", "‹", ">", "›").Replace(string(words))
	message := fmt.Sprintf("%s `%s`\n任务 ID `%s`", status, task, r.ID)
	if r.Status == "pending_confirmation" {
		message += "\n确认命令 `/facetivo routine confirm " + r.ID + "`"
	}
	if r.NextAt != nil {
		if location, err := time.LoadLocation(r.Schedule.Timezone); err == nil {
			message += "\n下次运行 " + r.NextAt.In(location).Format("2006-01-02 15:04") + " " + r.Schedule.Timezone
		}
	}
	return message
}
