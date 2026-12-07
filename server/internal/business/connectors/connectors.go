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

	"github.com/facetivo/facetivo/server/internal/business/connectors/im"
	"github.com/facetivo/facetivo/server/internal/business/connectors/webhook"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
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
	AllowedChats []string `json:"allowedChats"`
	MentionName  string   `json:"mentionName"` // Accepted from older clients.
}

// Inbound is an authenticated text callback after group admission and deduplication.
type Inbound struct {
	ConnectorID   string
	ConnectorName string
	OwnerID       string
	GroupID       string
	MsgID         string
	ReqID         string
	ChatType      string
	ChatID        string
	UserID        string
	Content       string
	QuotedContent string
	revision      time.Time
}

// Reply updates one message on the original callback with its full text so far.
type Reply func(ctx context.Context, content string, finish bool) error

// MessageHandler decides what an inbound message means. It lives outside this
// package: the connector owns the channel, not the answer.
type MessageHandler func(ctx context.Context, m Inbound, reply Reply) error

type runningConnector struct {
	updatedAt time.Time
	cancel    context.CancelFunc
	done      chan struct{}
}
type ConnectorService struct {
	store             *Repo
	cipher            *secret.Cipher
	root              context.Context
	mu                sync.Mutex
	syncMu            sync.Mutex
	running           map[string]runningConnector
	onMessage         MessageHandler
	socketURL         string
	heartbeatInterval time.Duration
}

func New(root context.Context, repo *Repo, cipher *secret.Cipher) *ConnectorService {
	return &ConnectorService{store: repo, cipher: cipher, root: root,
		running: map[string]runningConnector{}, socketURL: wecomSocketURL, heartbeatInterval: 30 * time.Second}
}

// OnMessage registers the handler for inbound messages. The handler receives a
// reply capability for that message while this package owns the socket and wire format.
func (s *ConnectorService) OnMessage(h MessageHandler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onMessage = h
}

func (s *ConnectorService) send(ctx context.Context, kind string, sealed []byte, text string) error {
	raw, err := s.cipher.Open(sealed)
	if err != nil {
		return err
	}
	defer func() {
		for i := range raw {
			raw[i] = 0
		}
	}()
	switch kind {
	case "wecom_webhook":
		client := webhook.NewClient()
		for i, content := range im.SplitWecomPush(text) {
			if err := im.SendWebhookRequest(ctx, client, string(raw), content); err != nil {
				if i > 0 {
					return webhook.ErrUnconfirmed
				}
				return err
			}
		}
		return nil
	case "custom_webhook":
		var credential webhook.Credential
		if err := json.Unmarshal(raw, &credential); err != nil {
			return err
		}
		return webhook.Send(ctx, webhook.NewClient(), credential, webhook.Payload{Content: text})
	}
	return fmt.Errorf("unsupported connector kind %q", kind)
}

