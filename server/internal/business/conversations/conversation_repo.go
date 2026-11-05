package conversations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// Repo is this module's own access to its tables: the threads, the messages and tools inside them,
// and the turn lease that decides which writer may change either.
type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

// NewRepoOn is the same repository over a connection that already exists — the read-only view a
// snapshot reads, where every read has to come from one moment.
func NewRepoOn(conn platformdb.Conn) *Repo { return &Repo{db: conn} }

const conversationColumns = `c.id, COALESCE(c.group_id::text, ''), c.title, c.provider_id, c.model_id, c.context_window,
	c.reasoning_effort, c.system_prompt, c.created_by, c.agent_id, c.agent_name, c.agent_version,
	c.agent_default_locale, c.tools, c.asks, c.starters, c.version, c.created_at, c.updated_at`

// ConversationWrite is the row a thread is created with, or edited to. The agent fields are only
// read by Create: an agent is what a thread was started from, so editing the thread cannot move its
// provenance. A new thread that is not from an agent carries an empty AgentID and asks = true.
type ConversationWrite struct {
	// GroupID is the scope the thread works in; empty is personal.
	GroupID            string
	Title              string
	ProviderID         string
	ModelID            string
	ContextWindow      int
	ReasoningEffort    domain.ReasoningEffort
	SystemPrompt       string
	AgentID            string
	AgentName          string
	AgentVersion       int64
	AgentDefaultLocale string
	Tools              []string
	Asks               bool
	Starters           map[string][]string
}

// ListConversations returns only the caller's threads, in one space: a workbench history is
// personal, not a shared workspace. A conversation started in a group is still the person's — the
// group is where it was asked, not who may read it — so `groupID` narrows the list and never widens
// it. An empty one is the person's own space, which is `group_id IS NULL`.
//
// A page is taken from a place in the order, not from an offset: `cursor` is the id of the
// last row already shown, and the page after it is whatever sorts below it by (updated_at,
// id). Offsets shift under a reader whenever a conversation is touched.
func (r *Repo) ListConversations(ctx context.Context, userID, cursor, groupID string,
	limit int) ([]domain.Conversation, error) {
	query := `SELECT ` + conversationColumns + ` FROM conversations c WHERE c.created_by = $1`
	args := []any{userID}
	if groupID == "" {
		query += ` AND c.group_id IS NULL`
	} else {
		args = append(args, groupID)
		query += fmt.Sprintf(` AND c.group_id = $%d::uuid`, len(args))
	}
	if cursor != "" {
		args = append(args, cursor)
		query += fmt.Sprintf(` AND (c.updated_at, c.id) <
			(SELECT updated_at, id FROM conversations WHERE id = $%d)`, len(args))
	}
	args = append(args, limit)
	query += fmt.Sprintf(` ORDER BY c.updated_at DESC, c.id DESC LIMIT $%d`, len(args))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Conversation, 0, 16)
	for rows.Next() {
		item, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// LatestForAgent is the thread this reader last had with this agent: what the agent's own address
// opens on, so a link to an agent is a place to continue rather than another new thread.
func (r *Repo) LatestForAgent(ctx context.Context, agentID, userID string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `
		SELECT id::text FROM conversations
		WHERE agent_id = $1 AND created_by = $2
		ORDER BY updated_at DESC, id DESC
		LIMIT 1`, agentID, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("latest agent conversation: %w", err)
	}
	return id, nil
}

func (r *Repo) GetConversation(ctx context.Context, id string) (*domain.Conversation, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+conversationColumns+` FROM conversations c WHERE c.id = $1`, id)
	return scanConversation(row)
}

