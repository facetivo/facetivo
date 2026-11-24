package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/business/agents"
	"github.com/facetivo/facetivo/server/internal/business/connectors/im"
	"github.com/facetivo/facetivo/server/internal/business/connectors/webhook"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const wecomSocketURL = "wss://openws.work.weixin.qq.com"

type ConnectorInput struct {
	Category   string             `json:"category"`
	Kind       string             `json:"kind"`
	Name       string             `json:"name"`
	Secret     string             `json:"secret"`
	WebhookURL string             `json:"webhookUrl"`
	Headers    *map[string]string `json:"headers"`
	IM         *IMConnectorInput  `json:"im"`
	Enabled    *bool              `json:"enabled"`
}

// IMConnectorInput is the IM category's settings on a create/update request.
type IMConnectorInput struct {
	BotID        string   `json:"botId"`
	AgentID      string   `json:"agentId"`
	AllowedUsers []string `json:"allowedUsers"`
	AllowedChats []string `json:"allowedChats"`
	MentionName  string   `json:"mentionName"`
}

// Message is what a caller asks a connector to deliver. The connector owns the
// address, the credential and its own wire format; callers supply only text.
type Message struct {
	Title    string
	Content  string
	ChatType string // "single" or "group" for an IM bot; webhook kinds ignore it
	ChatID   string
}

// Inbound is a text message a channel received, already checked for the sender,
// the approved group and duplicate callbacks.
type Inbound struct {
	ConnectorID string
	MsgID       string
	ReqID       string
	ChatType    string
	ChatID      string
	UserID      string
	Content     string
}

// Reply answers on the callback that delivered an inbound message.
type Reply func(ctx context.Context, content string) error

// MessageHandler decides what an inbound message means. It lives outside this
// package: the connector owns the channel, not the answer.
type MessageHandler func(ctx context.Context, m Inbound, reply Reply)

type runningConnector struct {
	updatedAt time.Time
	cancel    context.CancelFunc
}
type ConnectorService struct {
	store     *Repo
	agents    *agents.Service
	cipher    *secret.Cipher
	root      context.Context
	mu        sync.Mutex
	running   map[string]runningConnector
	sockets   map[string]*wecomSocket
	onMessage MessageHandler
}

func New(root context.Context, repo *Repo, agents *agents.Service, cipher *secret.Cipher) *ConnectorService {
	return &ConnectorService{store: repo, agents: agents, cipher: cipher, root: root,
		running: map[string]runningConnector{}, sockets: map[string]*wecomSocket{}}
}

// OnMessage registers the handler for inbound messages. Message push and bot
// answers are callers of this package: they receive messages here and send with
// Send, so neither needs a connection, a credential or a wire format of its own.
func (s *ConnectorService) OnMessage(h MessageHandler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onMessage = h
}

