package promquery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

const maxPatterns = 16

type MetricPattern struct {
	ID           string `json:"id"`
	ConnectionID string `json:"connectionId"`
	Name         string `json:"name"`
	Pattern      string `json:"pattern"`
	Guidance     string `json:"guidance,omitempty"`
	Default      bool   `json:"default"`
}

type WorkspacePatterns struct {
	Limited  bool            `json:"limited"`
	Patterns []MetricPattern `json:"patterns"`
	Version  int64           `json:"version"`
}

type AgentPatterns struct {
	Custom     bool     `json:"custom"`
	PatternIDs []string `json:"patternIds"`
	Version    int64    `json:"version"`
}

type discoveredPattern struct {
	ID           string `json:"id"`
	ConnectionID string `json:"connectionId"`
	Name         string `json:"name"`
	Guidance     string `json:"guidance,omitempty"`
}

func compileMetricPattern(value string) (*regexp.Regexp, error) {
	if len(value) == 0 || len(value) > 160 {
		return nil, errors.New("Enter a metric name pattern up to 160 bytes.")
	}
	_, err := regexp.Compile(value)
	if err != nil {
		return nil, errors.New("Enter a valid RE2 regular expression.")
	}
	return regexp.Compile(`^(?s:` + value + `)$`)
}

func workspacePatternKey(actor, group string) (key, owner string) {
	if group != "" {
		return "group:" + group, ""
	}
	return "user:" + actor, actor
}

func (r repo) workspacePatterns(ctx context.Context, actor, group string) (WorkspacePatterns, error) {
	key, _ := workspacePatternKey(actor, group)
	out := WorkspacePatterns{Patterns: []MetricPattern{}}
	err := scanPatternSettings(r.db.QueryRowContext(ctx,
		`SELECT configuration, version FROM prometheus_workspace_patterns WHERE workspace_key=$1`, key), &out, &out.Version)
	return out, err
}

func (r repo) saveWorkspacePatterns(ctx context.Context, actor, group string, input WorkspacePatterns) (WorkspacePatterns, error) {
	key, owner := workspacePatternKey(actor, group)
	raw, err := json.Marshal(WorkspacePatterns{Patterns: input.Patterns, Limited: input.Limited})
	if err != nil {
		return WorkspacePatterns{}, err
	}
	const insert = `INSERT INTO prometheus_workspace_patterns (workspace_key,group_id,owner_id,configuration)
		VALUES ($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4)
		ON CONFLICT DO NOTHING RETURNING version`
	const update = `UPDATE prometheus_workspace_patterns SET configuration=$4,version=version+1
		WHERE workspace_key=$1 AND group_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid
		  AND owner_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid AND version=$5 RETURNING version`
	input.Version, err = savePatternSettings(ctx, r, input.Version, insert, update, key, group, owner, raw)
	return input, err
}

func (r repo) agentPatterns(ctx context.Context, id, actor, group string) (AgentPatterns, error) {
	out := AgentPatterns{PatternIDs: []string{}}
	err := scanPatternSettings(r.db.QueryRowContext(ctx, `SELECT p.configuration,p.version
		FROM prometheus_agent_patterns p JOIN agents a ON a.id=p.agent_id
		WHERE a.id=$1 AND a.group_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid
		  AND ($2 <> '' OR a.owner_id=$3)`, id, group, actor), &out, &out.Version)
	return out, err
}

func (r repo) saveAgentPatterns(ctx context.Context, agentID string, input AgentPatterns) (AgentPatterns, error) {
	raw, err := json.Marshal(AgentPatterns{Custom: input.Custom, PatternIDs: input.PatternIDs})
	if err != nil {
		return AgentPatterns{}, err
	}
	const insert = `INSERT INTO prometheus_agent_patterns (agent_id,configuration)
		VALUES ($1,$2) ON CONFLICT DO NOTHING RETURNING version`
	const update = `UPDATE prometheus_agent_patterns SET configuration=$2,version=version+1
		WHERE agent_id=$1 AND version=$3 RETURNING version`
	input.Version, err = savePatternSettings(ctx, r, input.Version, insert, update, agentID, raw)
	return input, err
}

func scanPatternSettings(row *sql.Row, out any, version *int64) error {
	var raw []byte
	if err := row.Scan(&raw, version); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	current := *version
	err := json.Unmarshal(raw, out)
	*version = current
	return err
}

func savePatternSettings(ctx context.Context, r repo, version int64, insert, update string, args ...any) (int64, error) {
	statement := insert
	if version > 0 {
		statement = update
		args = append(args, version)
	}
	var next int64
	err := r.db.QueryRowContext(ctx, statement, args...).Scan(&next)
	if errors.Is(err, sql.ErrNoRows) {
		err = httpx.ErrConflict
	}
	return next, err
}

