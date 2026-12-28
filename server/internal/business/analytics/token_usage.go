package analytics

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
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
	metric := tokenMetric(sort)
	if metric == nil || (dir != "" && dir != "asc" && dir != "desc") {
		return TokenReport{}, httpx.ValidationError(map[string]string{"sort": "Choose a usage metric."})
	}
	report, err := s.repo.tokenUsage(ctx, w, search)
	if err != nil {
		return TokenReport{}, err
	}
	report.orderPage(metric, dir == "asc", w.Offset, w.Limit)
	return report, nil
}

func tokenMetric(name string) func(TokenCounts) int64 {
	switch name {
	case "", "total":
		return func(c TokenCounts) int64 { return c.TotalTokens }
	case "input":
		return func(c TokenCounts) int64 { return c.PromptTokens }
	case "output":
		return func(c TokenCounts) int64 { return c.CompletionTokens }
	case "requests":
		return func(c TokenCounts) int64 { return c.Requests }
	case "cached":
		return func(c TokenCounts) int64 { return c.CachedTokens }
	case "cacheWrite":
		return func(c TokenCounts) int64 { return c.CacheWriteTokens }
	default:
		return nil
	}
}

func (r TokenRow) key() string {
	if r.Account != nil {
		return r.Account.ActorID
	}
	return r.ModelID
}

// Keep ties deterministic across pages, even when many models report no cache use.
func (r *TokenReport) orderPage(metric func(TokenCounts) int64, asc bool, offset, limit int) {
	slices.SortFunc(r.Items, func(a, b TokenRow) int {
		order := cmp.Compare(metric(a.TokenCounts), metric(b.TokenCounts))
		if !asc {
			order = -order
		}
		return cmp.Or(order, cmp.Compare(b.TotalTokens, a.TotalTokens), cmp.Compare(a.key(), b.key()))
	})
	slices.SortFunc(r.Days, func(a, b TokenDay) int { return cmp.Compare(a.Date, b.Date) })
	r.Total = len(r.Items)
	if limit <= 0 {
		limit = insightRows
	}
	start := min(max(0, offset), r.Total)
	r.Items = r.Items[start:min(start+min(limit, 100), r.Total)]
}

func (c *TokenCounts) add(other TokenCounts) {
	c.Requests += other.Requests
	c.PromptTokens += other.PromptTokens
	c.CompletionTokens += other.CompletionTokens
	c.TotalTokens += other.TotalTokens
	c.CachedTokens += other.CachedTokens
	c.CacheWriteTokens += other.CacheWriteTokens
	c.SummaryTokens += other.SummaryTokens
	c.TitleTokens += other.TitleTokens
}

// Read one row per local day and one per account (or model) from one snapshot.
// Grouping at the source keeps the amount transferred independent of the
// number of requests. Names are joined only after the counts are reduced.
func (r *Repo) tokenUsage(ctx context.Context, w Window, search string) (TokenReport, error) {
	report := TokenReport{Days: []TokenDay{}, Items: []TokenRow{}}
	args := []any{w.From, w.To, w.Zone, w.Actor != ""}
	filter := ""
	if w.Actor != "" {
		filter = " AND actor_id=$5"
		args = append(args, w.Actor)
	} else if search != "" {
		filter = ` AND actor_id IN (
			SELECT id FROM users WHERE position(lower($5) IN lower(username))>0 OR position(lower($5) IN lower(name))>0
		)`
		args = append(args, search)
	}
	rows, err := r.db.QueryContext(ctx, `
		WITH counts AS (
			SELECT (occurred_at AT TIME ZONE $3)::date AS day, actor_id, CASE WHEN $4 THEN model_id END AS model,
				count(*) AS requests, sum(prompt_tokens) AS input, sum(completion_tokens) AS output,
				sum(cached_tokens) AS cached, sum(cache_write_tokens) AS written,
				sum(prompt_tokens::bigint+completion_tokens) FILTER (WHERE kind='summary') AS summary,
				sum(prompt_tokens::bigint+completion_tokens) FILTER (WHERE kind='title') AS title
			FROM model_token_usage
			WHERE occurred_at >= $1 AND occurred_at < $2`+filter+`
			GROUP BY GROUPING SETS ((day),(actor_id,model))
		)
		SELECT day, coalesce(actor_id::text,''), coalesce(username,''), coalesce(u.name,''), coalesce(model,''),
			requests, input, output, cached, written, coalesce(summary,0), coalesce(title,0)
		FROM counts LEFT JOIN users u ON u.id=actor_id`, args...)
	if err != nil {
		return report, fmt.Errorf("read token usage: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var date sql.NullTime
		var account TokenAccount
		var row TokenRow
		if err := rows.Scan(&date, &account.ActorID, &account.Username, &account.Name, &row.ModelID,
			&row.Requests, &row.PromptTokens, &row.CompletionTokens, &row.CachedTokens, &row.CacheWriteTokens,
			&row.SummaryTokens, &row.TitleTokens); err != nil {
			return report, fmt.Errorf("scan token usage: %w", err)
		}
		row.TotalTokens = row.PromptTokens + row.CompletionTokens
		if date.Valid {
			report.Days = append(report.Days, TokenDay{Date: date.Time.Format(time.DateOnly), TokenCounts: row.TokenCounts})
			report.Totals.add(row.TokenCounts)
			continue
		}
		if w.Actor != "" {
			report.Actor = &account
		} else {
			row.Account = &account
		}
		report.Items = append(report.Items, row)
	}
	if err := rows.Err(); err != nil {
		return report, err
	}
	if w.Actor != "" && report.Actor == nil {
		// An existing account with no usage still has a personal report.
		var account TokenAccount
		err := r.db.QueryRowContext(ctx, `SELECT id,username,name FROM users WHERE id=$1`, w.Actor).
			Scan(&account.ActorID, &account.Username, &account.Name)
		if errors.Is(err, sql.ErrNoRows) {
			return report, httpx.ErrNotFound
		}
		if err != nil {
			return report, fmt.Errorf("read usage account: %w", err)
		}
		report.Actor = &account
	}
	return report, nil
}

func (r *Repo) PruneTokenUsage(ctx context.Context, before time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `DELETE FROM model_token_usage WHERE occurred_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("prune token usage: %w", err)
	}
	return result.RowsAffected()
}
