package contentlanguage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Read one statement's snapshot for both the platform review and a resource write.
// PostgreSQL folds candidate agent names exactly as the unique constraint does
// and keeps the existing review order under the database's collation.
const translationRows = `
	WITH target AS (
		SELECT CASE WHEN $2::text IN ('agent', 'dataset', 'dashboard') THEN NULLIF($3::text, '')::uuid END AS id
	)
	SELECT 'agent' AS kind, a.id::text, a.name_key, '' AS path,
		jsonb_build_object('name', a.name, 'description', a.description, 'starters', a.starters) AS content,
		a.owner_id::text, COALESCE(lower(a.name ->> $1::text), '') AS folded_name,
		COALESCE(NULLIF(u.name, ''), u.username), COALESCE(g.name, '')
	FROM agents a JOIN users u ON u.id = a.owner_id LEFT JOIN groups g ON g.id = a.group_id
	WHERE $2 IN ('', 'agent') AND ($3 = '' OR a.id = (SELECT id FROM target))
	UNION ALL
	SELECT 'dataset', d.id::text, d.name, 'columns[' || c.position || '] (' || c.name || ')',
		c.column_schema || jsonb_build_object('labels', c.labels, 'description', c.description), '', '', '', ''
	FROM datasets d JOIN dataset_columns c ON c.dataset_id = d.id
	WHERE $2 IN ('', 'dataset') AND ($3 = '' OR d.id = (SELECT id FROM target))
	UNION ALL
	SELECT 'dataset', d.id::text, d.name, 'measures[' || m.position || '] (' || m.name || ')',
		jsonb_build_object('labels', m.labels, 'description', m.description), '', '', '', ''
	FROM datasets d JOIN dataset_measures m ON m.dataset_id = d.id
	WHERE $2 IN ('', 'dataset') AND ($3 = '' OR d.id = (SELECT id FROM target))
	UNION ALL
	SELECT 'dashboard', d.id::text, d.name, '',
		jsonb_build_object('panels', d.body -> 'panels', 'sections', d.body -> 'sections'), '', '', '', ''
	FROM dashboards d
	WHERE $2 IN ('', 'dashboard') AND ($3 = '' OR d.id = (SELECT id FROM target))
	UNION ALL
	SELECT 'role', r.key, r.key, '',
		jsonb_build_object('name', jsonb_object_agg(t.locale, t.name) FILTER (WHERE t.locale IS NOT NULL),
			'description', jsonb_object_agg(t.locale, t.description) FILTER (WHERE t.locale IS NOT NULL)), '', '', '', ''
	FROM roles r LEFT JOIN role_translations t ON t.role_key = r.key
	WHERE $2 IN ('', 'role') AND $3 IN ('', r.key) AND NOT r.builtin
	GROUP BY r.key
	ORDER BY kind, name_key, id, path`

const updateDashboardLocales = `
	WITH changed AS (
		UPDATE dashboards d SET body = updated.body, version = d.version + 1
		FROM (
			SELECT board.id, jsonb_set(board.body, '{panels}', panels.value) AS body
			FROM dashboards board
			CROSS JOIN LATERAL (
				SELECT jsonb_agg(
					CASE WHEN p.value ?| ARRAY['title', 'labels', 'defaultLocale']
						THEN jsonb_set(p.value, '{defaultLocale}', to_jsonb($1::text)) ELSE p.value END ORDER BY p.position
				) AS value
				FROM jsonb_array_elements(CASE WHEN jsonb_typeof(board.body -> 'panels') = 'array'
					THEN board.body -> 'panels' END) WITH ORDINALITY AS p(value, position)
			) panels
			WHERE panels.value IS NOT NULL
		) updated
		WHERE d.id = updated.id AND d.body <> updated.body
		RETURNING d.id, d.version, d.name, d.description, d.body, d.published
	)
	INSERT INTO dashboard_versions (dashboard_id, version, name, description, body, created_at)
	SELECT id, version, name, description, body, clock_timestamp()
	FROM changed
	WHERE published`

// Plain text is shared by all readers. Optional fields with no written translation inherit their label.
func missingTranslation(value any, locale string, required, list bool) bool {
	switch value := value.(type) {
	case string:
		return required && strings.TrimSpace(value) == ""
	case map[string]any:
		anyWritten := false
		for language, translation := range value {
			written := false
			if list {
				items, _ := translation.([]any)
				written = slices.ContainsFunc(items, hasText)
			} else {
				written = hasText(translation)
			}
			if !written {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(language), locale) {
				return false
			}
			anyWritten = true
		}
		return required || anyWritten
	default:
		return required
	}
}