// Send delivers a message through a connector. Credentials, the live socket and
// the channel's wire format stay inside the connector.
func (s *ConnectorService) Send(ctx context.Context, connectorID string, m Message) error {
	c, err := s.store.EnabledConnector(ctx, connectorID)
	if err != nil {
		return err
	}
	sealed, err := s.store.ConnectorSecret(ctx, connectorID)
	if err != nil {
		return err
	}
	raw, err := s.cipher.Open(sealed)
	if err != nil {
		return err
	}
	defer func() {
		for i := range raw {
			raw[i] = 0
		}
	}()
	text := m.Content
	if m.Title != "" {
		text = "**" + m.Title + "**\n\n" + m.Content
	}
	switch c.Kind {
	case "wecom":
		s.mu.Lock()
		w := s.sockets[connectorID]
		s.mu.Unlock()
		if w == nil {
			return errors.New("connector is not connected")
		}
		chatType := 1
		if m.ChatType == "group" {
			chatType = 2
		}
		for _, content := range im.SplitWecomPush(text) {
			body := map[string]any{"chatid": m.ChatID, "chat_type": chatType,
				"msgtype": "markdown", "markdown": map[string]string{"content": content}}
			if err := w.send(ctx, "aibot_send_msg", uuid.NewString(), body, true); err != nil {
				return err
			}
		}
		return nil
	case "wecom_webhook":
		client := webhook.NewClient()
		for _, content := range im.SplitWecomPush(text) {
			if err := im.SendWebhookRequest(ctx, client, string(raw), content); err != nil {
				return err
			}
		}
		return nil
	case "custom_webhook":
		var credential webhook.Credential
		if err := json.Unmarshal(raw, &credential); err != nil {
			return err
		}
		return webhook.Send(ctx, webhook.NewClient(), credential, webhook.Payload{Title: m.Title, Content: m.Content})
	}
	return fmt.Errorf("unsupported connector kind %q", c.Kind)
}
func (s *ConnectorService) List(ctx context.Context, actor *domain.User) ([]domain.Connector, error) {
	items, err := s.store.Connectors(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		s.revealWebhookURL(ctx, &items[i])
	}
	return items, nil
}
func (s *ConnectorService) Get(ctx context.Context, actor *domain.User, id string) (*domain.Connector, error) {
	c, err := s.store.Connector(ctx, id, actor.ID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.revealWebhookURL(ctx, c)
	return c, nil
}

// revealWebhookURL reads the address back out of the sealed credential. A
// webhook URL is what a person configured and must be able to edit; hiding it
// behind a password field made the channel impossible to inspect. Custom
// webhook headers stay sealed: they are credentials, the URL is not.
func (s *ConnectorService) revealWebhookURL(ctx context.Context, c *domain.Connector) {
	if c.IM == nil || (c.Kind != "wecom_webhook" && c.Kind != "custom_webhook") {
		return
	}
	sealed, err := s.store.ConnectorSecret(ctx, c.ID)
	if err != nil || len(sealed) == 0 {
		return
	}
	raw, err := s.cipher.Open(sealed)
	if err != nil {
		slog.Warn("read webhook url", "connector_id", c.ID, "error", err)
		return
	}
	defer func() {
		for i := range raw {
			raw[i] = 0
		}
	}()
	if c.Kind == "custom_webhook" {
		var credential webhook.Credential
		if err := json.Unmarshal(raw, &credential); err != nil {
			return
		}
		c.IM.WebhookURL = credential.URL
		return
	}
	c.IM.WebhookURL = strings.TrimSpace(string(raw))
}
func (s *ConnectorService) Destinations(ctx context.Context, actor *domain.User, id string) ([]domain.IMDestination, error) {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return nil, err
	}
	return s.store.Destinations(ctx, id, actor.ID)
}
func (s *ConnectorService) Save(ctx context.Context, actor *domain.User, id string, in ConnectorInput) (*domain.Connector, error) {
	var prev *domain.Connector
	if id != "" {
		var err error
		prev, err = s.Get(ctx, actor, id)
		if err != nil {
			return nil, err
		}
	}
	if in.Category != "im" {
		return nil, httpx.ValidationError(map[string]string{"category": "Choose a supported connector category."})
	}
	if in.Kind != "wecom" && in.Kind != "wecom_webhook" && in.Kind != "custom_webhook" {
		return nil, httpx.ValidationError(map[string]string{"kind": "Choose a supported connection type."})
	}
	if prev != nil && (prev.Category != in.Category || prev.Kind != in.Kind) {
		return nil, httpx.ValidationError(map[string]string{"kind": "Connector category and type cannot be changed; create a new connection."})
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		return nil, httpx.ValidationError(map[string]string{"name": "Enter a connection name (up to 120 characters)."})
	}
	if in.IM == nil {
		in.IM = &IMConnectorInput{}
	}
	if in.Kind == "wecom_webhook" {
		in.WebhookURL = strings.TrimSpace(in.WebhookURL)
		if in.WebhookURL == "" && prev == nil {
			return nil, httpx.ValidationError(map[string]string{"webhookUrl": "Enter the WeCom group message push URL."})
		}
		if in.WebhookURL != "" && !im.ValidWecomWebhookURL(in.WebhookURL) {
			return nil, httpx.ValidationError(map[string]string{"webhookUrl": "Enter an HTTPS WeCom webhook/send URL containing only its key."})
		}
		var sealed []byte
		if in.WebhookURL != "" {
			var err error
			if sealed, err = s.cipher.Seal([]byte(in.WebhookURL)); err != nil {
				return nil, err
			}
		}
		return s.saveConnector(ctx, actor, prev, in, domain.Connector{Kind: "wecom_webhook", IM: &domain.IMConnector{SecretHint: "configured"}}, sealed)
	}
	if in.Kind == "custom_webhook" {
		return s.saveCustomWebhook(ctx, actor, prev, in)
	}
	in.IM.BotID = strings.TrimSpace(in.IM.BotID)
	in.IM.AgentID = strings.TrimSpace(in.IM.AgentID)
	fields := map[string]string{}
	if in.IM.BotID == "" {
		fields["botId"] = "Enter the Bot ID from WeCom."
	}
	if in.Secret == "" && prev == nil {
		fields["secret"] = "Enter the Bot Secret from WeCom."
	}
	if in.IM.AgentID == "" {
		fields["agentId"] = "Choose an agent."
	} else if _, err := s.agents.Get(ctx, actor, in.IM.AgentID); err != nil {
		return nil, err
	}
	allowed := []string{}
	seen := map[string]bool{}
	for _, value := range in.IM.AllowedUsers {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 128 {
			fields["allowedUsers"] = "Enter valid WeCom user IDs."
			continue
		}
		if !seen[value] {
			allowed = append(allowed, value)
			seen[value] = true
		}
	}
	if len(allowed) == 0 || len(allowed) > 100 {
		fields["allowedUsers"] = "Allow 1 to 100 WeCom user IDs; only these users may invoke your agent."
	}
	in.IM.MentionName = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(in.IM.MentionName), "@"))
	if len(in.IM.MentionName) > 100 {
		fields["mentionName"] = "Enter the bot's displayed group name (up to 100 bytes)."
	}
	chats := []string{}
	seenChats := map[string]bool{}
	for _, raw := range in.IM.AllowedChats {
		chat := strings.TrimSpace(raw)
		if chat == "" || len(chat) > 128 {
			fields["allowedChats"] = "Choose a valid group ID."
			continue
		}
		if seenChats[chat] {
			continue
		}
		seenChats[chat] = true
		chats = append(chats, chat)
		if prev != nil {
			known, err := s.store.KnownDestination(ctx, prev.ID, "group", chat)
			if err != nil {
				return nil, err
			}
			if !known {
				fields["allowedChats"] = "Only groups that already mentioned the bot can be approved."
			}
		} else {
			fields["allowedChats"] = "Connect the bot first, then approve observed groups."
		}
	}
	if len(chats) > 100 {
		fields["allowedChats"] = "Approve at most 100 groups."
	}
	if len(chats) > 0 && in.IM.MentionName == "" {
		fields["mentionName"] = "Enter the exact name members @ in WeCom groups."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	var sealed []byte
	hint := ""
	if prev != nil {
		hint = prev.IM.SecretHint
	}
	if in.Secret != "" {
		var err error
		sealed, err = s.cipher.Seal([]byte(in.Secret))
		if err != nil {
			return nil, err
		}
		hint = secret.Hint(in.Secret)
	}
	c := domain.Connector{Kind: "wecom", IM: &domain.IMConnector{BotID: in.IM.BotID, SecretHint: hint, AgentID: in.IM.AgentID,
		AllowedUsers: allowed, AllowedChats: chats, MentionName: in.IM.MentionName}}
	return s.saveConnector(ctx, actor, prev, in, c, sealed)
}

