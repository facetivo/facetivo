package connectors

import (
	"context"
	"fmt"
	"log/slog"
	"time"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/google/uuid"
)

func limitWecomPush(text string) string {
	const maxBytes = 4000
	const suffix = "\n\n[内容已截断，完整结果请在工作台查看]"
	if len(text) <= maxBytes {
		return text
	}
	text = text[:maxBytes-len(suffix)]
	for !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}
	return text + suffix
}

// Only the holder of the connector's WebSocket lease runs this worker. A failed
// or unacknowledged send stays in the database for retry after reconnect. An ACK
// lost after WeCom accepted the message can result in a duplicate delivery.
func (s *IMConnectorService) deliverPending(ctx context.Context, c domain.IMConnector, w *wecomSocket, done <-chan struct{}) {
	ticker := time.NewTicker(4 * time.Second) // at most 15/minute and 900/hour per connector
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-ticker.C:
		}
		delivery, err := s.store.ClaimDelivery(ctx, c.ID)
		if err != nil {
			slog.Warn("claim WeCom delivery", "connector_id", c.ID, "error", err)
			continue
		}
		if delivery == nil {
			continue
		}
		chatType := 1
		if delivery.ChatType == "group" {
			chatType = 2
		}
		content := limitWecomPush(fmt.Sprintf("**%s**\n\n%s", delivery.TaskName, delivery.Content))
		body := map[string]any{
			"chatid": delivery.ChatID, "chat_type": chatType,
			"msgtype": "markdown", "markdown": map[string]string{"content": content},
		}
		err = w.send(ctx, "aibot_send_msg", uuid.NewString(), body, true)
		finishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err == nil {
			err = s.store.FinishDelivery(finishCtx, delivery.RunID, delivery.Attempt)
		} else {
			if recordErr := s.store.FailDelivery(finishCtx, delivery.RunID, delivery.Attempt, err.Error()); recordErr != nil {
				slog.Error("record WeCom delivery failure", "run_id", delivery.RunID, "error", recordErr)
			}
			slog.Warn("WeCom scheduled delivery failed", "run_id", delivery.RunID, "attempt", delivery.Attempt, "error", err)
		}
		cancel()
		if err != nil && ctx.Err() != nil {
			return
		}
	}
}