func (r *Repo) CreateConversation(ctx context.Context, userID string, in ConversationWrite) (*domain.Conversation, error) {
	id := platformdb.NewID()
	now := time.Now().UTC().Truncate(time.Second)
	// A nil rather than an empty string, because the column is a uuid and '' is not one.
	var agentID any
	if in.AgentID != "" {
		agentID = in.AgentID
	}
	agentDefaultLocale := in.AgentDefaultLocale
	if agentDefaultLocale == "" {
		agentDefaultLocale = "en"
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO conversations (id, group_id, title, provider_id, model_id, context_window,
			reasoning_effort, system_prompt, created_by, agent_id, agent_name, agent_version,
			agent_default_locale, tools, asks, starters, version, created_at, updated_at)
		VALUES ($1, NULLIF($2, '')::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15,
			$16, 1, $17, $17)`,
		id, in.GroupID, in.Title, in.ProviderID, in.ModelID, in.ContextWindow,
		string(in.ReasoningEffort), in.SystemPrompt, userID, agentID, in.AgentName,
		in.AgentVersion, agentDefaultLocale, platformdb.EncodeList(in.Tools), in.Asks,
		platformdb.EncodeSets(in.Starters), now)
	if err != nil {
		if platformdb.IsForeignKeyViolation(err) {
			return nil, fmt.Errorf("unknown provider: %w", platformdb.ErrNotFound)
		}
		return nil, fmt.Errorf("create conversation: %w", err)
	}
	return r.GetConversation(ctx, id)
}

// DisableConversationAsks prevents bot replies from waiting for interactive questions.
func (r *Repo) DisableConversationAsks(ctx context.Context, id, owner string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE conversations SET asks=false WHERE id=$1 AND created_by=$2`, id, owner)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}

// SetConversationTitle renames a thread from inside a turn. It takes no version because nobody is
// editing: the name was chosen after the answer, and a 409 here would only lose the name.
// SetConversationTitleIf replaces a title only while it still reads as expected. A name is written
// beside the turn, so a person may rename the thread while the model is still thinking: what they
// typed wins, and the summary lands only if nothing changed under it.
func (r *Repo) SetConversationTitleIf(ctx context.Context, id, expected, title string) (bool, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
		UPDATE conversations SET title = $1, version = version + 1, updated_at = $2
		 WHERE id = $3 AND title = $4`,
		title, time.Now().UTC(), id, expected)
	if err != nil {
		return false, fmt.Errorf("rename conversation: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (r *Repo) SetConversationTitle(ctx context.Context, id, title string) error {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
		UPDATE conversations SET title = $1, version = version + 1, updated_at = $2
		 WHERE id = $3`,
		title, time.Now().UTC(), id)
	if err != nil {
		return fmt.Errorf("rename conversation: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return platformdb.ErrNotFound
	}
	return tx.Commit()
}

func (r *Repo) UpdateConversation(ctx context.Context, id string, in ConversationWrite, expectedVersion int64) (*domain.Conversation, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE conversations SET
			title            = $1,
			provider_id      = $2,
			model_id         = $3,
			context_window   = $4,
			reasoning_effort = $5,
			system_prompt    = $6,
			version          = version + 1,
			updated_at       = $7
		WHERE id = $8 AND version = $9`,
		in.Title, in.ProviderID, in.ModelID, in.ContextWindow,
		string(in.ReasoningEffort), in.SystemPrompt, time.Now().UTC(), id, expectedVersion)
	if err != nil {
		if platformdb.IsSerializationFailure(err) {
			return nil, platformdb.ErrConflict
		}
		return nil, fmt.Errorf("update conversation: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		if _, err := r.GetConversation(ctx, id); err != nil {
			return nil, err
		}
		return nil, platformdb.ErrConflict
	}
	return r.GetConversation(ctx, id)
}

func (r *Repo) DeleteConversation(ctx context.Context, id string, expectedVersion int64) error {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM conversations WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete conversation: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := r.GetConversation(ctx, id); err != nil {
			return err
		}
		return platformdb.ErrConflict
	}
	return nil
}

// TouchConversation bumps updated_at so a thread with new turns floats to the top
// of the list without pretending the configuration changed.
func (r *Repo) TouchConversation(ctx context.Context, id string) error {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE conversations SET updated_at=now() WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

const messageColumns = `id, conversation_id, role, seq, tool_call_id, content,
	reasoning_signature, status, error_code, provider, model_id, reasoning_effort, context_window,
	prompt_tokens, completion_tokens, cached_tokens, cache_write_tokens, version,
	replaces_through, created_at, COALESCE(turn_id::text,''), step_index`

func (r *Repo) Messages(ctx context.Context, conversationID string) ([]domain.Message, error) {
	// A `streaming` row is a reply still being written; its text is in message_chunks
	// and its writer is the only reader that wants it. Everyone else sees the turn
	// once it is compacted.
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+messageColumns+`
		FROM messages WHERE conversation_id = $1 AND status <> 'streaming'
		ORDER BY seq`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Message, 0, 32)
	for rows.Next() {
		item, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repo) GetMessage(ctx context.Context, id string) (*domain.Message, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id = $1`, id)
	return scanMessage(row)
}