func hasText(value any) bool {
	text, _ := value.(string)
	return strings.TrimSpace(text) != ""
}

func entries(value any) []any {
	items, _ := value.([]any)
	return items
}

func missingFields(kind, path, locale string, content map[string]any) []string {
	var fields []string
	check := func(path string, value any, required, list bool) {
		if missingTranslation(value, locale, required, list) {
			fields = append(fields, path)
		}
	}
	switch kind {
	case "agent":
		check("name", content["name"], true, false)
		check("description", content["description"], false, false)
		check("starters", content["starters"], false, true)
	case "dataset":
		var visit func(string, map[string]any)
		visit = func(path string, node map[string]any) {
			check(path+".labels", node["labels"], false, false)
			check(path+".description", node["description"], false, false)
			for i, field := range entries(node["fields"]) {
				child, _ := field.(map[string]any)
				name, _ := child["name"].(string)
				visit(fmt.Sprintf("%s.fields[%d] (%s)", path, i, name), child)
			}
			for _, key := range []string{"element", "key", "value"} {
				if child, ok := node[key].(map[string]any); ok {
					visit(path+"."+key, child)
				}
			}
		}
		visit(path, content)
	case "dashboard":
		for i, item := range entries(content["panels"]) {
			panel, _ := item.(map[string]any)
			prefix := fmt.Sprintf("panels[%d].", i)
			check(prefix+"title", panel["title"], false, false)
			labels, _ := panel["labels"].(map[string]any)
			for key, value := range labels {
				check(prefix+"labels."+key, value, false, false)
			}
		}
		for i, item := range entries(content["sections"]) {
			section, _ := item.(map[string]any)
			for j, item := range entries(section["filters"]) {
				filter, _ := item.(map[string]any)
				check(fmt.Sprintf("sections[%d].filters[%d].name", i, j), filter["name"], false, false)
			}
		}
	case "role":
		check("translations."+locale+".name", content["name"], true, false)
		check("translations."+locale+".description", content["description"], false, false)
	}
	return fields
}

func translationGaps(ctx context.Context, db queryer, locale, kind, id string) ([]Gap, error) {
	rows, err := db.QueryContext(ctx, translationRows, locale, kind, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	gaps := []Gap{}
	type nameKey struct{ ownerID, folded string }
	agentNames := map[nameKey][]Gap{}
	order := map[Gap]int{}
	for rows.Next() {
		var resource Gap
		var path, ownerID, folded string
		var raw []byte
		if err := rows.Scan(&resource.Kind, &resource.ID, &resource.Name, &path, &raw, &ownerID, &folded,
			&resource.OwnerName, &resource.SpaceName); err != nil {
			return nil, err
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, fmt.Errorf("read translations for %s %s: %w", resource.Kind, resource.ID, err)
		}
		content, _ := value.(map[string]any)
		if _, exists := order[resource]; !exists {
			order[resource] = len(order)
		}
		for _, field := range missingFields(resource.Kind, path, locale, content) {
			gap := resource
			gap.Field = field
			gaps = append(gaps, gap)
		}
		if kind == "" && folded != "" && !missingTranslation(content["name"], locale, true, false) {
			resource.Field = "duplicateName"
			key := nameKey{ownerID, folded}
			agentNames[key] = append(agentNames[key], resource)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, duplicates := range agentNames {
		if len(duplicates) > 1 {
			gaps = append(gaps, duplicates...)
		}
	}
	if kind == "" {
		slices.SortFunc(gaps, func(a, b Gap) int {
			fieldA, fieldB := a.Field, b.Field
			a.Field, b.Field = "", ""
			return cmp.Or(cmp.Compare(order[a], order[b]), cmp.Compare(fieldA, fieldB))
		})
	}
	return gaps, nil
}

func Validate(ctx context.Context, tx *sql.Tx, locale, kind, id string) error {
	if locale == "" {
		return nil
	}
	gaps, err := translationGaps(ctx, tx, locale, kind, id)
	if err != nil {
		return err
	}
	if len(gaps) == 0 {
		return nil
	}
	fields := make(map[string]string, len(gaps))
	for _, gap := range gaps {
		fields[gap.Field] = MissingTranslation
	}
	return httpx.ValidationError(fields)
}

func review(ctx context.Context, db queryer, locale string) (Review, error) {
	gaps, err := translationGaps(ctx, db, locale, "", "")
	if err != nil {
		return Review{}, err
	}
	return Review{Gaps: gaps[:min(len(gaps), 100)], Total: len(gaps)}, nil
}
