package analytics

import (
	"context"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/audit"
	"github.com/facetivo/facetivo/server/internal/domain"
)

// How much of a page is worth sending: enough to see the shape, few enough to read.
const insightRows = 20

// Insights is the behaviour page: what people opened, and what their conversations did.
//
// The conversation numbers come from the tables that already keep them; a second copy of a fact is a
// second number that can disagree.
type Insights struct {
	Totals  Totals  `json:"totals"`
	Days    []Day   `json:"days"`
	Journey Journey `json:"journey"`

	Entities      []EntitySummary   `json:"entities"`
	Actions       []ActionSummary   `json:"actions"`
	Conversations ConversationFacts `json:"conversations"`
	Failures      []DatasetFailure  `json:"failures"`
}

// ActionSummary is one affordance over the window: how often it was used, and by how many people.
type ActionSummary struct {
	Visits int    `json:"visits"`
	Target string `json:"target"`
	Count  int    `json:"count"`
	People int    `json:"people"`
}

// ConversationFacts is what a conversation is worth over the window.
type ConversationFacts struct {
	Conversations         int     `json:"conversations"`
	WithQueries           int     `json:"withQueries"`
	Queries               int     `json:"queries"`
	Failed                int     `json:"failed"`
	SQLPerConversation    float64 `json:"sqlPerConversation"`
	P90SQLPerConversation int     `json:"p90SqlPerConversation"`
}

// DatasetFailure is one dataset's statements over the window, and how many of them failed.
type DatasetFailure struct {
	Dataset string `json:"dataset"`
	Failed  int    `json:"failed"`
	Total   int    `json:"total"`
}

func (r *Repo) ConversationFacts(ctx context.Context, from, to time.Time) (ConversationFacts, error) {
	// Count queries from the same cohort as the denominator. A standalone
	// statement or an older conversation only contributes to the log totals.
	var facts ConversationFacts
	err := r.db.QueryRowContext(ctx, `
  WITH statements AS (
   SELECT conversation_id,status FROM queries WHERE created_at >= $1 AND created_at < $2
  ), cohort AS (
   SELECT c.id,count(q.conversation_id) AS n FROM conversations c
   LEFT JOIN statements q ON q.conversation_id=c.id
   WHERE c.created_at >= $1 AND c.created_at < $2 GROUP BY c.id
  )
  SELECT count(*),count(*) FILTER (WHERE n>0),coalesce(avg(n),0),
         coalesce(percentile_disc(0.9) WITHIN GROUP(ORDER BY n),0),
         (SELECT count(*) FROM statements),
         (SELECT count(*) FROM statements WHERE status='failed')
  FROM cohort`, from, to).Scan(&facts.Conversations, &facts.WithQueries, &facts.SQLPerConversation,
		&facts.P90SQLPerConversation, &facts.Queries, &facts.Failed)
	if err != nil {
		return facts, fmt.Errorf("read conversations: %w", err)
	}
	return facts, nil
}

// DatasetFailures is where statements break, worst first.
func (r *Repo) DatasetFailures(ctx context.Context, from, to time.Time) ([]DatasetFailure, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+audit.QueryTargetSQL+` AS name,
		       count(*) FILTER (WHERE status = 'failed') AS failed,
		       count(*) AS total
		FROM queries
		WHERE created_at >= $1 AND created_at < $2
		GROUP BY 1
		HAVING count(*) FILTER (WHERE status = 'failed') > 0
		ORDER BY failed DESC, total DESC, name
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

// The behaviour report never returns individual accounts or visits.
func (s *Service) Insights(ctx context.Context, actor *domain.User, w Window) (Insights, error) {
	var out Insights
	if err := s.authorize(ctx, actor, w, domain.PermAnalyticsRead); err != nil {
		return out, err
	}
	read := s.repo.usage
	if w.Summary {
		read = s.repo.overview
	}
	if err := read(ctx, w, &out); err != nil {
		return out, err
	}
	facts, err := s.repo.ConversationFacts(ctx, w.From, w.To)
	if err != nil {
		return out, err
	}
	out.Conversations = facts
	out.Failures, err = s.repo.DatasetFailures(ctx, w.From, w.To)
	return out, err
}