// MessageConversation is which thread a message belongs to — the only thing a rating needs
// before it can ask whether this person is allowed to give one.
func (r *Repo) MessageConversation(ctx context.Context, messageID string) (string, error) {
	var conversationID string
	err := r.db.QueryRowContext(ctx,
		`SELECT conversation_id FROM messages WHERE id = $1`, messageID).Scan(&conversationID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", platformdb.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read message conversation: %w", err)
	}
	return conversationID, nil
}

// SetFeedback records a rating, or withdraws it when rating is 0. Withdrawing deletes the
// row rather than storing a third state: "no opinion" is the absence of one.
func (r *Repo) SetFeedback(ctx context.Context, messageID, userID string, rating int) error {
	if rating == 0 {
		_, err := r.db.ExecContext(ctx,
			`DELETE FROM message_feedback WHERE message_id = $1 AND user_id = $2`, messageID, userID)
		if err != nil {
			return fmt.Errorf("withdraw feedback: %w", err)
		}
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO message_feedback (message_id, user_id, rating)
		VALUES ($1, $2, $3)
		ON CONFLICT (message_id, user_id) DO UPDATE SET rating = EXCLUDED.rating`,
		messageID, userID, rating)
	if err != nil {
		return fmt.Errorf("record feedback: %w", err)
	}
	return nil
}

// BeginTurn opens one exchange in a single transaction: it hands out the next two
// offsets, stores what the user said, and reserves the assistant row the reply will
// be written into. The reservation is what gives the stream a stable message id from
// its first byte, and what makes an interrupted turn visible to the sweeper.
func (r *Repo) BeginTurn(ctx context.Context, user domain.Message) (*domain.Message, *domain.Message, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("begin turn: %w", err)
	}
	defer tx.Rollback()

	var next int64
	var provider string
	err = tx.QueryRowContext(ctx, `
		UPDATE conversations
		SET next_message_seq = next_message_seq + 1, updated_at = now()
		WHERE id = $1
		RETURNING next_message_seq,
		          COALESCE((SELECT name FROM providers WHERE id = conversations.provider_id), '')`,
		user.ConversationID).Scan(&next, &provider)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("allocate message seq: %w", err)
	}

	now := time.Now().UTC()
	user.ID = platformdb.NewID()
	user.Seq = next
	user.Status = domain.MessageComplete
	user.Provider = provider
	user.Version = 1
	user.CreatedAt = now

	for _, item := range []*domain.Message{&user} {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO messages (id, conversation_id, role, seq, content, status, provider,
				model_id, reasoning_effort, context_window, version, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			item.ID, item.ConversationID, string(item.Role), item.Seq, item.Content,
			string(item.Status), item.Provider, item.ModelID, string(item.ReasoningEffort),
			item.ContextWindow, item.Version, item.CreatedAt); err != nil {
			return nil, nil, fmt.Errorf("store turn: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit turn: %w", err)
	}
	return &user, nil, nil
}

// AppendPart stores one flush of a reply. The primary key (message_id, ordinal) is the
// concurrency guard: a second writer numbering from the same offset collides instead of
// interleaving its text into somebody else's reply.
func (r *Repo) AppendChunk(ctx context.Context, messageID string, seq int, content string) error {
	tx, err := r.beginMessageWrite(ctx, messageID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
		INSERT INTO message_chunks (message_id, seq, content) VALUES ($1, $2, $3)`,
		messageID, seq, content)
	if platformdb.IsUniqueViolation(err) {
		return fmt.Errorf("%w: chunk %d of message %s is already written", platformdb.ErrConflict, seq, messageID)
	}
	if err != nil {
		return fmt.Errorf("append chunk: %w", err)
	}
	return tx.Commit()
}

