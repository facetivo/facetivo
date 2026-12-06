package agents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/business/contentlanguage"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// ErrNameTaken is an agent whose name is already in use in the same space. A name is how a person
// picks an agent out of a list, so it is unique rather than disambiguated by id.
var ErrNameTaken = errors.New("agent name already in use")

// Repo is this module's own access to its tables: the agents and who may use them.
type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

const agentColumns = `a.id, a.owner_id, COALESCE(a.group_id::text, ''), u.name, a.name, a.description,
	a.system_prompt,
	a.default_locale, a.icon, a.provider_id, a.model_id, a.context_window, a.reasoning_effort,
	a.tools, a.asks, a.starters, a.visibility, a.version, a.created_at, a.updated_at, a.data_scope IS NOT NULL, a.external_tools`

// Write is what a form sends. It carries the whole configuration because an agent has no
// partial state worth saving: a half-updated prompt is a run waiting to behave differently from
// what its author meant.
type Write struct {
	Name            map[string]string
	Description     map[string]string
	SystemPrompt    string
	DefaultLocale   string
	Icon            string
	ProviderID      string
	ModelID         string
	ContextWindow   int
	ReasoningEffort domain.ReasoningEffort
	Tools           []string
	ExternalTools   []string
	Asks            bool
	Starters        map[string][]string
	Visibility      domain.AgentVisibility
	// GroupID is the home the agent is created in; empty is personal.
	GroupID string
}

// agentVisibility is the one answer to "which agents may this person use": their own, the ones a
// grant names them or a group they belong to in, and the ones open to the platform. Written once
// because the page and the count have to agree — a total that counts a different set is a last page
// that is short for no reason.
const agentVisibility = `((a.owner_id = $1 AND a.group_id IS NULL)
	   OR (a.group_id = ANY($2::uuid[]))
	   OR a.visibility = 'platform'
	   OR EXISTS (
	        SELECT 1 FROM agent_grants g
	        WHERE g.agent_id = a.id
	          AND ((g.principal_type = 'user' AND g.principal_id = $1)
	            OR (g.principal_type = 'group' AND g.principal_id IN (
	                  SELECT m.group_id FROM group_members m WHERE m.user_id = $1)))
	   ))`

// AgentListParams is one page of what a person may use. There is no query: an agent is picked by
// name from a list somebody already narrowed by opening it, not by typing into a search box.
type AgentListParams struct {
	UserID        string
	VisibleGroups []string
	// Home narrows the answer to one space — the person's own when it points at the empty string, a
	// group's when it names one. nil is every space, which is what a conversation asking for the
	// agents it may start from wants.
	Home *string
	// Query is what somebody typed into the column's search box.
	Query    string
	Page     int
	PageSize int
}

type AgentListResult struct {
	Items    []domain.Agent
	Total    int
	Page     int
	PageSize int
}

// agentWhere is the visibility rule, optionally narrowed to one home and to a word. The count and
// the page both use it, so a total can never describe a different set than the rows it counts. The
// search reads the name in every language, the description, the model and the author: those are the
// four things somebody types when they are looking for an agent they know exists.
const agentWhere = agentVisibility + `
	   AND ($3::text IS NULL OR coalesce(a.group_id::text, '') = $3)
	   AND ($4 = '' OR EXISTS (
	                  SELECT 1 FROM jsonb_each_text(a.name) AS translation
	                  WHERE strpos(lower(translation.value), lower($4)) > 0
	                )
	                OR EXISTS (
	                  SELECT 1 FROM jsonb_each_text(a.description) AS translation
	                  WHERE strpos(lower(translation.value), lower($4)) > 0
	                )
	                OR strpos(lower(a.model_id), lower($4)) > 0
	                OR strpos(lower(u.name), lower($4)) > 0)`