func (s *ConnectorService) List(ctx context.Context, actor *domain.User) ([]domain.Connector, error) {
	return s.store.Connectors(ctx, actor.ID)
}
func (s *ConnectorService) Get(ctx context.Context, actor *domain.User, id string) (*domain.Connector, error) {
	c, err := s.store.Connector(ctx, id, actor.ID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	return c, err
}
func (s *ConnectorService) Destinations(ctx context.Context, actor *domain.User, id, view string) ([]domain.IMDestination, error) {
	if view != "" && view != "available" {
		return nil, httpx.ValidationError(map[string]string{"view": "Choose the available recipients view or omit the view."})
	}
	if _, err := s.Get(ctx, actor, id); err != nil {
		return nil, err
	}
	return s.store.Destinations(ctx, id, actor.ID, view == "available" || !workspace.CanManage(ctx))
}
func (s *ConnectorService) Save(ctx context.Context, actor *domain.User, id string, in ConnectorInput) (*domain.Connector, error) {
	if !workspace.CanManage(ctx) {
		return nil, httpx.ErrForbidden
	}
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
	fields := map[string]string{}
	if in.IM.BotID == "" {
		fields["botId"] = "Enter the Bot ID from WeCom."
	}
	if in.Secret == "" && prev == nil {
		fields["secret"] = "Enter the Bot Secret from WeCom."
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
	c := domain.Connector{Kind: "wecom", IM: &domain.IMConnector{BotID: in.IM.BotID, SecretHint: hint,
		AllowedChats: chats}}
	return s.saveConnector(ctx, actor, prev, in, c, sealed)
}

func (s *ConnectorService) saveConnector(ctx context.Context, actor *domain.User, prev *domain.Connector,
	in ConnectorInput, connector domain.Connector, sealed []byte) (*domain.Connector, error) {
	connector.ID = uuid.NewString()
	if prev != nil {
		connector.ID = prev.ID
	}
	connector.GroupID = workspace.Group(ctx)
	if connector.GroupID == "" {
		connector.OwnerID = actor.ID
	}
	connector.Category, connector.Name = in.Category, in.Name
	connector.Enabled = in.Enabled == nil || *in.Enabled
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
	if !workspace.CanManage(ctx) {
		return httpx.ErrForbidden
	}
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
		s.pruneWeComRecords()
		for {
			select {
			case <-s.root.Done():
				s.stopAll()
				return
			case <-ticker.C:
				s.sync(s.root)
			case <-prune.C:
				s.pruneWeComRecords()
			}
		}
	}()
}
func (s *ConnectorService) pruneWeComRecords() {
	if err := s.store.PruneIMMessages(s.root); err != nil {
		slog.Warn("prune old WeCom callbacks", "error", err)
	}
	if err := s.store.pruneSocketDeliveries(s.root); err != nil {
		slog.Warn("prune old WeCom deliveries", "error", err)
	}
	if err := s.store.pruneWeComDebug(s.root); err != nil {
		slog.Warn("prune old WeCom debug sessions", "error", err)
	}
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
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	items, err := s.store.activeWeComConnectors(ctx)
	if err != nil {
		slog.Error("sync IM connectors", "error", err)
		return
	}
	want := map[string]domain.Connector{}
	for _, item := range items {
		want[item.ID] = item
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stopping := make(map[string]chan struct{})
	for id, r := range s.running {
		c, ok := want[id]
		if !ok {
			r.cancel()
			continue
		}
		if !c.UpdatedAt.Equal(r.updatedAt) {
			r.cancel()
			stopping[id] = r.done
			delete(s.running, id)
		}
	}
	for _, item := range want {
		if _, ok := s.running[item.ID]; ok {
			continue
		}
		runCtx, cancel := context.WithCancel(s.root)
		done := make(chan struct{})
		s.running[item.ID] = runningConnector{updatedAt: item.UpdatedAt, cancel: cancel, done: done}
		go func(previous chan struct{}) {
			defer close(done)
			if previous != nil {
				<-previous // Release the old session's advisory lock before trying the new configuration.
			}
			s.serve(runCtx, item)
		}(stopping[item.ID])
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
	release, ok, err := s.store.ConnectorLease(ctx, c.ID, wecomBotLease(c.IM.BotID))
	if err != nil {
		slog.Error("IM connector lease", "id", c.ID, "error", err)
		return
	}
	if !ok {
		return
	}
	defer release()
	defer func() {
		if ctx.Err() != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = s.store.ConnectorStatus(cleanup, c.ID, c.UpdatedAt, "disconnected", "")
		}
	}()
	sealed, err := s.store.ConnectorSecret(ctx, c.ID)
	if err != nil {
		slog.Error("IM connector secret", "id", c.ID, "error", err)
		return
	}
	raw, err := s.cipher.Open(sealed)
	if err != nil {
		slog.Error("decrypt IM connector", "id", c.ID, "error", err)
		_ = s.store.ConnectorStatus(ctx, c.ID, c.UpdatedAt, "invalid_credentials", "Save the bot secret again.")
		return
	}
	credential := string(raw)
	for i := range raw {
		raw[i] = 0
	}
	delay := time.Second
	for ctx.Err() == nil {
		if err := s.store.ConnectorStatus(ctx, c.ID, c.UpdatedAt, "connecting", ""); err != nil {
			return
		}
		err = s.connect(ctx, c, credential, func() { delay = time.Second })
		if ctx.Err() != nil {
			break
		}
		status := "error"
		switch {
		case errors.Is(err, errInvalidWeComCredentials):
			status = "invalid_credentials"
		case errors.Is(err, errWeComReplaced):
			status = "replaced"
		}
		reason := err.Error()
		if e := s.store.ConnectorStatus(ctx, c.ID, c.UpdatedAt, status, reason); e != nil {
			return
		}
		slog.Warn("IM connector disconnected", "id", c.ID, "error", reason)
		if status != "error" {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(2*delay, 30*time.Second)
	}
	// A newer configuration may already be connected. Do not overwrite its state.
}

type wecomFrame struct {
	Cmd     string `json:"cmd,omitempty"`
	Headers struct {
		ReqID string `json:"req_id"`
	} `json:"headers"`
	Body    any    `json:"body,omitempty"`
	ErrCode *int   `json:"errcode,omitempty"`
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
	QuotedContent string `json:"-"`
}
type wecomSocket struct {
	conn    *websocket.Conn
	write   sync.Mutex
	mu      sync.Mutex
	pending map[string]chan error
}

var errWeComAckTimeout = errors.New("WeCom acknowledgement timed out")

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
	if err := ctx.Err(); err != nil {
		w.write.Unlock()
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	_ = w.conn.SetWriteDeadline(deadline)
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
		return errWeComAckTimeout
	}
}
func (w *wecomSocket) ack(frame wecomFrame) {
	if frame.ErrCode == nil {
		return
	}
	w.mu.Lock()
	ch := w.pending[frame.Headers.ReqID]
	w.mu.Unlock()
	if ch == nil {
		return
	}
	var err error
	if *frame.ErrCode != 0 {
		err = wecomCommandRejected(*frame.ErrCode)
	}
	select {
	case ch <- err:
	default:
	}
}

var (
	errInvalidWeComCredentials = errors.New("WeCom rejected the bot ID or secret (853000).")
	errWeComReplaced           = errors.New("Another client connected with this bot ID.")
	errWeComHeartbeat          = errors.New("WeCom did not acknowledge two consecutive heartbeats.")
)

func (w *wecomSocket) keepAlive(ctx context.Context, interval time.Duration, cancelSocket context.CancelCauseFunc) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	missed := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			ping, cancel := context.WithTimeout(ctx, min(interval, 10*time.Second))
			err := w.send(ping, "ping", uuid.NewString(), nil, true)
			cancel()
			if err == nil {
				missed = 0
				continue
			}
			missed++
			if missed == 2 {
				cancelSocket(errWeComHeartbeat)
				return
			}
		}
	}
}