// Chunks joins what a reply has received so far, in order. Only the sweeper needs it:
// a writer compacts from the text it already holds.
func (r *Repo) Chunks(ctx context.Context, messageID string) (string, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT content FROM message_chunks WHERE message_id = $1 ORDER BY seq`, messageID)
	if err != nil {
		return "", fmt.Errorf("read chunks: %w", err)
	}
	defer rows.Close()

	var text strings.Builder
	for rows.Next() {
		var part string
		if err := rows.Scan(&part); err != nil {
			return "", fmt.Errorf("scan chunk: %w", err)
		}
		text.WriteString(part)
	}
	return text.String(), rows.Err()
}

// Compact is what a finished reply turns into: what it said, what it thought on the way,
// what it cost, and how the turn ended.
type Compact struct {
	Content   string
	Usage     domain.Usage
	ErrorCode string
	Status    domain.MessageStatus
}

// CompactMessage writes the finished text into the row and drops the chunks. The
// version check is what makes the compaction safe to race: a writer that lost the
// reply to another writer, or a sweeper that woke up while the stream was still
// alive, gets platformdb.ErrConflict and leaves the row alone.
func (r *Repo) CompactMessage(ctx context.Context, id string, in Compact,
	expectedVersion int64) (*domain.Message, error) {
	tx, err := r.beginMessageWrite(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("begin compaction: %w", err)
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, `
		UPDATE messages
		SET content = $2, status = $3, error_code = $4,
			prompt_tokens = $5, completion_tokens = $6, cached_tokens = $7,
			cache_write_tokens = $8, version = version + 1
		WHERE id = $1 AND version = $9 AND status = 'streaming'`,
		id, in.Content, string(in.Status), in.ErrorCode,
		in.Usage.PromptTokens, in.Usage.CompletionTokens, in.Usage.CachedTokens,
		in.Usage.CacheWriteTokens, expectedVersion)
	if err != nil {
		return nil, fmt.Errorf("compact message: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		return nil, platformdb.ErrConflict
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM message_chunks WHERE message_id = $1`, id); err != nil {
		return nil, fmt.Errorf("drop chunks: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit compaction: %w", err)
	}
	return r.GetMessage(ctx, id)
}

// ReserveReply opens a reply row for one step of a run that is already in progress. Later
// steps of the same turn reserve their own row, so each step's text keeps its own place in
// the transcript instead of being appended to the first one.
//
// The model is read off the conversation in the same statement: every step records what
// actually answered, so switching models mid-thread leaves each reply attributable to the
// one that wrote it.
func (r *Repo) OpenSegment(ctx context.Context, conversationID string, role domain.MessageRole) (*domain.Message, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	reply := domain.Message{
		ID:             platformdb.NewID(),
		ConversationID: conversationID,
		Role:           role,
		Status:         domain.MessageStreaming,
		Version:        1,
		CreatedAt:      time.Now().UTC(),
	}

	var effort string
	err = tx.QueryRowContext(ctx, `
		UPDATE conversations SET next_message_seq = next_message_seq + 1
		WHERE id = $1
		RETURNING next_message_seq, model_id, reasoning_effort, context_window,
		          COALESCE((SELECT name FROM providers WHERE id = conversations.provider_id), '')`,
		conversationID).Scan(&reply.Seq, &reply.ModelID, &effort, &reply.ContextWindow,
		&reply.Provider)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("allocate reply seq: %w", err)
	}
	reply.ReasoningEffort = domain.ReasoningEffort(effort)

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, seq, content, status, provider,
			model_id, reasoning_effort, context_window, version, created_at)
		VALUES ($1, $2, $3, $4, '', 'streaming', $5, $6, $7, $8, 1, $9)`,
		reply.ID, reply.ConversationID, string(reply.Role), reply.Seq, reply.Provider, reply.ModelID, effort,
		reply.ContextWindow, reply.CreatedAt); err != nil {
		return nil, fmt.Errorf("reserve reply: %w", err)
	}
	stored, err := scanMessage(tx.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id=$1`, reply.ID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return stored, nil
}

