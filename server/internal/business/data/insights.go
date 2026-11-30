package data

import (
	"context"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
)

// How much of a page is worth sending: enough to see the shape, few enough to read.
const insightRows = 20

// Insights is the behaviour page: what people opened, and what their conversations did.
//
// The conversation numbers come from the tables that already keep them; a second copy of a fact is a
// second number that can disagree.
type Insights struct {
	Entities      []EntitySummary   `json:"entities"`
	Actions       []ActionSummary   `json:"actions"`
	Conversations ConversationFacts `json:"conversations"`
	Failures      []DatasetFailure  `json:"failures"`
}

// ActionSummary is one affordance over the window: how often it was used, and by how many people.
type ActionSummary struct {
	Target string `json:"target"`
	Count  int    `json:"count"`
	People int    `json:"people"`
}

// ConversationFacts is what a conversation is worth over the window.
type ConversationFacts struct {
	Conversations int `json:"conversations"`
	WithQueries   int `json:"withQueries"`
	Queries       int `json:"queries"`
	Failed        int `json:"failed"`
	// Per conversation, not per conversation that ran one: the ones that asked and ran nothing are
	// exactly what this number is for.
	SQLPerConversation float64 `json:"sqlPerConversation"`
	// The busy end: the conversations somebody leaned on.
	P90SQLPerConversation int `json:"p90SqlPerConversation"`
}

// DatasetFailure is one dataset's statements over the window, and how many of them failed.
type DatasetFailure struct {
	Dataset string `json:"dataset"`
	Failed  int    `json:"failed"`
	Total   int    `json:"total"`
}

func (r *Repo) ConversationFacts(ctx context.Context, from, to time.Time) (ConversationFacts, error) {
	facts := ConversationFacts{}
	err := r.db.QueryRowContext(ctx, `
		SELECT count(*) FROM conversations WHERE created_at >= $1 AND created_at < $2`,
		from, to).Scan(&facts.Conversations)
	if err != nil {
		return facts, fmt.Errorf("count conversations: %w", err)
	}

	// One pass over the window's statements: how many, how many failed, and how they are spread over
	// the conversations that asked them.
	var p90 float64
	err = r.db.QueryRowContext(ctx, `
		WITH per_conversation AS (
			SELECT conversation_id, count(*) AS statements
			FROM queries
			WHERE created_at >= $1 AND created_at < $2 AND conversation_id IS NOT NULL
			GROUP BY conversation_id
		),
		all_statements AS (
			SELECT count(*) AS total,
			       count(*) FILTER (WHERE status = 'failed') AS failed
			FROM queries WHERE created_at >= $1 AND created_at < $2
		)
		SELECT a.total, a.failed,
		       (SELECT count(*) FROM per_conversation),
		       coalesce((SELECT percentile_cont(0.9) WITHIN GROUP (ORDER BY statements)
		                 FROM per_conversation), 0)
		FROM all_statements a`, from, to).
		Scan(&facts.Queries, &facts.Failed, &facts.WithQueries, &p90)
	if err != nil {
		return facts, fmt.Errorf("summarise statements: %w", err)
	}
	facts.P90SQLPerConversation = int(p90)
	if facts.Conversations > 0 {
		facts.SQLPerConversation = float64(facts.Queries) / float64(facts.Conversations)
	}
	return facts, nil
}

// DatasetFailures is where statements break, worst first.
func (r *Repo) DatasetFailures(ctx context.Context, from, to time.Time) ([]DatasetFailure, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT coalesce(NULLIF(dataset_slug, ''),
		       (SELECT string_agg(slug, ', ' ORDER BY slug) FROM jsonb_array_elements_text(dataset_slugs) AS slug),
		       NULLIF(datasource_slug, ''), '—') AS name,
		       count(*) FILTER (WHERE status = 'failed') AS failed,
		       count(*) AS total
		FROM queries
		WHERE created_at >= $1 AND created_at < $2
		GROUP BY 1
		HAVING count(*) FILTER (WHERE status = 'failed') > 0
		ORDER BY failed DESC, total DESC
		LIMIT 5`, from, to)
	if err != nil {
		return nil, fmt.Errorf("summarise failures: %w", err)
	}
	defer rows.Close()

	out := make([]DatasetFailure, 0, 5)
	for rows.Next() {
		var one DatasetFailure
		if err := rows.Scan(&one.Dataset, &one.Failed, &one.Total); err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

// Insights reads every half over one window, in one call.
func (s *DatasetService) Insights(ctx context.Context, actor *domain.User, from, to time.Time) (Insights, error) {
	var out Insights
	// The aggregate is its own grant: seeing the product's own numbers is not a data-engineering
	// power, and a person who runs the product for its users holds it without holding those.
	if err := authorization.Require(ctx, s.authz, actor, domain.PermAnalyticsRead); err != nil {
		return out, err
	}
	if to.Before(from) {
		from, to = to, from
	}
	entities, err := s.repo.EntitySummary(ctx, from, to, insightRows)
	if err != nil {
		return out, err
	}
	facts, err := s.repo.ConversationFacts(ctx, from, to)
	if err != nil {
		return out, err
	}
	failures, err := s.repo.DatasetFailures(ctx, from, to)
	if err != nil {
		return out, err
	}
	actions, err := s.repo.Actions(ctx, from, to, insightRows)
	if err != nil {
		return out, err
	}
	out.Entities, out.Conversations, out.Failures = entities, facts, failures
	out.Actions = actions
	return out, nil
}
