package connectors

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

type wecomPeer struct {
	chatType, chatID string
}

type wecomCallback struct {
	reqID          string
	msg            wecomMessage
	cancelTurn     func(context.Context) (bool, error)
	registerCancel func(func(context.Context) (bool, error))
}

const wecomStopCommand = "/facetivo stop"

type wecomChatQueue struct {
	pending    []wecomCallback
	senderID   string
	cancelTurn func(context.Context) (bool, error)
}

// A worker drains each chat's callbacks in wire order. The read loop stays
// available for acknowledgements while the database or model is busy.
type wecomInbox struct {
	service   *ConnectorService
	connector domain.Connector
	socket    *wecomSocket
	mu        sync.Mutex
	chats     map[wecomPeer]*wecomChatQueue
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
		if strings.TrimSpace(msg.ChatID) == "" {
			i.debugCallback(ctx, "missing_group_id")
			return
		}
	default:
		i.debugCallback(ctx, "unsupported_chat_type")
		return
	}
	msg.Text.Content = strings.TrimSpace(msg.Text.Content)
	if msg.ChatType == "group" {
		msg.Text.Content = weComGroupText(msg.Text.Content)
	}
	callback := wecomCallback{reqID: frame.Headers.ReqID, msg: msg}
	key := wecomPeer{msg.ChatType, msg.ChatID}
	i.mu.Lock()
	chat := i.chats[key]
	if msg.Text.Content == wecomStopCommand {
		// Snapshot the callback here. Deduplication and authorization can take
		// time, and a stop arriving for one turn must never cancel the next one.
		if chat != nil && chat.senderID == msg.From.UserID {
			callback.cancelTurn = chat.cancelTurn
		}
		i.mu.Unlock()
		go func() {
			commandCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			i.receive(commandCtx, callback)
		}()
		return
	}
	if chat != nil {
		chat.pending = append(chat.pending, callback)
		i.mu.Unlock()
		return
	}
	chat = &wecomChatQueue{pending: []wecomCallback{callback}}
	i.chats[key] = chat
	i.mu.Unlock()
	go i.drain(ctx, key, chat)
}

func (i *wecomInbox) debugCallback(ctx context.Context, reason string) {
	slog.DebugContext(ctx, "WeCom callback ignored", "connector_id", i.connector.ID, "reason", reason)
}

func (i *wecomInbox) drain(ctx context.Context, key wecomPeer, chat *wecomChatQueue) {
	for {
		i.mu.Lock()
		queue := chat.pending
		if len(queue) == 0 || ctx.Err() != nil {
			delete(i.chats, key)
			i.mu.Unlock()
			return
		}
		next := queue[0]
		queue[0] = wecomCallback{}
		chat.pending = queue[1:]
		chat.senderID, chat.cancelTurn = next.msg.From.UserID, nil
		i.mu.Unlock()
		next.registerCancel = func(cancel func(context.Context) (bool, error)) {
			i.mu.Lock()
			chat.cancelTurn = cancel
			i.mu.Unlock()
		}
		i.receive(ctx, next)
	}
}

func (i *wecomInbox) receive(ctx context.Context, callback wecomCallback) {
	msg := callback.msg
	c := i.connector
	// Observe the original chat for explicit outbound bindings and future replies.
	if err := i.service.store.RememberDestination(ctx, c.ID, c.UpdatedAt, msg.ChatType, msg.ChatID); err != nil {
		slog.Warn("remember WeCom destination", "connector_id", c.ID, "error", err)
		return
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
		i.service.dispatch(ctx, c, i.socket, callback)
	}
}

func (s *ConnectorService) stopWeComTurn(ctx context.Context, in Inbound, cancelTurn func(context.Context) (bool, error), reply Reply) {
	if err := s.AuthorizeInbound(ctx, in); err != nil {
		return
	}
	response := "当前没有你发起的消息正在处理。"
	if cancelTurn != nil {
		stopped, err := cancelTurn(ctx)
		switch {
		case err != nil:
			slog.WarnContext(ctx, "cancel WeCom turn", "connector_id", in.ConnectorID, "error", err)
			response = "未能停止处理，请重新发送 /facetivo stop。"
		case stopped:
			response = "已请求停止处理当前消息。排队的消息会继续处理。"
		}
	}
	if err := reply(ctx, response, true); err != nil {
		slog.WarnContext(ctx, "reply to WeCom stop command", "connector_id", in.ConnectorID, "error", err)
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