// PlaceReasoning inserts what the model worked out as a message of its own, immediately before
// the reply it led to. The reply was reserved first, so it gives up its seq to the reasoning and
// moves one along: the transcript reads the way the model produced it, and a reader can fold the
// reasoning away without it being part of the sentence.
func (r *Repo) PlaceReasoning(ctx context.Context, reply *domain.Message, reasoning, signature string) (string, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return "", fmt.Errorf("begin reasoning: %w", err)
	}
	defer tx.Rollback()
	// The reply moves to a seq nobody has used yet and the reasoning takes the one it gave up. The
	// conversation's counter moves with them: leaving it behind would hand the next message a seq
	// that is now taken.
	var moved int64
	if err := tx.QueryRowContext(ctx, `
		UPDATE conversations SET next_message_seq = next_message_seq + 1
		WHERE id = $1 RETURNING next_message_seq`, reply.ConversationID).Scan(&moved); err != nil {
		return "", fmt.Errorf("allocate room for reasoning: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE messages SET seq = $2 WHERE id = $1`, reply.ID, moved); err != nil {
		return "", fmt.Errorf("make room for reasoning: %w", err)
	}
	reasoningID := platformdb.NewID()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, seq, content, status, tool_call_id,
			reasoning_signature, provider, model_id, reasoning_effort, context_window, version, created_at)
		VALUES ($1, $2, 'reasoning', $3, $4, 'complete', '', $5, '', '', '', 0, 1, now())`,
		reasoningID, reply.ConversationID, reply.Seq, reasoning, signature); err != nil {
		return "", fmt.Errorf("insert reasoning: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit reasoning: %w", err)
	}
	reply.Seq = moved
	return reasoningID, nil
}

// RequestCancel marks whatever is being written in a conversation for stopping. It is
// conversation-scoped because the browser has no id for a reply that has not started
// yet; a finished turn is a no-op, not an error.
func (r *Repo) RequestCancel(ctx context.Context, conversationID string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE messages SET cancel_requested_at = now()
		WHERE conversation_id = $1 AND status = 'streaming' AND cancel_requested_at IS NULL`,
		conversationID)
	if err != nil {
		return fmt.Errorf("request cancel: %w", err)
	}
	return nil
}

// CancelRequested is what the writer polls. It is a primary-key lookup, so asking
// every half second costs nothing.
// CancelConversation says whether the reader asked this conversation's open reply to stop.
func (r *Repo) CancelConversation(ctx context.Context, conversationID string) (bool, error) {
	var requested bool
	err := r.db.QueryRowContext(ctx, `
 SELECT EXISTS (SELECT 1 FROM conversation_turns WHERE conversation_id=$1 AND status='running' AND cancel_requested_at IS NOT NULL)
 OR EXISTS (SELECT 1 FROM messages WHERE conversation_id=$1 AND turn_id IS NULL AND status='streaming' AND cancel_requested_at IS NOT NULL)`, conversationID).Scan(&requested)
	if err != nil {
		return false, fmt.Errorf("read cancel request: %w", err)
	}
	return requested, nil
}

