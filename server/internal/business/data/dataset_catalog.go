package data

import (
	"context"
	"fmt"
	"strings"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// ReachableDatasets is what this workspace may ask, which is what `dataset_list` hands a run. A
// personal workspace uses the person's own grants; a group workspace uses that group's, and never the
// person's — a permission somebody holds as themselves is not a permission of the group they happen
// to be working in.
//
// Filtered by the rule a question is checked against — enabled, and either unrestricted or granted —
// so the list cannot name a dataset the call it invites would then refuse. Projected rather than
// loaded: a listing is a short answer, and one dataset's columns are `dataset_describe`'s business.
//
// The connection's slug is coalesced for the same reason `datasetColumns` coalesces it: a table
// dataset has no connection, and the column is NULL rather than empty.
func (r *Repo) ReachableDatasets(ctx context.Context, actorID, groupID string) ([]domain.DatasetSummary, error) {
	clause, args := datasetListWhere(datasetExecutionScope(ctx, actorID, groupID))
	rows, err := r.db.QueryContext(ctx, platformdb.Parametrize(`
		SELECT d.slug, d.name, d.description, d.kind, COALESCE(s.slug, ''),
			(SELECT COUNT(1) FROM dataset_columns c WHERE c.dataset_id = d.id),
			(SELECT COUNT(1) FROM dataset_measures m WHERE m.dataset_id = d.id),
			COALESCE(d.domain_id::text, ''), COALESCE(dd.name, '')
		FROM datasets d
		LEFT JOIN datasources s ON s.id = d.datasource_id
		LEFT JOIN dataset_domains dd ON dd.id = d.domain_id `+clause+`
		ORDER BY lower(d.name), d.slug`), args...)
	if err != nil {
		return nil, fmt.Errorf("list reachable datasets: %w", err)
	}
	defer rows.Close()

	items := make([]domain.DatasetSummary, 0, 8)
	for rows.Next() {
		var item domain.DatasetSummary
		if err := rows.Scan(&item.Slug, &item.Name, &item.Description, &item.Kind,
			&item.DataSource, &item.ColumnCount, &item.MeasureCount, &item.DomainID, &item.DomainName); err != nil {
			return nil, fmt.Errorf("scan reachable dataset: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

type DatasetListParams struct {
	DomainID     *string
	Query        string
	DataSourceID string
	Home         *string
	// VisibleTo is who is looking. When it is set, the list holds only what that person may ask —
	// switched on, and either open to everybody or granted to them — because what a reader may see
	// and what a reader may ask should be the same list. Empty lists everything, which is what a page
	// that manages datasets needs: it cannot hide the switched off or the restricted.
	VisibleTo string
	// VisibleGroups is the groups that reader may see, which is what makes a shared dataset visible
	// to somebody who is not in its home. Filled when VisibleTo is.
	VisibleGroups []string
	// IgnoreAdmission is used only to let group editors choose among datasets the group can access.
	IgnoreAdmission bool
	// DataScopeAgentID is resolved from the server's conversation record.
	DataScopeAgentID string
	Page             int
	PageSize         int
}

func datasetExecutionScope(ctx context.Context, actorID, groupID string) DatasetListParams {
	p := DatasetListParams{Home: &groupID, VisibleTo: actorID}
	if run, ok := tooling.RuntimeFrom(ctx); ok && run.Actor != nil && run.Actor.ID == actorID && run.GroupID == groupID {
		p.DataScopeAgentID = run.DataScopeAgentID
	}
	return p
}

type DatasetListResult struct {
	Items    []domain.Dataset
	Total    int
	Page     int
	PageSize int
}

// DatasetReach reports the user and group grants, including those inherited from the domain.
func (r *Repo) DatasetReach(ctx context.Context, ids []string, actorID string,
	groups []string) (direct, viaGroup map[string]bool, err error) {
	direct, viaGroup = map[string]bool{}, map[string]bool{}
	if len(ids) == 0 {
		return direct, viaGroup, nil
	}
	// The groups arrive resolved: this reads grants, it does not decide who somebody is.
	rows, err := r.db.QueryContext(ctx, `
		SELECT g.dataset_id::text,
		       bool_or(g.principal_type = 'user' AND g.principal_id = $2),
		       bool_or(g.principal_type = 'group' AND g.principal_id = ANY($3::uuid[]))
		FROM dataset_effective_grants g
		WHERE g.dataset_id = ANY($1::uuid[])
		GROUP BY g.dataset_id`, platformdb.UUIDArray(ids), actorID, platformdb.UUIDArray(groups))
	if err != nil {
		return nil, nil, fmt.Errorf("dataset reach: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var asSelf, asGroup bool
		if err := rows.Scan(&id, &asSelf, &asGroup); err != nil {
			return nil, nil, fmt.Errorf("scan dataset reach: %w", err)
		}
		if asSelf {
			direct[id] = true
		}
		if asGroup {
			viaGroup[id] = true
		}
	}
	return direct, viaGroup, rows.Err()
}

func (r *Repo) ListDatasets(ctx context.Context, p DatasetListParams) (DatasetListResult, error) {
	clause, args := datasetListWhere(p)

	var total int
	if err := r.db.QueryRowContext(ctx, platformdb.Parametrize(
		`SELECT COUNT(1) FROM datasets d `+clause), args...).Scan(&total); err != nil {
		return DatasetListResult{}, fmt.Errorf("count datasets: %w", err)
	}

	page, pageSize := platformdb.ClampPage(p.Page, p.PageSize)
	rows, err := r.db.QueryContext(ctx, platformdb.Parametrize(
		`SELECT `+datasetMetadataColumns+` `+datasetFrom+
			clause+` ORDER BY d.domain_id IS NULL, lower(COALESCE(dd.name, '')), d.domain_id, lower(d.name), d.id LIMIT ? OFFSET ?`),
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return DatasetListResult{}, fmt.Errorf("list datasets: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Dataset, 0, pageSize)
	for rows.Next() {
		item, err := scanDataset(rows)
		if err != nil {
			return DatasetListResult{}, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return DatasetListResult{}, err
	}
	return DatasetListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// datasetListWhere is the narrowing a listing searches with, and what it binds in order.
//
// Split out because it is the part that is easy to lose: a list that quietly stopped narrowing to one
// person's grants returns rows that look exactly like rows somebody may ask about, and nothing about
// the answer says which happened. The placeholders are `?` and are numbered by `parametrize`, so the
// order of the arguments here is the order the clauses are written in.
func datasetListWhere(p DatasetListParams) (string, []any) {
	var (
		where []string
		args  []any
	)
	if q := strings.TrimSpace(p.Query); q != "" {
		// The wildcards in what somebody typed are escaped, so a search for "50%" looks for the
		// characters rather than for everything after a 50.
		escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q)
		like := "%" + strings.ToLower(escaped) + "%"
		where = append(where, `(lower(d.name) LIKE ? ESCAPE '\' OR lower(d.slug) LIKE ? ESCAPE '\'
			OR lower(d.table_name) LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like)
	}
	if id := strings.TrimSpace(p.DataSourceID); id != "" {
		where = append(where, `d.datasource_id = ?`)
		args = append(args, id)
	}
	if p.DomainID != nil {
		if *p.DomainID == "" {
			where = append(where, "d.domain_id IS NULL")
		} else {
			where = append(where, "d.domain_id = ?::uuid")
			args = append(args, *p.DomainID)
		}
	}
	if visible := strings.TrimSpace(p.VisibleTo); visible != "" {
		grant := `((g.principal_type = 'user' AND g.principal_id = ?)
			OR (g.principal_type = 'group' AND g.principal_id = ANY(?::uuid[])))`
		grantArgs := []any{visible, platformdb.UUIDArray(p.VisibleGroups)}
		if p.Home != nil {
			if *p.Home == "" {
				grant = `(g.principal_type = 'user' AND g.principal_id = ?)`
				grantArgs = []any{visible}
			} else {
				grant = `(g.principal_type = 'group' AND g.principal_id = ?::uuid)`
				grantArgs = []any{*p.Home}
			}
		}
		where = append(where, `d.enabled AND (NOT d.restricted
			OR EXISTS (SELECT 1 FROM dataset_effective_grants g WHERE g.dataset_id = d.id AND `+grant+`))`)
		args = append(args, grantArgs...)
		if p.Home != nil && !p.IgnoreAdmission {
			groupAdmits := func(group string) string {
				return `NOT EXISTS (
				SELECT 1 FROM group_data_admission ga WHERE ga.group_id = ` + group + ` AND ga.mode = 'selected'
				AND NOT EXISTS (SELECT 1 FROM group_admitted_datasets ad WHERE ad.group_id = ga.group_id AND ad.dataset_id = d.id)
				AND NOT EXISTS (SELECT 1 FROM group_admitted_domains ad WHERE ad.group_id = ga.group_id AND ad.domain_id = d.domain_id)
			)`
			}
			if p.DataScopeAgentID != "" {
				where = append(where, `EXISTS (SELECT 1 FROM agents scope_agent
					WHERE scope_agent.id = ?::uuid AND scope_agent.group_id = NULLIF(?, '')::uuid
					AND CASE WHEN scope_agent.data_scope IS NULL THEN `+groupAdmits("scope_agent.group_id")+`
					ELSE jsonb_exists(scope_agent.data_scope->'datasetIds', d.id::text)
					OR jsonb_exists(scope_agent.data_scope->'domainIds', d.domain_id::text) END)`)
				args = append(args, p.DataScopeAgentID, *p.Home)
			} else if *p.Home != "" {
				where = append(where, groupAdmits("?::uuid"))
				args = append(args, *p.Home)
			}
		}
	}
	if len(where) == 0 {
		return "", args
	}
	return "WHERE " + strings.Join(where, " AND "), args
}

// GetDataset reads one dataset with its columns and measures. The children come from two more
// queries rather than a join because they are two shapes, and a joined cross product would need
// de-duplicating by hand.