// subscribe stops at WeCom's authenticated acknowledgement. Only the production
// worker starts heartbeats, consumes callbacks, and drains outgoing deliveries.
func (s *ConnectorService) subscribe(ctx context.Context, botID, secret string) (*wecomSocket, func(), error) {
	handshake, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, _, err := websocket.DefaultDialer.DialContext(handshake, s.socketURL, nil)
	if err != nil {
		return nil, nil, errors.New("Could not reach the WeCom WebSocket endpoint.")
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	closeSocket := func() { stop(); _ = conn.Close() }
	conn.SetReadLimit(1 << 20)
	w := &wecomSocket{conn: conn, pending: map[string]chan error{}}
	if err := w.authenticate(handshake, botID, secret); err != nil {
		closeSocket()
		return nil, nil, err
	}
	_ = conn.SetReadDeadline(time.Time{})
	return w, closeSocket, nil
}

func (w *wecomSocket) authenticate(ctx context.Context, botID, secret string) error {
	authID := uuid.NewString()
	if err := w.send(ctx, "aibot_subscribe", authID, map[string]string{"bot_id": botID, "secret": secret}, false); err != nil {
		return errors.New("Could not send the WeCom subscription.")
	}
	deadline, _ := ctx.Deadline()
	_ = w.conn.SetReadDeadline(deadline)
	for {
		var frame wecomFrame
		if err := w.conn.ReadJSON(&frame); err != nil {
			return errors.New("WeCom did not confirm the subscription.")
		}
		if frame.Cmd != "" || frame.Headers.ReqID != authID {
			continue
		}
		if frame.ErrCode == nil {
			return errors.New("WeCom returned an incomplete subscription response.")
		}
		switch *frame.ErrCode {
		case 0:
			return nil
		case 853000:
			return errInvalidWeComCredentials
		default:
			return wecomCommandRejected(*frame.ErrCode)
		}
	}
}

func (s *ConnectorService) connect(ctx context.Context, c domain.Connector, botSecret string, authenticated func()) error {
	ctx, cancelSocket := context.WithCancelCause(ctx)
	defer cancelSocket(nil)
	w, closeSocket, err := s.subscribe(ctx, c.IM.BotID, botSecret)
	if err != nil {
		return err
	}
	defer closeSocket()
	if err := s.store.ConnectorStatus(ctx, c.ID, c.UpdatedAt, "connected", ""); err != nil {
		return errors.New("The connection configuration is no longer available.")
	}
	authenticated()
	go s.drainSocketDeliveries(ctx, c, w)
	go w.keepAlive(ctx, s.heartbeatInterval, cancelSocket)
	inbox := wecomInbox{service: s, connector: c, socket: w, pending: make(map[wecomPeer][]wecomCallback)}
	slog.Info("WeCom WebSocket receiver started", "connector_id", c.ID)
	for ctx.Err() == nil {
		var frame wecomFrame
		if err = w.conn.ReadJSON(&frame); err != nil {
			if cause := context.Cause(ctx); cause != nil {
				return cause
			}
			return errors.New("The WeCom WebSocket connection closed.")
		}
		if frame.Cmd != "aibot_msg_callback" {
			if frame.Cmd == "" {
				w.ack(frame)
			}
			if frame.Cmd == "aibot_event_callback" {
				body, _ := frame.Body.(map[string]any)
				event, _ := body["event"].(map[string]any)
				if event["eventtype"] == "disconnected_event" {
					return errWeComReplaced
				}
			}
			continue
		}
		inbox.accept(ctx, frame)
	}
	return context.Cause(ctx)
}
func containsIMID(ids []string, id string) bool {
	for _, one := range ids {
		if one == id {
			return true
		}
	}
	return false
}

// WeCom routes ordinary group callbacks to the bot that was mentioned.
// Remove the leading display mention when it is present, for the message sent to the Agent.
func weComGroupText(content string) string {
	text := strings.TrimSpace(content)
	if !strings.HasPrefix(text, "@") {
		return text
	}
	// Clients can preserve the mention separator even when the display name has spaces.
	if prefix, body, found := strings.Cut(text, "\u2005"); found && len(prefix) > 1 && !strings.ContainsAny(prefix, "\r\n") {
		return strings.TrimSpace(body)
	}
	if boundary := strings.IndexFunc(text, unicode.IsSpace); boundary > 1 {
		return strings.TrimSpace(text[boundary:])
	}
	return text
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
	m.QuotedContent = weComQuotedContent(body)
	if m.MsgType == "text" && m.Text.Content == "" && m.QuotedContent == "" {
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
// has already deduplicated it and checked group admission.
func (s *ConnectorService) dispatch(ctx context.Context, c domain.Connector, w *wecomSocket,
	reqID string, msg wecomMessage) {
	ctx = workspace.WithGroup(ctx, c.GroupID)
	in := Inbound{
		ConnectorID: c.ID, ConnectorName: c.Name, OwnerID: c.OwnerID, GroupID: c.GroupID,
		MsgID: msg.MsgID, ReqID: reqID,
		ChatType: msg.ChatType, ChatID: msg.ChatID, UserID: msg.From.UserID,
		Content: msg.Text.Content, QuotedContent: msg.QuotedContent, revision: c.UpdatedAt,
	}
	streamID := uuid.NewString()
	reply := func(callCtx context.Context, content string, finish bool) error {
		event := WeComDebugEvent{Stage: "stream_update"}
		if finish {
			event.Stage = "stream_finish"
		}
		if ctx.Err() != nil || callCtx.Err() != nil {
			event.Outcome = "connection_closed"
			DebugWeComEvent(ctx, event)
			return errSocketDeliveryRejected
		}
		start := time.Now()
		content = limitWecomReply(content)
		err := w.send(callCtx, "aibot_respond_msg", reqID,
			map[string]any{"msgtype": "stream", "stream": map[string]any{
				"id": streamID, "content": content, "finish": finish}}, true)
		event.Bytes, event.ElapsedMS = len(content), time.Since(start).Milliseconds()
		var rejected wecomCommandRejected
		switch {
		case err == nil:
			event.Outcome = "acknowledged"
		case errors.As(err, &rejected):
			event.Outcome, event.VendorCode = "rejected", int(rejected)
		case errors.Is(err, errWeComAckTimeout):
			event.Outcome = "ack_timeout"
		case ctx.Err() != nil || callCtx.Err() != nil:
			event.Outcome = "ack_interrupted"
		default:
			event.Outcome = "write_failed"
		}
		DebugWeComEvent(ctx, event)
		return err
	}
	if s.handleDebugCommand(ctx, in, reply) {
		return
	}
	ctx = s.beginWeComTrace(ctx, in, streamID)
	DebugWeComEvent(ctx, WeComDebugEvent{Stage: "callback", Outcome: "admitted"})
	s.mu.Lock()
	handler := s.onMessage
	s.mu.Unlock()
	if handler == nil {
		DebugWeComEvent(ctx, WeComDebugEvent{Stage: "trigger", Outcome: "unavailable"})
		s.releaseUnacknowledged(c.ID, msg.MsgID)
		return
	}
	if err := handler(ctx, in, reply); err != nil {
		DebugWeComEvent(ctx, WeComDebugEvent{Stage: "dispatch", Outcome: "failed"})
		s.releaseUnacknowledged(c.ID, msg.MsgID)
		slog.Warn("could not accept WeCom message", "connector_id", c.ID, "error", err)
	}
}
func limitWecomReply(s string) string {
	const limit = maxWecomSocketMessageBytes
	if len(s) <= limit {
		return s
	}
	suffix := "\n\n[内容过长，已截断]"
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

	connector := domain.Connector{Kind: "custom_webhook", IM: &domain.IMConnector{SecretHint: "configured"}}
	if prev != nil && in.WebhookURL == "" && in.Headers == nil {
		return s.saveConnector(ctx, actor, prev, in, connector, nil)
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
	return s.saveConnector(ctx, actor, prev, in, connector, sealed)
}