// DeleteStreamingMessage drops a reply nobody wrote anything into. Its chunks go with
// it through the foreign key. The offset it consumed stays consumed: an offset is a
// position in the log, not a count of rows.
func (r *Repo) DeleteStreamingMessage(ctx context.Context, id string, expectedVersion int64) error {
	tx, err := r.beginMessageWrite(ctx, id)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx,
		`DELETE FROM messages WHERE id = $1 AND version = $2 AND status = 'streaming'`,
		id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete streaming message: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return platformdb.ErrConflict
	}
	return tx.Commit()
}

func scanMessage(row scanner) (*domain.Message, error) {
	var (
		item   domain.Message
		role   string
		status string
		effort string
	)
	err := row.Scan(&item.ID, &item.ConversationID, &role, &item.Seq, &item.ToolCallID,
		&item.Content, &item.ReasoningSignature, &status, &item.ErrorCode,
		&item.Provider, &item.ModelID, &effort, &item.ContextWindow, &item.Usage.PromptTokens,
		&item.Usage.CompletionTokens, &item.Usage.CachedTokens, &item.Usage.CacheWriteTokens,
		&item.Version, &item.ReplacesThrough, &item.CreatedAt, &item.TurnID, &item.StepIndex)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan message: %w", err)
	}
	item.Role = domain.MessageRole(role)
	item.Status = domain.MessageStatus(status)
	item.ReasoningEffort = domain.ReasoningEffort(effort)
	item.CreatedAt = item.CreatedAt.UTC()
	return &item, nil
}