// ListAgentsFor is every agent this person may use, one page at a time. The access case is the same
// rule the single-agent check uses; the list must not be a second, slightly different answer.
func (r *Repo) ListAgentsFor(ctx context.Context, p AgentListParams) (AgentListResult, error) {
	// The count joins the author because the search can match one: an agent found by who wrote it
	// must be in the total the page count is measured against.
	var total int
	if err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM agents a JOIN users u ON u.id = a.owner_id
		WHERE `+agentWhere,
		p.UserID, platformdb.UUIDArray(p.VisibleGroups), p.Home, p.Query).Scan(&total); err != nil {
		return AgentListResult{}, fmt.Errorf("count agents: %w", err)
	}

	page, pageSize := platformdb.ClampPage(p.Page, p.PageSize)
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+agentColumns+`, CASE
				WHEN a.owner_id = $1 THEN 'owner'
				WHEN a.visibility = 'platform' THEN 'platform'
				ELSE 'shared'
			END AS access
		FROM agents a
		JOIN users u ON u.id = a.owner_id
		WHERE `+agentWhere+`
		ORDER BY (a.owner_id = $1) DESC, a.updated_at DESC, a.id DESC
		LIMIT $5 OFFSET $6`, p.UserID, platformdb.UUIDArray(p.VisibleGroups), p.Home, p.Query,
		pageSize, (page-1)*pageSize)
	if err != nil {
		return AgentListResult{}, fmt.Errorf("list agents: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Agent, 0, pageSize)
	for rows.Next() {
		item, err := scanAgentWithAccess(rows)
		if err != nil {
			return AgentListResult{}, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return AgentListResult{}, err
	}
	return AgentListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (r *Repo) GetAgent(ctx context.Context, id string) (*domain.Agent, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+agentColumns+` FROM agents a JOIN users u ON u.id = a.owner_id WHERE a.id = $1`,
		id)
	return scanAgent(row)
}

func (r *Repo) CreateAgent(ctx context.Context, ownerID string, in Write) (*domain.Agent, error) {
	id := platformdb.NewID()
	now := time.Now().UTC().Truncate(time.Second)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	platformLocale, err := contentlanguage.Lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	if platformLocale != "" {
		in.DefaultLocale = platformLocale
		if strings.TrimSpace(in.Name[platformLocale]) == "" {
			return nil, httpx.ValidationError(map[string]string{"name": contentlanguage.MissingTranslation})
		}
	}
	visibility := in.Visibility
	if !visibility.Valid() {
		visibility = domain.AgentPrivate
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO agents (id, owner_id, group_id, name, name_key, description, system_prompt,
			default_locale, icon, provider_id, model_id, context_window, reasoning_effort,
			tools, asks, starters, visibility, version, created_at, updated_at, external_tools)
		VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15,
			$16, $17, 1, $18, $18, $19)`,
		id, ownerID, in.GroupID, textMap(in.Name), nameKey(in), textMap(in.Description),
		in.SystemPrompt, in.DefaultLocale, in.Icon, in.ProviderID, in.ModelID,
		in.ContextWindow, string(in.ReasoningEffort), toolList(in.Tools), in.Asks,
		starterSets(in.Starters), string(visibility), now, toolList(append([]string{}, in.ExternalTools...)))
	if err != nil {
		switch {
		case platformdb.IsUniqueViolation(err):
			return nil, ErrNameTaken
		case platformdb.IsForeignKeyViolation(err):
			return nil, fmt.Errorf("unknown provider: %w", platformdb.ErrNotFound)
		}
		return nil, fmt.Errorf("create agent: %w", err)
	}
	if err := contentlanguage.Validate(ctx, tx, platformLocale, "agent", id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetAgent(ctx, id)
}

