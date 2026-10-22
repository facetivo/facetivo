package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// AgentAccess answers the one question every agent route asks before it does anything: how did
// this person reach this agent? Owner, a grant to them or a group they belong to, open to the
// platform, or not at all. The list query and the single-agent check share the rule; if they
// drifted, a page could show an agent the API then refuses.
func (s *Store) AgentAccess(ctx context.Context, agentID, userID string) (domain.AgentAccess, error) {
	if userID == "" {
		return "", nil
	}
	var access string
	err := s.db.QueryRowContext(ctx, `
		SELECT CASE
			WHEN a.owner_id = $2 THEN 'owner'
			WHEN a.visibility = 'platform' THEN 'platform'
			WHEN EXISTS (
				SELECT 1 FROM agent_grants g
				WHERE g.agent_id = a.id
				  AND ((g.principal_type = 'user' AND g.principal_id = $2)
				    OR (g.principal_type = 'group' AND g.principal_id IN (
				          SELECT m.group_id FROM group_members m WHERE m.user_id = $2)))
			) THEN 'shared'
			ELSE ''
		END
		FROM agents a WHERE a.id = $1`, agentID, userID).Scan(&access)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("check agent access: %w", err)
	}
	return domain.AgentAccess(access), nil
}

// AgentGrants is who may use one agent, with names rather than uuids.
func (s *Store) AgentGrants(ctx context.Context, agentID string) ([]domain.AgentGrant, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.principal_type, g.principal_id,
			COALESCE(CASE g.principal_type WHEN 'user' THEN u.name ELSE t.name END, '')
		FROM agent_grants g
		LEFT JOIN users u ON g.principal_type = 'user' AND u.id = g.principal_id
		LEFT JOIN groups t ON g.principal_type = 'group' AND t.id = g.principal_id
		WHERE g.agent_id = $1
		ORDER BY g.principal_type, 3`, agentID)
	if err != nil {
		return nil, fmt.Errorf("list agent grants: %w", err)
	}
	defer rows.Close()

	grants := make([]domain.AgentGrant, 0, 4)
	for rows.Next() {
		var grant domain.AgentGrant
		if err := rows.Scan(&grant.PrincipalType, &grant.PrincipalID, &grant.Name); err != nil {
			return nil, fmt.Errorf("scan agent grant: %w", err)
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

// ReplaceAgentGrants writes the whole list. A page showing four names and a request saying "these
// four" is one decision; a diff would need a way to name a removal, which is what the list already
// does.
func (s *Store) ReplaceAgentGrants(ctx context.Context, agentID, grantedBy string,
	grants []domain.AgentGrant) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin agent grant replace: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM agent_grants WHERE agent_id = $1`, agentID); err != nil {
		return fmt.Errorf("clear agent grants: %w", err)
	}

	var author any
	if grantedBy != "" {
		author = grantedBy
	}
	for _, grant := range grants {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO agent_grants (agent_id, principal_type, principal_id, granted_by)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (agent_id, principal_type, principal_id) DO NOTHING`,
			agentID, string(grant.PrincipalType), grant.PrincipalID, author); err != nil {
			return fmt.Errorf("grant agent to %s: %w", grant.PrincipalType, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit agent grant replace: %w", err)
	}
	return nil
}

// ListGroupsForUser is the group picker for somebody who is not a group administrator: the groups
// they are already in. An administrator is offered every group by the service instead.
func (s *Store) ListGroupsForUser(ctx context.Context, userID, query string, limit int) ([]domain.GroupRef, error) {
	if limit < 1 || limit > 50 {
		limit = 20
	}
	like := "%" + strings.ToLower(strings.TrimSpace(query)) + "%"
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.id, g.name
		FROM groups g
		JOIN group_members m ON m.group_id = g.id AND m.user_id = $1
		WHERE $2 = '' OR lower(g.name) LIKE $3
		ORDER BY lower(g.name) ASC, g.id ASC
		LIMIT $4`, userID, strings.TrimSpace(query), like, limit)
	if err != nil {
		return nil, fmt.Errorf("list groups for user: %w", err)
	}
	defer rows.Close()

	items := make([]domain.GroupRef, 0, limit)
	for rows.Next() {
		var group domain.GroupRef
		if err := rows.Scan(&group.ID, &group.Name); err != nil {
			return nil, fmt.Errorf("scan group ref: %w", err)
		}
		items = append(items, group)
	}
	return items, rows.Err()
}