func scanConversation(row scanner) (*domain.Conversation, error) {
	var (
		item     domain.Conversation
		effort   string
		provider sql.NullString
		created  sql.NullString
		agentID  sql.NullString
		tools    []byte
		starters []byte
	)
	err := row.Scan(&item.ID, &item.GroupID, &item.Title, &provider, &item.ModelID, &item.ContextWindow,
		&effort, &item.SystemPrompt, &created, &agentID, &item.AgentName, &item.AgentVersion,
		&item.AgentDefaultLocale, &tools, &item.Asks, &starters, &item.Version,
		&item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan conversation: %w", err)
	}
	item.Provider = provider.String
	item.CreatedBy = created.String
	item.AgentID = agentID.String
	item.Tools = platformdb.DecodeList(tools)
	item.Starters = platformdb.DecodeSets(starters)
	item.ReasoningEffort = domain.ReasoningEffort(effort)
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

// MessageHistory is the conversation as one request carries it: the newest summary, then
// everything after the messages that summary stands in for.
//
// The summary is placed by hand rather than by its own seq, because a compaction can happen
// between two steps of a turn and therefore be written after rows that belong *after* it. Its
// position in a request is "first", and that is a fact about what it is, not about when the row
// was created.
func (r *Repo) MessageHistory(ctx context.Context, conversationID string) ([]domain.Message, error) {
	items, err := r.Messages(ctx, conversationID)
	if err != nil {
		return nil, err
	}

	newest := -1
	for index, item := range items {
		if item.ReplacesThrough > 0 {
			newest = index
		}
	}
	if newest < 0 {
		return items, nil
	}

	summary := items[newest]
	kept := make([]domain.Message, 0, len(items))
	kept = append(kept, summary)
	for _, item := range items {
		// An older summary is subsumed by the newest one; the rows it replaced are behind the
		// newest cut, so they are skipped by the seq test below.
		if item.ReplacesThrough > 0 || item.Seq <= int64(summary.ReplacesThrough) {
			continue
		}
		kept = append(kept, item)
	}
	return kept, nil
}

// Summarise writes a summary where the messages it stands in for end. It is a person's
// message rather than the model's — an assistant message would read as something the model
// said itself — and it carries the seq it replaces, which is what makes the request begin
// there next turn.
func (r *Repo) Summarise(ctx context.Context, conversationID string, through int64,
	content, provider, modelID string, usage domain.Usage) (*domain.Message, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin summary: %w", err)
	}
	defer tx.Rollback()

	// `next_message_seq` holds the last seq handed out, not the next free one: a turn takes
	// it and adds two. A summary therefore takes the one after it, which is why this adds
	// rather than reuses.
	var seq int64
	err = tx.QueryRowContext(ctx, `
		UPDATE conversations SET next_message_seq = next_message_seq + 1
		WHERE id = $1 RETURNING next_message_seq`, conversationID).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("allocate summary seq: %w", err)
	}

	item := domain.Message{
		ID:              platformdb.NewID(),
		ConversationID:  conversationID,
		Role:            domain.RoleUser,
		Seq:             seq,
		Content:         content,
		Status:          domain.MessageComplete,
		Provider:        provider,
		ModelID:         modelID,
		ReplacesThrough: int(through),
		Usage:           usage,
		Version:         1,
		CreatedAt:       time.Now().UTC(),
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, seq, content, status, provider, model_id,
			reasoning_effort, context_window, prompt_tokens, completion_tokens, cached_tokens,
			cache_write_tokens, version, replaces_through, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, '', 0, $9, $10, $11, $12, 1, $13, $14)`,
		item.ID, item.ConversationID, string(item.Role), item.Seq, item.Content, string(item.Status),
		item.Provider, item.ModelID, item.Usage.PromptTokens, item.Usage.CompletionTokens,
		item.Usage.CachedTokens, item.Usage.CacheWriteTokens, item.ReplacesThrough,
		item.CreatedAt); err != nil {
		return nil, fmt.Errorf("write summary: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit summary: %w", err)
	}
	return &item, nil
}

// ResidentTools is which tools this conversation may still call, and the turn the residency
// clock is on.
//
// A tool is resident for a window of turns after it was last read or called. Permanently
// resident spends the window on tools nobody uses any more; forgetting it the moment it is used
// buys the same schema again next turn. The window is the trade, and it is in turns rather than
// seconds because what it costs is room in a request, not wall time.
//
// The answer keeps both numbers per tool rather than a yes/no: the caller has to order the
// request's tools, and the order that survives a cache is the order they were first disclosed in.
func (r *Repo) ResidentTools(ctx context.Context, conversationID string, window int64) (map[string]domain.ToolDisclosure, int64, error) {
	var (
		raw    []byte
		latest int64
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT c.disclosed_tools,
		       (SELECT COUNT(*) FROM messages
		         WHERE conversation_id = c.id AND role = 'user')
		FROM conversations c WHERE c.id = $1`, conversationID).Scan(&raw, &latest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, 0, fmt.Errorf("read tool residency: %w", err)
	}

	seen, err := decodeDisclosures(raw)
	if err != nil {
		return nil, 0, err
	}

	resident := make(map[string]domain.ToolDisclosure, len(seen))
	for name, seat := range seen {
		if latest-seat.Last <= window {
			resident[name] = seat
		}
	}
	return resident, latest, nil
}

// TouchTool records that a tool was read or called on this turn, and forgets the entries that
// have already fallen out of the window so the map does not grow with the conversation.
//
// The first disclosure is written once and never moved: it is the tool's position in every
// request from then on, and a position that changes is a cache thrown away.
func (r *Repo) TouchTool(ctx context.Context, conversationID, name string, turn, window int64) error {
	var raw []byte
	err := r.db.QueryRowContext(ctx,
		`SELECT disclosed_tools FROM conversations WHERE id = $1`, conversationID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return platformdb.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read tool residency: %w", err)
	}

	seen, err := decodeDisclosures(raw)
	if err != nil {
		return err
	}
	seat, _ := seen[name]
	// Zero rather than "absent", for the same reason the run's own map does it that way: an entry
	// that exists without a turn is not a disclosure, and reading it as one would give the tool a
	// position the run does not know about.
	if seat.First == 0 {
		seat.First = turn
	}
	seat.Last = turn
	seen[name] = seat
	for other, at := range seen {
		if turn-at.Last > window {
			delete(seen, other)
		}
	}

	encoded, err := json.Marshal(seen)
	if err != nil {
		return fmt.Errorf("encode tool residency: %w", err)
	}
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx,
		`UPDATE conversations SET disclosed_tools = $2 WHERE id = $1`, conversationID, encoded)
	if err != nil {
		return fmt.Errorf("write tool residency: %w", err)
	}
	return tx.Commit()
}