func (s *Service) saveWorkspacePatterns(ctx context.Context, actor *domain.User, group string, input WorkspacePatterns) (WorkspacePatterns, error) {
	prior, err := s.repo.workspacePatterns(ctx, actor.ID, group)
	if err != nil {
		return WorkspacePatterns{}, err
	}
	if prior.Version != input.Version {
		return WorkspacePatterns{}, httpx.ErrConflict
	}
	if input.Patterns == nil || len(input.Patterns) > maxPatterns {
		return WorkspacePatterns{}, httpx.ValidationError(map[string]string{"patterns": "Provide a list of up to 16 metric patterns."})
	}
	connections, err := s.repo.scopedConnections(ctx, group, actor.ID)
	if err != nil {
		return WorkspacePatterns{}, err
	}
	available := make(map[string]bool, len(connections))
	for _, connection := range connections {
		available[connection.ID] = true
	}
	seen := make(map[string]bool, len(input.Patterns))
	fields := map[string]string{}
	for i := range input.Patterns {
		item := &input.Patterns[i]
		path := fmt.Sprintf("patterns.%d.", i)
		id, idErr := uuid.Parse(item.ID)
		if idErr != nil || seen[id.String()] {
			fields[path+"id"] = "Use a unique metric pattern ID."
		}
		item.ID = id.String()
		seen[item.ID] = true
		item.Name = strings.TrimSpace(item.Name)
		item.Pattern = strings.TrimSpace(item.Pattern)
		item.Guidance = strings.TrimSpace(item.Guidance)
		if len(item.Name) == 0 || len(item.Name) > 120 {
			fields[path+"name"] = "Enter a name up to 120 bytes."
		}
		if _, err := compileMetricPattern(item.Pattern); err != nil {
			fields[path+"pattern"] = err.Error()
		}
		if len(item.Guidance) > 600 {
			fields[path+"guidance"] = "Use guidance up to 600 bytes."
		}
		connection, err := uuid.Parse(item.ConnectionID)
		old := slices.IndexFunc(prior.Patterns, func(pattern MetricPattern) bool { return pattern.ID == item.ID })
		if err != nil || (!available[connection.String()] &&
			(old < 0 || prior.Patterns[old].ConnectionID != connection.String())) {
			fields[path+"connectionId"] = "Select a connection available in this workspace."
		}
		item.ConnectionID = connection.String()
	}
	if len(fields) > 0 {
		return WorkspacePatterns{}, httpx.ValidationError(fields)
	}
	return s.repo.saveWorkspacePatterns(ctx, actor.ID, group, input)
}

func (r repo) checkPatternAgent(ctx context.Context, actor, group, id string) error {
	var exists bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM agents
		WHERE id=$1 AND group_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid AND ($2 <> '' OR owner_id=$3))`,
		id, group, actor).Scan(&exists)
	if err == nil && !exists {
		return httpx.ErrNotFound
	}
	return err
}

func (s *Service) saveAgentPatterns(ctx context.Context, actor *domain.User, group, id string, input AgentPatterns) (AgentPatterns, error) {
	workspace, err := s.repo.workspacePatterns(ctx, actor.ID, group)
	if err != nil {
		return AgentPatterns{}, err
	}
	if !input.Custom {
		input.PatternIDs = []string{}
	}
	if input.PatternIDs == nil || len(input.PatternIDs) > maxPatterns {
		return AgentPatterns{}, httpx.ValidationError(map[string]string{"patternIds": "Provide a list of up to 16 metric patterns."})
	}
	for i, value := range input.PatternIDs {
		id, err := uuid.Parse(value)
		if err != nil || !slices.ContainsFunc(workspace.Patterns, func(pattern MetricPattern) bool { return pattern.ID == id.String() }) {
			return AgentPatterns{}, httpx.ValidationError(map[string]string{"patternIds": "Select patterns from the Agent's workspace."})
		}
		input.PatternIDs[i] = id.String()
	}
	slices.Sort(input.PatternIDs)
	input.PatternIDs = slices.Compact(input.PatternIDs)
	return s.repo.saveAgentPatterns(ctx, id, input)
}

func effectivePatterns(workspace WorkspacePatterns, agent AgentPatterns) (bool, []MetricPattern) {
	limited := workspace.Limited || agent.Custom
	patterns := make([]MetricPattern, 0, len(workspace.Patterns))
	for _, item := range workspace.Patterns {
		if agent.Custom && slices.Contains(agent.PatternIDs, item.ID) || !agent.Custom && (!limited || item.Default) {
			patterns = append(patterns, item)
		}
	}
	return limited, patterns
}

func (s *Service) patternsForRun(ctx context.Context, actor *domain.User, group, agentID string) (bool, []MetricPattern, error) {
	workspace, err := s.repo.workspacePatterns(ctx, actor.ID, group)
	if err != nil {
		return false, nil, err
	}
	var agent AgentPatterns
	if agentID != "" {
		agent, err = s.repo.agentPatterns(ctx, agentID, actor.ID, group)
		if err != nil {
			return false, nil, err
		}
	}
	limited, patterns := effectivePatterns(workspace, agent)
	return limited, patterns, nil
}
