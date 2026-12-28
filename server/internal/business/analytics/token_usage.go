package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// TokenCounts covers provider-reported requests, including calls within a
// single turn. Both cache fields describe input. Neither is added to total.
type TokenCounts struct {
	Requests         int64 `json:"requests"`
	TotalTokens      int64 `json:"totalTokens"`
	PromptTokens     int64 `json:"promptTokens"`
	CompletionTokens int64 `json:"completionTokens"`
	CachedTokens     int64 `json:"cachedTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
	SummaryTokens    int64 `json:"summaryTokens"`
	TitleTokens      int64 `json:"titleTokens"`
}

type TokenDay struct {
	Date string `json:"date"`
	TokenCounts
}

type TokenAccount struct {
	ActorID  string `json:"actorId"`
	Username string `json:"username"`
	Name     string `json:"name"`
}

// Rows describe accounts in the directory and models in an individual report.
type TokenRow struct {
	Account *TokenAccount `json:"account,omitempty"`
	ModelID string        `json:"modelId,omitempty"`
	TokenCounts
}

type TokenReport struct {
	Actor  *TokenAccount `json:"actor,omitempty"`
	Totals TokenCounts   `json:"totals"`
	Days   []TokenDay    `json:"days"`
	Items  []TokenRow    `json:"items"`
	Total  int           `json:"total"`
}

func (s *Service) TokenUsage(ctx context.Context, actor *domain.User, w Window, search, sort, dir string) (TokenReport, error) {
	if err := s.authorize(ctx, actor, w, domain.PermAnalyticsPeople); err != nil {
		return TokenReport{}, err
	}
	search = strings.TrimSpace(search)
	if utf8.RuneCountInString(search) > 128 || strings.ContainsRune(search, 0) || (search != "" && w.Actor != "") {
		return TokenReport{}, httpx.ValidationError(map[string]string{"q": "Search for an account or select one account."})
	}
	if w.Path != "" {
		return TokenReport{}, httpx.ValidationError(map[string]string{"path": "Token usage is independent of page visits."})
	}
	// Only these fixed SQL identifiers can be used in the ordering clause.
	order := map[string]string{
		"": `"totalTokens"`, "total": `"totalTokens"`, "input": `"promptTokens"`,
		"output": `"completionTokens"`, "requests": "requests",
		"cached": `"cachedTokens"`, "cacheWrite": `"cacheWriteTokens"`,
	}[sort]
	if order == "" || (dir != "" && dir != "asc" && dir != "desc") {
		return TokenReport{}, httpx.ValidationError(map[string]string{"sort": "Choose a usage metric."})
	}
	if dir == "asc" {
		order += " ASC"
	} else {
		order += " DESC"
	}
	if w.Limit <= 0 {
		w.Limit = insightRows
	}
	return s.repo.tokenUsage(ctx, w, search, order)
}

// One snapshot and one scan of the requested usage. A directory search
// narrows the totals and the trend too. Offset and limit only affect items.
// No join to visits: background and integration turns have no browser event.
func (r *Repo) tokenUsage(ctx context.Context, w Window, search, order string) (TokenReport, error) {
	var report TokenReport
	var data []byte
	err := r.db.QueryRowContext(ctx, `
 WITH selected AS (
   SELECT actor_id, CASE WHEN $4::uuid IS NOT NULL THEN model_id END AS model,
          (occurred_at AT TIME ZONE $3)::date AS day, kind,
          prompt_tokens, completion_tokens, cached_tokens, cache_write_tokens
   FROM model_token_usage
   WHERE occurred_at >= $1 AND occurred_at < $2 AND ($4 IS NULL OR actor_id=$4)
     AND ($5='' OR actor_id IN (
       SELECT id FROM users WHERE position(lower($5) IN lower(username))>0 OR position(lower($5) IN lower(name))>0
     ))
 ), counts AS (
   SELECT actor_id, model AS "modelId", day AS date, count(*) AS requests,
     coalesce(sum(prompt_tokens),0)+coalesce(sum(completion_tokens),0) AS "totalTokens",
     coalesce(sum(prompt_tokens),0) AS "promptTokens", coalesce(sum(completion_tokens),0) AS "completionTokens",
     coalesce(sum(cached_tokens),0) AS "cachedTokens", coalesce(sum(cache_write_tokens),0) AS "cacheWriteTokens",
     coalesce(sum(prompt_tokens::bigint+completion_tokens) FILTER (WHERE kind='summary'),0) AS "summaryTokens",
     coalesce(sum(prompt_tokens::bigint+completion_tokens) FILTER (WHERE kind='title'),0) AS "titleTokens"
   FROM selected GROUP BY GROUPING SETS ((),(day),(actor_id,model))
 ), page AS (
   SELECT c.*, row_number() OVER (ORDER BY `+order+`, "totalTokens" DESC, actor_id, "modelId") AS ord
   FROM counts c WHERE actor_id IS NOT NULL
   ORDER BY ord LIMIT $6 OFFSET $7
 ), accounts AS (
   SELECT id,json_build_object('actorId',id,'username',username,'name',name) AS account
   FROM users WHERE id=$4 OR ($4 IS NULL AND id IN (SELECT actor_id FROM page))
 )
 SELECT json_build_object(
   'actor',(SELECT account FROM accounts WHERE id=$4),
   'totals',(SELECT row_to_json(c) FROM counts c WHERE actor_id IS NULL AND date IS NULL),
   'days',coalesce((SELECT json_agg(c ORDER BY date) FROM counts c WHERE date IS NOT NULL),'[]'),
   'total',(SELECT count(*) FROM counts WHERE actor_id IS NOT NULL),
   'items',coalesce((SELECT json_agg(item ORDER BY ord) FROM (
      SELECT p.*, a.account FROM page p LEFT JOIN accounts a ON $4 IS NULL AND p.actor_id=a.id
   ) item),'[]')
 )`, w.From, w.To, w.Zone, optionalActor(w.Actor), search, min(w.Limit, 100), max(0, w.Offset)).Scan(&data)
	if err != nil {
		return report, fmt.Errorf("read token usage: %w", err)
	}
	if err = json.Unmarshal(data, &report); err != nil {
		return report, err
	}
	if w.Actor != "" && report.Actor == nil {
		return report, httpx.ErrNotFound
	}
	return report, nil
}

func optionalActor(id string) any {
	if id == "" {
		return nil
	}
	return id
}

func (r *Repo) PruneTokenUsage(ctx context.Context, before time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `DELETE FROM model_token_usage WHERE occurred_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("prune token usage: %w", err)
	}
	return result.RowsAffected()
}