func (r *Repo) UpdateAgent(ctx context.Context, id string, in Write,
	expectedVersion int64) (*domain.Agent, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	platformLocale, err := contentlanguage.Lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	if platformLocale != "" {
		in.DefaultLocale = platformLocale
		if strings.TrimSpace(in.Name[platformLocale]) == "" {
			return nil, httpx.ValidationError(map[string]string{"name": contentlanguage.MissingTranslation})
		}
	}
	visibility := in.Visibility
	if !visibility.Valid() {
		visibility = domain.AgentPrivate
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE agents SET
			name             = $1,
			name_key         = $2,
			description      = $3,
			system_prompt    = $4,
			default_locale   = $5,
			icon             = $6,
			provider_id      = $7,
			model_id         = $8,
			context_window   = $9,
			reasoning_effort = $10,
			tools            = $11,
			asks             = $12,
			starters         = $13,
			visibility       = $14,
			version          = version + 1,
			updated_at       = $15,
			external_tools   = $18
	WHERE id = $16 AND version = $17`,
		textMap(in.Name), nameKey(in), textMap(in.Description), in.SystemPrompt,
		in.DefaultLocale, in.Icon, in.ProviderID, in.ModelID, in.ContextWindow,
		string(in.ReasoningEffort), toolList(in.Tools), in.Asks, starterSets(in.Starters),
		string(visibility), time.Now().UTC(), id, expectedVersion, toolList(append([]string{}, in.ExternalTools...)))
	if err != nil {
		switch {
		case platformdb.IsUniqueViolation(err):
			return nil, ErrNameTaken
		case platformdb.IsForeignKeyViolation(err):
			return nil, fmt.Errorf("unknown provider: %w", platformdb.ErrNotFound)
		}
		return nil, fmt.Errorf("update agent: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM agents WHERE id=$1)`, id).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			return nil, platformdb.ErrNotFound
		}
		return nil, platformdb.ErrConflict
	}
	if err := contentlanguage.Validate(ctx, tx, platformLocale, "agent", id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetAgent(ctx, id)
}

func (r *Repo) DeleteAgent(ctx context.Context, id string, expectedVersion int64) error {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM agents WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete agent: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := r.GetAgent(ctx, id); err != nil {
			return err
		}
		return platformdb.ErrConflict
	}
	return nil
}

func scanAgent(row scanner) (*domain.Agent, error) {
	return scanAgentRow(row, false)
}

func scanAgentWithAccess(row scanner) (*domain.Agent, error) {
	return scanAgentRow(row, true)
}

func scanAgentRow(row scanner, withAccess bool) (*domain.Agent, error) {
	var (
		item          domain.Agent
		effort        string
		visibility    string
		access        string
		name          []byte
		description   []byte
		tools         []byte
		externalTools []byte
		starters      []byte
	)
	dest := []any{&item.ID, &item.OwnerID, &item.GroupID, &item.OwnerName, &name, &description,
		&item.SystemPrompt, &item.DefaultLocale, &item.Icon, &item.Provider, &item.ModelID,
		&item.ContextWindow, &effort, &tools, &item.Asks, &starters, &visibility,
		&item.Version, &item.CreatedAt, &item.UpdatedAt, &item.CustomDataScope, &externalTools}
	if withAccess {
		dest = append(dest, &access)
	}
	err := row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan agent: %w", err)
	}
	item.ReasoningEffort = domain.ReasoningEffort(effort)
	item.Visibility = domain.AgentVisibility(visibility)
	item.Access = domain.AgentAccess(access)
	item.Name = decodeTextMap(name)
	item.Description = decodeTextMap(description)
	item.Tools = decodeToolList(tools)
	item.ExternalTools = append([]string{}, decodeToolList(externalTools)...)
	item.Starters = decodeStarterSets(starters)
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

// nameKey is the unique part of the name: the value in the agent's default language. The other
// languages are reading copies and do not get a second unique name.
func nameKey(in Write) string {
	return strings.TrimSpace(in.Name[in.DefaultLocale])
}

// toolList is an allowlist as the jsonb the schema stores. Nil is JSON null — "every tool" — and an
// empty list is an empty array — "no tools". They are different answers, so they are different
// values; collapsing them would make a page unable to say which one it is showing.

// textMap is a language map as jsonb. Every authored string uses it; the empty map is "nothing
// written in any language", and the default locale supplies the fallback at read time.

// starterSets is a language map without a "*" bucket: the agent's default locale is the fallback.

func toolList(values []string) []byte                  { return platformdb.EncodeList(values) }
func decodeToolList(raw []byte) []string               { return platformdb.DecodeList(raw) }
func textMap(values map[string]string) []byte          { return platformdb.EncodeTextMap(values) }
func decodeTextMap(raw []byte) map[string]string       { return platformdb.DecodeTextMap(raw) }
func starterSets(values map[string][]string) []byte    { return platformdb.EncodeSets(values) }
func decodeStarterSets(raw []byte) map[string][]string { return platformdb.DecodeSets(raw) }

// scanner is one row, read column by column: a query and the scan of its result share a reader.
type scanner interface {
	Scan(dest ...any) error
}
