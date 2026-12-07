package connectors

import (
	"context"
	"log/slog"
	"strings"
	"sync"

	"github.com/facetivo/facetivo/server/internal/domain"
)

type wecomPeer struct {
	chatType, chatID string
}

type wecomCallback struct {
	reqID string
	msg   wecomMessage
}

// A worker drains each chat's callbacks in wire order. The read loop stays
// available for acknowledgements while the database or model is busy.
type wecomInbox struct {
	service   *ConnectorService
	connector domain.Connector
	socket    *wecomSocket
	mu        sync.Mutex
	pending   map[wecomPeer][]wecomCallback
}

func (i *wecomInbox) accept(ctx context.Context, frame wecomFrame) {
	body, ok := frame.Body.(map[string]any)
	if !ok || frame.Headers.ReqID == "" {
		i.debugCallback(ctx, "invalid_frame")
		return
	}
	if body["compat_info"] != nil {
		i.debugCallback(ctx, "compatibility_callback")
		return
	}
	msg, err := parseWecomMessage(body)
	switch {
	case msg.MsgType != "text":
		i.debugCallback(ctx, "unsupported_message_type")
		return
	case err != nil || msg.MsgID == "" || strings.TrimSpace(msg.From.UserID) == "":
		i.debugCallback(ctx, "invalid_message")
		return
	case msg.BotID != i.connector.IM.BotID:
		i.debugCallback(ctx, "bot_id_mismatch")
		return
	}
	switch msg.ChatType {
	case "single":
		msg.ChatID = msg.From.UserID
	case "group":
		if msg.ChatID == "" {
			i.debugCallback(ctx, "missing_group_id")
			return
		}
	default:
		i.debugCallback(ctx, "unsupported_chat_type")
		return
	}
	key := wecomPeer{msg.ChatType, msg.ChatID}
	i.mu.Lock()
	_, running := i.pending[key]
	i.pending[key] = append(i.pending[key], wecomCallback{frame.Headers.ReqID, msg})
	i.mu.Unlock()
	if !running {
		go i.drain(ctx, key)
	}
}

func (i *wecomInbox) debugCallback(ctx context.Context, reason string) {
	slog.DebugContext(ctx, "WeCom callback ignored", "connector_id", i.connector.ID, "reason", reason)
}

func (i *wecomInbox) drain(ctx context.Context, key wecomPeer) {
	for {
		i.mu.Lock()
		queue := i.pending[key]
		if len(queue) == 0 || ctx.Err() != nil {
			delete(i.pending, key)
			i.mu.Unlock()
			return
		}
		next := queue[0]
		queue[0] = wecomCallback{}
		i.pending[key] = queue[1:]
		i.mu.Unlock()
		i.receive(ctx, next)
	}
}

func (i *wecomInbox) receive(ctx context.Context, callback wecomCallback) {
	msg := callback.msg
	c := i.connector
	// WeCom emits ordinary group callbacks when the bot is mentioned. Discover
	// the room even on an initial bare @mention so a manager can approve it.
	if err := i.service.store.RememberDestination(ctx, c.ID, c.UpdatedAt, msg.ChatType, msg.ChatID); err != nil {
		slog.Warn("remember WeCom destination", "connector_id", c.ID, "error", err)
		return
	}
	msg.Text.Content = strings.TrimSpace(msg.Text.Content)
	if msg.ChatType == "group" {
		if !containsIMID(c.IM.AllowedChats, msg.ChatID) {
			i.debugCallback(ctx, "group_not_allowed")
			return
		}
		msg.Text.Content = weComGroupText(msg.Text.Content)
	}
	if msg.Text.Content == "" && msg.QuotedContent == "" {
		i.debugCallback(ctx, "empty_message")
		return
	}
	first, err := i.service.store.RememberIMMessage(ctx, c.ID, msg.MsgID)
	if err != nil {
		slog.Warn("deduplicate WeCom callback", "connector_id", c.ID, "error", err)
		return
	}
	if first {
		slog.DebugContext(ctx, "WeCom callback accepted for dispatch", "connector_id", c.ID)
		i.service.dispatch(ctx, c, i.socket, callback.reqID, msg)
	}
}

// Quote payloads can include media download URLs and keys. Only pass their readable
// text and media types to a plain-text turn.
func weComQuotedContent(body map[string]any) string {
	quote, _ := body["quote"].(map[string]any)
	readText := func(item map[string]any, kind string) string {
		payload, _ := item[kind].(map[string]any)
		content, _ := payload["content"].(string)
		return strings.TrimSpace(content)
	}
	switch quote["msgtype"] {
	case "text":
		return readText(quote, "text")
	case "voice":
		return readText(quote, "voice")
	case "image":
		return "[图片]"
	case "file":
		return "[文件]"
	case "video":
		return "[视频]"
	case "mixed":
		mixed, _ := quote["mixed"].(map[string]any)
		items, _ := mixed["msg_item"].([]any)
		var parts []string
		for _, raw := range items {
			item, _ := raw.(map[string]any)
			switch item["msgtype"] {
			case "text":
				if content := readText(item, "text"); content != "" {
					parts = append(parts, content)
				}
			case "image":
				parts = append(parts, "[图片]")
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}
