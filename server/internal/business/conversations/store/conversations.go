package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

// NewRepoOn is the same repository over a connection that already exists — the read-only view a
// snapshot reads, where every read has to come from one moment.
func NewRepoOn(conn platformdb.Conn) *Repo { return &Repo{db: conn} }

const conversationColumns = `c.id, COALESCE(c.group_id::text, ''), c.title, c.provider_id, c.model_id, c.context_window,
	c.reasoning_effort, c.system_prompt, c.created_by, c.agent_id, c.agent_name, c.agent_version,
	c.agent_default_locale, c.tools, c.asks, c.starters, c.version, c.created_at, c.updated_at,
	COALESCE(c.data_scope_agent_id::text, ''), c.handbook_defaults,
	(c.external_thread_key IS NOT NULL OR c.external_peer_key IS NOT NULL), c.channel_private, c.external_tools`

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
	ExternalTools      []string
	Asks               bool
	Starters           map[string][]string
	HandbookDefaults   domain.HandbookDefaults
	ExternalThreadKey  string
	IntegrationRunKey  string
	ChannelPrivate     bool
	Assembly           *domain.Assembly
}

// ListConversations returns only the caller's threads, in one space: a workbench history is
// personal, not a shared workspace. A conversation started in a group is still the person's — the
// group is where it was asked, not who may read it — so `groupID` narrows the list and never widens
// it. An empty one is the person's own space, which is `group_id IS NULL`.
//
// A page is taken from a place in the order, not from an offset: `cursor` is the id of the
// last row already shown, and the page after it is whatever sorts below it by (updated_at,
// id). Offsets shift under a reader whenever a conversation is touched.
func (r *Repo) ListConversations(ctx context.Context, userID, cursor, groupID, search, agentID string,
	limit int) ([]domain.Conversation, error) {
	query := `SELECT ` + conversationColumns + ` FROM conversations c WHERE c.created_by = $1 AND NOT c.channel_private`
	args := []any{userID}
	if groupID == "" {
		query += ` AND c.group_id IS NULL`
	} else {
		args = append(args, groupID)
		query += fmt.Sprintf(` AND c.group_id = $%d::uuid`, len(args))
	}
	if search != "" {
		args = append(args, search)
		query += fmt.Sprintf(` AND strpos(lower(c.title), lower($%d)) > 0`, len(args))
	}
	if agentID != "" {
		args = append(args, agentID)
		query += fmt.Sprintf(` AND c.agent_id = $%d::uuid`, len(args))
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

func (r *Repo) GetConversation(ctx context.Context, id string) (*domain.Conversation, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+conversationColumns+` FROM conversations c WHERE c.id = $1`, id)
	return scanConversation(row)
}

func (r *Repo) ExternalConversation(ctx context.Context, userID, key string) (*domain.Conversation, error) {
	return scanConversation(r.db.QueryRowContext(ctx,
		`SELECT `+conversationColumns+` FROM conversations c WHERE c.created_by=$1 AND c.external_thread_key=$2`, userID, key))
}

func (r *Repo) CreateConversation(ctx context.Context, userID string, in ConversationWrite) (*domain.Conversation, error) {
	id, _, err := createConversationRow(ctx, r.db, userID, in)
	if err != nil {
		return nil, err
	}
	if in.ExternalThreadKey != "" {
		return r.ExternalConversation(ctx, userID, in.ExternalThreadKey)
	}
	return r.GetConversation(ctx, id)
}

type conversationInserter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func createConversationRow(ctx context.Context, db conversationInserter, userID string, in ConversationWrite) (string, bool, error) {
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
	defaults, err := json.Marshal(in.HandbookDefaults)
	if err != nil {
		return "", false, fmt.Errorf("encode handbook defaults: %w", err)
	}
	install := in.Assembly
	if install == nil {
		install = &domain.Assembly{Playbook: in.HandbookDefaults.PlaybookID, Guidelines: in.HandbookDefaults.GuidelineIDs}
	}
	assembly, err := json.Marshal(install)
	if err != nil {
		return "", false, fmt.Errorf("encode initial assembly: %w", err)
	}
	result, err := db.ExecContext(ctx, `
		INSERT INTO conversations (id, group_id, title, provider_id, model_id, context_window,
			reasoning_effort, system_prompt, created_by, agent_id, agent_name, agent_version,
			agent_default_locale, tools, asks, starters, version, created_at, updated_at, data_scope_agent_id,
			handbook_defaults, assembly, external_thread_key, integration_run_key, channel_private, external_tools)
		VALUES ($1, NULLIF($2, '')::uuid, $3, $4, $5, $6, $7, $8, $9, $10::uuid, $11, $12, $13, $14, $15,
			$16, 1, $17, $17, CASE WHEN $2 = '' THEN NULL ELSE $10::uuid END, $18, $19, NULLIF($20, ''), NULLIF($21, ''), $22, $23)
		ON CONFLICT DO NOTHING`,
		id, in.GroupID, in.Title, in.ProviderID, in.ModelID, in.ContextWindow,
		string(in.ReasoningEffort), in.SystemPrompt, userID, agentID, in.AgentName,
		in.AgentVersion, agentDefaultLocale, platformdb.EncodeList(in.Tools), in.Asks,
		platformdb.EncodeSets(in.Starters), now, defaults, assembly, in.ExternalThreadKey, in.IntegrationRunKey, in.ChannelPrivate, platformdb.EncodeList(append([]string{}, in.ExternalTools...)))
	if err != nil {
		if platformdb.IsForeignKeyViolation(err) {
			return "", false, fmt.Errorf("unknown provider: %w", platformdb.ErrNotFound)
		}
		return "", false, fmt.Errorf("create conversation: %w", err)
	}
	count, err := result.RowsAffected()
	return id, count > 0, err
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
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int64
	if err = tx.QueryRowContext(ctx, `SELECT version FROM conversations WHERE id=$1 FOR UPDATE`, id).Scan(&version); errors.Is(err, sql.ErrNoRows) {
		return platformdb.ErrNotFound
	} else if err != nil {
		return err
	}
	if version != expectedVersion {
		return platformdb.ErrConflict
	}

	if err := archiveIntegrationRuns(ctx, tx, id); err != nil {
		return fmt.Errorf("archive integration run outcomes: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM conversations WHERE id=$1`, id); err != nil {
		return fmt.Errorf("delete conversation: %w", err)
	}
	return tx.Commit()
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

func scanConversation(row scanner) (*domain.Conversation, error) {
	var (
		item          domain.Conversation
		effort        string
		provider      sql.NullString
		created       sql.NullString
		agentID       sql.NullString
		tools         []byte
		externalTools []byte
		starters      []byte
		handbook      []byte
	)
	err := row.Scan(&item.ID, &item.GroupID, &item.Title, &provider, &item.ModelID, &item.ContextWindow,
		&effort, &item.SystemPrompt, &created, &agentID, &item.AgentName, &item.AgentVersion,
		&item.AgentDefaultLocale, &tools, &item.Asks, &starters, &item.Version,
		&item.CreatedAt, &item.UpdatedAt, &item.DataScopeAgentID, &handbook, &item.ExternalThread, &item.ChannelPrivate, &externalTools)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan conversation: %w", err)
	}
	if err := json.Unmarshal(handbook, &item.HandbookDefaults); err != nil {
		return nil, fmt.Errorf("decode conversation handbook defaults: %w", err)
	}
	item.Provider = provider.String
	item.CreatedBy = created.String
	item.AgentID = agentID.String
	item.Tools = platformdb.DecodeList(tools)
	item.ExternalTools = append([]string{}, platformdb.DecodeList(externalTools)...)
	item.Starters = platformdb.DecodeSets(starters)
	item.ReasoningEffort = domain.ReasoningEffort(effort)
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

type scanner interface {
	Scan(dest ...any) error
}