func (s *ConnectorService) saveConnector(ctx context.Context, actor *domain.User, prev *domain.Connector,
	in ConnectorInput, connector domain.Connector, sealed []byte) (*domain.Connector, error) {
	connector.ID = uuid.NewString()
	if prev != nil {
		connector.ID = prev.ID
	}
	connector.OwnerID, connector.Category, connector.Name = actor.ID, in.Category, in.Name
	connector.Enabled = in.Enabled == nil || *in.Enabled
	if connector.IM.AllowedUsers == nil {
		connector.IM.AllowedUsers = []string{}
	}
	if connector.IM.AllowedChats == nil {
		connector.IM.AllowedChats = []string{}
	}
	if err := s.store.SaveConnector(ctx, connector, sealed, prev == nil); err != nil {
		if strings.Contains(err.Error(), "im_connectors_bot_id_key") {
			return nil, httpx.ValidationError(map[string]string{"botId": "This Bot ID is already connected."})
		}
		return nil, err
	}
	s.sync(ctx)
	return s.Get(ctx, actor, connector.ID)
}
func (s *ConnectorService) Delete(ctx context.Context, actor *domain.User, id string) error {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return err
	}
	err := s.store.DeleteConnector(ctx, id, actor.ID)
	if err == nil {
		s.sync(ctx)
	}
	return err
}
func (s *ConnectorService) Start() {
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		prune := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		defer prune.Stop()
		s.sync(s.root)
		if err := s.store.PruneIMMessages(s.root); err != nil {
			slog.Warn("prune old WeCom callbacks", "error", err)
		}
		for {
			select {
			case <-s.root.Done():
				s.stopAll()
				return
			case <-ticker.C:
				s.sync(s.root)
			case <-prune.C:
				if err := s.store.PruneIMMessages(s.root); err != nil {
					slog.Warn("prune old WeCom callbacks", "error", err)
				}
			}
		}
	}()
}
func (s *ConnectorService) stopAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, c := range s.running {
		c.cancel()
		delete(s.running, id)
	}
}
func (s *ConnectorService) sync(ctx context.Context) {
	items, err := s.store.EnabledConnectors(ctx)
	if err != nil {
		slog.Error("sync IM connectors", "error", err)
		return
	}
	want := map[string]domain.Connector{}
	for _, item := range items {
		if item.Kind == "wecom" {
			want[item.ID] = item
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, r := range s.running {
		c, ok := want[id]
		if !ok || !c.UpdatedAt.Equal(r.updatedAt) {
			r.cancel()
			delete(s.running, id)
		}
	}
	for _, item := range want {
		if _, ok := s.running[item.ID]; ok {
			continue
		}
		runCtx, cancel := context.WithCancel(s.root)
		s.running[item.ID] = runningConnector{updatedAt: item.UpdatedAt, cancel: cancel}
		go s.serve(runCtx, item)
	}
}
func (s *ConnectorService) serve(ctx context.Context, c domain.Connector) {
	defer func() {
		s.mu.Lock()
		if current, exists := s.running[c.ID]; exists && current.updatedAt.Equal(c.UpdatedAt) {
			delete(s.running, c.ID)
		}
		s.mu.Unlock()
	}()
	release, ok, err := s.store.ConnectorLease(ctx, c.ID)
	if err != nil {
		slog.Error("IM connector lease", "id", c.ID, "error", err)
		return
	}
	if !ok {
		return
	}
	defer release()
	sealed, err := s.store.ConnectorSecret(ctx, c.ID)
	if err != nil {
		slog.Error("IM connector secret", "id", c.ID, "error", err)
		return
	}
	raw, err := s.cipher.Open(sealed)
	if err != nil {
		slog.Error("decrypt IM connector", "id", c.ID, "error", err)
		return
	}
	credential := string(raw)
	for i := range raw {
		raw[i] = 0
	}
	delay := time.Second
	for ctx.Err() == nil {
		_ = s.store.ConnectorStatus(ctx, c.ID, c.UpdatedAt, "connecting", "")
		err = s.connect(ctx, c, credential)
		if ctx.Err() != nil {
			break
		}
		reason := "Connection closed"
		if err != nil {
			reason = err.Error()
		}
		if len(reason) > 300 {
			reason = reason[:300]
		}
		_ = s.store.ConnectorStatus(ctx, c.ID, c.UpdatedAt, "error", reason)
		slog.Warn("IM connector disconnected", "id", c.ID, "error", reason)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if delay < 30*time.Second {
			delay *= 2
		}
	}
	// A newer configuration may already be connected. Do not overwrite its state.
}

type wecomFrame struct {
	Cmd     string `json:"cmd,omitempty"`
	Headers struct {
		ReqID string `json:"req_id"`
	} `json:"headers"`
	Body    any    `json:"body,omitempty"`
	ErrCode int    `json:"errcode,omitempty"`
	ErrMsg  string `json:"errmsg,omitempty"`
}
type wecomMessage struct {
	MsgID    string `json:"msgid"`
	BotID    string `json:"aibotid"`
	ChatType string `json:"chattype"`
	ChatID   string `json:"chatid"`
	From     struct {
		UserID string `json:"userid"`
	} `json:"from"`
	MsgType string `json:"msgtype"`
	Text    struct {
		Content string `json:"content"`
	} `json:"text"`
}
type wecomSocket struct {
	conn    *websocket.Conn
	write   sync.Mutex
	mu      sync.Mutex
	pending map[string]chan error
}

func (w *wecomSocket) send(ctx context.Context, cmd, reqID string, body any, ack bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	frame := wecomFrame{Cmd: cmd, Body: body}
	frame.Headers.ReqID = reqID
	var ch chan error
	if ack {
		ch = make(chan error, 1)
		w.mu.Lock()
		w.pending[reqID] = ch
		w.mu.Unlock()
		defer func() { w.mu.Lock(); delete(w.pending, reqID); w.mu.Unlock() }()
	}
	w.write.Lock()
	_ = w.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	err := w.conn.WriteJSON(frame)
	w.write.Unlock()
	if err != nil {
		return err
	}
	if !ack {
		return nil
	}
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case err = <-ch:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errors.New("WeCom acknowledgement timed out")
	}
}
func (w *wecomSocket) ack(frame wecomFrame) {
	w.mu.Lock()
	ch := w.pending[frame.Headers.ReqID]
	w.mu.Unlock()
	if ch == nil {
		return
	}
	var err error
	if frame.ErrCode != 0 {
		err = fmt.Errorf("WeCom error %d: %s", frame.ErrCode, frame.ErrMsg)
	}
	select {
	case ch <- err:
	default:
	}
}
func (s *ConnectorService) connect(ctx context.Context, c domain.Connector, botSecret string) error {
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, _, err := websocket.DefaultDialer.DialContext(dialCtx, wecomSocketURL, nil)
	if err != nil {
		return fmt.Errorf("connect WeCom: %w", err)
	}
	defer conn.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	conn.SetReadLimit(1 << 20)
	w := &wecomSocket{conn: conn, pending: map[string]chan error{}}
	s.mu.Lock()
	s.sockets[c.ID] = w
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.sockets[c.ID] == w {
			delete(s.sockets, c.ID)
		}
		s.mu.Unlock()
	}()
	authID := uuid.NewString()
	if err = w.send(ctx, "aibot_subscribe", authID, map[string]string{"bot_id": c.IM.BotID, "secret": botSecret}, false); err != nil {
		return err
	}
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	for {
		var frame wecomFrame
		if err = conn.ReadJSON(&frame); err != nil {
			return fmt.Errorf("subscribe: %w", err)
		}
		if frame.Headers.ReqID == authID {
			if frame.ErrCode != 0 {
				return fmt.Errorf("WeCom subscribe error %d: %s", frame.ErrCode, frame.ErrMsg)
			}
			break
		}
	}
	_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	_ = s.store.ConnectorStatus(ctx, c.ID, c.UpdatedAt, "connected", "")
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	go func() {
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if err := w.send(ctx, "ping", uuid.NewString(), nil, false); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()
	// One handler run per chat keeps its messages in order while other chats run in parallel.
	locks := map[string]*sync.Mutex{}
	for ctx.Err() == nil {
		var frame wecomFrame
		if err = conn.ReadJSON(&frame); err != nil {
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		if frame.Cmd != "aibot_msg_callback" {
			if frame.Cmd == "" {
				w.ack(frame)
			}
			if frame.Cmd == "aibot_event_callback" {
				continue
			}
			continue
		}
		body, ok := frame.Body.(map[string]any)
		if !ok {
			continue
		}
		msg, err := parseWecomMessage(body)
		if err != nil || msg.MsgType != "text" || msg.BotID != c.IM.BotID || msg.MsgID == "" || frame.Headers.ReqID == "" || msg.From.UserID == "" {
			continue
		}
		allowed := false
		for _, u := range c.IM.AllowedUsers {
			if u == msg.From.UserID {
				allowed = true
				break
			}
		}
		if !allowed {
			continue
		}
		peer := ""
		switch msg.ChatType {
		case "single":
			peer = msg.From.UserID
			msg.Text.Content = strings.TrimSpace(msg.Text.Content)
		case "group":
			peer = msg.ChatID
			question, ok := groupQuestion(msg.Text.Content, c.IM.MentionName)
			if !ok {
				continue
			}
			msg.Text.Content = question
		default:
			continue
		}
		if peer == "" || msg.Text.Content == "" {
			continue
		}
		if err := s.store.RememberDestination(ctx, c.ID, msg.ChatType, peer); err != nil {
			slog.Warn("remember WeCom destination", "connector_id", c.ID, "error", err)
			continue
		}
		if msg.ChatType == "group" && !containsIMID(c.IM.AllowedChats, peer) {
			continue
		}
		first, rememberErr := s.store.RememberIMMessage(ctx, c.ID, msg.MsgID)
		if rememberErr != nil {
			slog.Warn("deduplicate WeCom callback", "connector_id", c.ID, "error", rememberErr)
			continue
		}
		if !first {
			continue
		}
		threadKey := msg.ChatType + ":" + peer
		m := locks[threadKey]
		if m == nil {
			m = &sync.Mutex{}
			locks[threadKey] = m
		}
		if !m.TryLock() {
			go func(frame wecomFrame, msg wecomMessage) {
				body := map[string]any{"msgtype": "stream", "stream": map[string]any{"id": uuid.NewString(), "content": "上一条消息仍在处理中，请稍后再发。", "finish": true}}
				if err := w.send(ctx, "aibot_respond_msg", frame.Headers.ReqID, body, true); err != nil {
					s.releaseUnacknowledged(c.ID, msg.MsgID)
					slog.Warn("WeCom busy reply failed", "connector_id", c.ID, "error", err)
				}
			}(frame, msg)
			continue
		}
		go func(frame wecomFrame, msg wecomMessage, m *sync.Mutex, peer string) {
			defer m.Unlock()
			s.dispatch(ctx, c, w, frame, msg, peer)
		}(frame, msg, m, peer)
	}
	return ctx.Err()
}
func containsIMID(ids []string, id string) bool {
	for _, one := range ids {
		if one == id {
			return true
		}
	}
	return false
}

// WeCom text callbacks include the displayed @name, not a structured mention ID.
// Requiring the exact configured leading mention avoids running on arbitrary group text.
func groupQuestion(content, name string) (string, bool) {
	if name == "" {
		return "", false
	}
	text := strings.TrimSpace(content)
	prefix := "@" + name
	if !strings.HasPrefix(text, prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(text, prefix)
	if rest == "" {
		return "", false
	}
	first, _ := utf8.DecodeRuneInString(rest)
	if !unicode.IsSpace(first) {
		return "", false
	}
	question := strings.TrimSpace(rest)
	return question, question != ""
}

func parseWecomMessage(body map[string]any) (wecomMessage, error) {
	var m wecomMessage
	read := func(key string) string { v, _ := body[key].(string); return v }
	m.MsgID = read("msgid")
	m.BotID = read("aibotid")
	m.ChatID = read("chatid")
	m.ChatType = read("chattype")
	m.MsgType = read("msgtype")
	from, _ := body["from"].(map[string]any)
	m.From.UserID, _ = from["userid"].(string)
	text, _ := body["text"].(map[string]any)
	m.Text.Content, _ = text["content"].(string)
	if m.MsgType == "text" && m.Text.Content == "" {
		return m, errors.New("empty text")
	}
	return m, nil
}
func (s *ConnectorService) releaseUnacknowledged(id, msgID string) {
	rollbackCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.store.ForgetIMMessage(rollbackCtx, id, msgID); err != nil {
		slog.Error("release unacknowledged WeCom message", "connector_id", id, "error", err)
	}
}

// dispatch hands an inbound message to the registered handler. The connector
// has already deduplicated it and checked the sender and the approved group.
func (s *ConnectorService) dispatch(ctx context.Context, c domain.Connector, w *wecomSocket,
	frame wecomFrame, msg wecomMessage, peer string) {
	s.mu.Lock()
	handler := s.onMessage
	s.mu.Unlock()
	if handler == nil {
		s.releaseUnacknowledged(c.ID, msg.MsgID)
		return
	}
	streamID := uuid.NewString()
	reply := func(ctx context.Context, content string) error {
		err := w.send(ctx, "aibot_respond_msg", frame.Headers.ReqID,
			map[string]any{"msgtype": "stream", "stream": map[string]any{
				"id": streamID, "content": limitWecomReply(content), "finish": true}}, true)
		if err != nil {
			s.releaseUnacknowledged(c.ID, msg.MsgID)
		}
		return err
	}
	handler(ctx, Inbound{
		ConnectorID: c.ID, MsgID: msg.MsgID, ReqID: frame.Headers.ReqID,
		ChatType: msg.ChatType, ChatID: peer, UserID: msg.From.UserID, Content: msg.Text.Content,
	}, reply)
}
func limitWecomReply(s string) string {
	const limit = 20000
	if len(s) <= limit {
		return s
	}
	suffix := "\n\n[内容过长，已截断；完整结果请在工作台查看]"
	max := limit - len(suffix)
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max] + suffix
}

func (s *ConnectorService) saveCustomWebhook(ctx context.Context, actor *domain.User, prev *domain.Connector, in ConnectorInput) (*domain.Connector, error) {
	in.WebhookURL = strings.TrimSpace(in.WebhookURL)
	fields := map[string]string{}
	if in.WebhookURL != "" && !webhook.ValidURL(in.WebhookURL) {
		fields["webhookUrl"] = "Enter a public HTTPS URL (port 443 only)."
	}
	if in.Headers != nil && !webhook.ValidHeaders(*in.Headers) {
		fields["headers"] = "Enter up to 20 valid headers (without Content-Type), at most 4 KB total."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	credential := webhook.Credential{Headers: map[string]string{}}
	if prev != nil {
		sealed, err := s.store.ConnectorSecret(ctx, prev.ID)
		if err != nil {
			return nil, err
		}
		plaintext, err := s.cipher.Open(sealed)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(plaintext, &credential); err != nil {
			return nil, errors.New("invalid stored webhook configuration")
		}
		for i := range plaintext {
			plaintext[i] = 0
		}
	}
	if err := webhook.UpdateCredential(&credential, in.WebhookURL, in.Headers); err != nil {
		return nil, httpx.ValidationError(map[string]string{"headers": err.Error()})
	}
	if !webhook.ValidURL(credential.URL) {
		return nil, httpx.ValidationError(map[string]string{"webhookUrl": "Enter a public HTTPS URL."})
	}
	if !webhook.ValidHeaders(credential.Headers) {
		return nil, httpx.ValidationError(map[string]string{"headers": "Invalid webhook headers."})
	}
	plaintext, err := json.Marshal(credential)
	if err != nil {
		return nil, err
	}
	sealed, err := s.cipher.Seal(plaintext)
	for i := range plaintext {
		plaintext[i] = 0
	}
	if err != nil {
		return nil, err
	}
	return s.saveConnector(ctx, actor, prev, in, domain.Connector{Kind: "custom_webhook", IM: &domain.IMConnector{SecretHint: "configured"}}, sealed)
}
