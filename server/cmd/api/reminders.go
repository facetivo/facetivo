package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/reminders"
)

func newConversationReminders(db *sql.DB, threads *conversations.Service) *reminders.Service {
	service := reminders.New(db,
		func(ctx context.Context, in reminders.Reminder) (string, error) {
			id, err := threads.SubmitReminder(ctx, conversations.ReminderTurn{
				ID: in.ID, ConversationID: in.ConversationID, Task: in.Task, Locale: in.Locale,
			})
			if errors.Is(err, conversations.ErrIntegrationBusy) {
				return "", reminders.ErrConversationBusy
			}
			return id, err
		},
		func(ctx context.Context, in reminders.Reminder) (bool, error) {
			return threads.ReminderFinished(ctx, in.ID, in.TurnID)
		})
	threads.WithReminderAuthorization(service.AuthorizeConversation)
	return service
}