// decodeDisclosures reads the residency blob, in either shape it has been written in: a turn per
// tool, which is what the first version stored, or the pair of turns it stores now. An old row
// read as a number is a tool disclosed and last touched on that turn, which is exactly what it
// meant — so an upgrade does not fail a run that was in progress.
func decodeDisclosures(raw []byte) (map[string]domain.ToolDisclosure, error) {
	seen := map[string]domain.ToolDisclosure{}
	if len(raw) == 0 {
		return seen, nil
	}
	var seats map[string]json.RawMessage
	if err := json.Unmarshal(raw, &seats); err != nil {
		return nil, fmt.Errorf("decode tool residency: %w", err)
	}
	for name, value := range seats {
		var single int64
		if err := json.Unmarshal(value, &single); err == nil {
			seen[name] = domain.ToolDisclosure{First: single, Last: single}
			continue
		}
		var pair domain.ToolDisclosure
		if err := json.Unmarshal(value, &pair); err != nil {
			return nil, fmt.Errorf("decode tool residency for %s: %w", name, err)
		}
		seen[name] = pair
	}
	return seen, nil
}

// PromptCalibration is the last measured request: what the endpoint said it cost, and how many
// characters of conversation produced it. Their ratio is the only honest way to turn a window
// measured in tokens into a budget measured in characters — three is right for English prose
// and wrong by a factor of two for Chinese, and the difference is a compaction that never
// fires.
func (r *Repo) PromptCalibration(ctx context.Context, conversationID string) (tokens, chars int, err error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT m.prompt_tokens,
		       COALESCE((SELECT SUM(length(content)) FROM messages
		                  WHERE conversation_id = m.conversation_id AND seq < m.seq), 0)
		FROM messages m
		WHERE m.conversation_id = $1 AND m.role = 'assistant' AND m.prompt_tokens > 0
		ORDER BY m.seq DESC LIMIT 1`, conversationID)
	switch err = row.Scan(&tokens, &chars); {
	case errors.Is(err, sql.ErrNoRows):
		return 0, 0, nil
	case err != nil:
		return 0, 0, fmt.Errorf("read prompt calibration: %w", err)
	}
	return tokens, chars, nil
}

// ConversationAssembly is what a conversation has installed. Null reads as nothing installed, which
// is what every conversation written before this existed is.
func (r *Repo) ConversationAssembly(ctx context.Context, conversationID string) (domain.Assembly, error) {
	var raw []byte
	err := r.db.QueryRowContext(ctx,
		`SELECT assembly FROM conversations WHERE id = $1`, conversationID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Assembly{}, platformdb.ErrNotFound
	}
	if err != nil {
		return domain.Assembly{}, fmt.Errorf("read assembly: %w", err)
	}
	return decodeAssembly(raw), nil
}

func (r *Repo) SetConversationAssembly(ctx context.Context, conversationID string,
	assembly domain.Assembly) error {
	payload, err := json.Marshal(assembly)
	if err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx,
		`UPDATE conversations SET assembly = $2, updated_at = now() WHERE id = $1`,
		conversationID, payload); err != nil {
		if platformdb.IsSerializationFailure(err) {
			return platformdb.ErrConflict
		}
		return fmt.Errorf("write assembly: %w", err)
	}
	return nil
}

func decodeAssembly(raw []byte) domain.Assembly {
	var assembly domain.Assembly
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "{}" {
		return assembly
	}
	if err := json.Unmarshal(raw, &assembly); err != nil {
		return domain.Assembly{}
	}
	return assembly
}

// scanner is one row, read column by column: a query and the scan of its result share a reader.
type scanner interface {
	Scan(dest ...any) error
}
