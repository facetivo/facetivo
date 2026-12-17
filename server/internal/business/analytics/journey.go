package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Page and action names have disjoint vocabularies. A path matches consecutive
// steps within one account and visit, irrespective of intervening checkpoints.
type Window struct {
	From, To            time.Time
	Zone, Actor, Path   string
	Offset, Limit       int
	Start, End, Summary bool
	session             string
}

const maxSteps = 8

func (w Window) validate() error {
	bad := map[string]string{}
	zone, err := time.LoadLocation(w.Zone)
	if err != nil || w.Zone == "" || w.Zone == "Local" {
		bad["tz"] = "Choose a valid time zone."
		zone = time.UTC
	}
	if !w.From.Before(w.To) || w.To.After(w.From.In(zone).AddDate(0, 0, 90)) {
		bad["from"] = "Choose a time range of up to 90 days."
	}
	if w.Actor != "" && resourceID(w.Actor) == "" {
		bad["actor"] = "Choose an account."
	}
	if w.Path == "" && (w.Start || w.End) {
		bad["path"] = "Choose a step first."
	}
	if w.Path != "" {
		parts := strings.Split(w.Path, ">")
		if len(parts) > maxSteps {
			bad["path"] = "Choose at most eight consecutive steps."
		}
		for _, p := range parts {
			if !pageNames[p] && !uiClickTargets[p] {
				bad["path"] = "Choose a known page or action."
			}
		}
	}
	if len(bad) > 0 {
		return httpx.ValidationError(bad)
	}
	return nil
}

func (s *Service) authorize(ctx context.Context, user *domain.User, w Window, grant string) error {
	if err := authorization.Require(ctx, s.authz, user, grant); err != nil {
		return err
	}
	if w.Actor != "" && grant != domain.PermAnalyticsPeople {
		if err := authorization.Require(ctx, s.authz, user, domain.PermAnalyticsPeople); err != nil {
			return err
		}
	}
	return w.validate()
}

type Totals struct {
	People    int    `json:"people"`
	Visits    int    `json:"visits"`
	Views     int    `json:"views"`
	Clicks    int    `json:"clicks"`
	VisibleMs *int64 `json:"visibleMs"`
}

type Day struct {
	Date   string `json:"date"`
	People int    `json:"people"`
	Visits int    `json:"visits"`
	Views  int    `json:"views"`
	Clicks int    `json:"clicks"`
}

// Count counts occurrences, including repeat matches in one visit. People and
// visits are distinct per row and cannot be added across branches.
type Branch struct {
	Step   string `json:"step"`
	Next   string `json:"next"`
	Count  int    `json:"count"`
	Visits int    `json:"visits"`
	People int    `json:"people"`
}

type Journey struct {
	Count    int      `json:"count"`
	Visits   int      `json:"visits"`
	People   int      `json:"people"`
	Branches []Branch `json:"branches"`
	Previous []Branch `json:"previous"`
}

// Older clients could send any page key. Treat unrecognised names as one
// step so a report never exposes their text or skips a step in a path.
var reportPages = slices.Sorted(maps.Keys(pageNames))

// Before the tracker distinguished list/detail, an empty ID meant the directory.
// Read old rows without rewriting history or guessing the mode of an old board.
const pageSQL = `CASE
 WHEN NOT (entity=ANY($8::text[])) THEN 'other'
 WHEN props ? 'viewId' THEN entity
 WHEN entity='dataset' AND entity_id='sql' THEN 'dataset_sql'
 WHEN entity_id='' AND entity IN ('dashboard','document','dataset','agent') THEN entity || '_list'
 WHEN entity_id='' AND entity='conversation' THEN 'conversation_new'
 ELSE entity END`

// One duration per page open. The last cumulative checkpoint survives a lost
// leave, but repeated checkpoints never add to it. Legacy clients sent no viewId.
const stepSQL = `
WITH observed AS (
 SELECT id,actor_id, session_id, seq, occurred_at, name, ` + pageSQL + ` AS entity, entity_id,
        props->>'target' AS target, props->>'viewId' AS view_id,
        CASE WHEN name IN ('page.stay','page.leave') AND props->>'visibleMs' ~ '^[0-9]{1,7}$'
             THEN least(1800000,(props->>'visibleMs')::int) END AS duration,
        max(seq) FILTER (WHERE name='page.view') OVER (
            PARTITION BY actor_id,session_id ORDER BY seq ROWS UNBOUNDED PRECEDING) AS opened
 FROM events
 WHERE occurred_at >= $1 AND occurred_at < $2
   AND ($3 = '' OR actor_id = NULLIF($3,'')::uuid)
   AND ($7 = '' OR session_id = $7)
   AND name IN ('page.view','page.leave','page.stay','ui.click')
   AND actor_id IS NOT NULL
), timed AS (
 SELECT *, max(duration) OVER (PARTITION BY actor_id,session_id,opened,entity,view_id) AS visible
 FROM observed
), steps AS (
 SELECT id,actor_id,session_id,seq,occurred_at,name,entity,entity_id,
        CASE WHEN name='page.view' THEN visible END AS ms,
        CASE WHEN name='page.view' THEN entity ELSE target END AS step
 FROM timed WHERE name='page.view' OR (name='ui.click' AND target IS NOT NULL)
)`

// Path length is bounded before this query. Filtering happens *after* the window
// functions so neither an action nor a page in the middle can disappear.
const pathSQL = stepSQL + `, ordered AS (
 SELECT *, lead(step) OVER visit AS successor,
        lag(step, greatest(cardinality(string_to_array($4::text,'>')),1)) OVER visit AS predecessor,
        array_agg(step) OVER (visit ROWS BETWEEN
           greatest(cardinality(string_to_array($4::text,'>'))-1,0) PRECEDING AND CURRENT ROW) AS trail
 FROM steps
 WINDOW visit AS (PARTITION BY actor_id,session_id ORDER BY seq)
), matched AS (
 SELECT * FROM ordered WHERE ($4='' OR trail=string_to_array($4,'>')) AND (NOT $5::boolean OR successor IS NULL)
   AND (NOT $6::boolean OR predecessor IS NULL)
)`

func (w Window) args() []any {
	return []any{w.From, w.To, w.Actor, w.Path, w.End, w.Start, w.session, reportPages}
}

// A single snapshot for all of the event counts on a report. Each aggregation
// returns only named steps and counts, never an account, visit or resource ID.
func (r *Repo) usage(ctx context.Context, w Window, out *Insights) error {
	var totals, days, entities, actions, journey []byte
	err := r.db.QueryRowContext(ctx, pathSQL+`,
 by_page AS (
   SELECT entity,count(*) AS views,count(DISTINCT (actor_id,session_id)) AS visits,
     count(DISTINCT actor_id) AS people,
     round(percentile_cont(0.5) WITHIN GROUP(ORDER BY ms)) AS "dwellP50Ms",
     round(percentile_cont(0.9) WITHIN GROUP(ORDER BY ms)) AS "dwellP90Ms",
     round(avg(ms)) AS "dwellAvgMs"
   FROM steps WHERE name='page.view' GROUP BY entity
 ), by_action AS (
   SELECT step AS target,count(*) AS count,count(DISTINCT (actor_id,session_id)) AS visits,
     count(DISTINCT actor_id) AS people
   FROM steps WHERE name='ui.click' GROUP BY step
 ), by_day AS (
   SELECT (occurred_at AT TIME ZONE $9)::date AS date, count(DISTINCT actor_id) AS people,
          count(DISTINCT (actor_id,session_id)) AS visits,
          count(*) FILTER (WHERE name='page.view') AS views,
          count(*) FILTER (WHERE name='ui.click') AS clicks
   FROM steps GROUP BY 1
 ), branches AS (
   SELECT step,coalesce(successor,'') AS next,count(*) AS count,
    count(DISTINCT (actor_id,session_id)) AS visits,count(DISTINCT actor_id) AS people
   FROM matched GROUP BY 1,2
 ), previous AS (
   SELECT coalesce(predecessor,'') AS step,trail[1] AS next,count(*) AS count,
    count(DISTINCT (actor_id,session_id)) AS visits,count(DISTINCT actor_id) AS people
   FROM matched WHERE $4<>'' GROUP BY 1,2
 )
 SELECT (SELECT json_build_object('people',count(DISTINCT actor_id),
            'visits',count(DISTINCT (actor_id,session_id)),
            'views',count(*) FILTER (WHERE name='page.view'),
            'clicks',count(*) FILTER (WHERE name='ui.click'),
            'visibleMs',sum(ms)) FROM steps),
        coalesce((SELECT json_agg(by_day ORDER BY date) FROM by_day),'[]'),
        coalesce((SELECT json_agg(by_page ORDER BY views DESC,entity) FROM by_page),'[]'),
        coalesce((SELECT json_agg(by_action ORDER BY count DESC,target) FROM by_action),'[]'),
        (SELECT json_build_object('count',count(*),'visits',count(DISTINCT (actor_id,session_id)),
                 'people',count(DISTINCT actor_id),
                 'branches',coalesce((SELECT json_agg(branches ORDER BY count DESC,step,next) FROM branches),'[]'),
                 'previous',coalesce((SELECT json_agg(previous ORDER BY count DESC,step,next) FROM previous),'[]'))
         FROM matched)`, append(w.args(), w.Zone)...).Scan(&totals, &days, &entities, &actions, &journey)
	if err != nil {
		return fmt.Errorf("read usage: %w", err)
	}
	for _, part := range []struct {
		raw  []byte
		dest any
	}{
		{totals, &out.Totals}, {days, &out.Days}, {entities, &out.Entities}, {actions, &out.Actions}, {journey, &out.Journey},
	} {
		if err := json.Unmarshal(part.raw, part.dest); err != nil {
			return fmt.Errorf("decode usage: %w", err)
		}
	}
	return nil
}

// The landing page only needs daily activity and the distinct reach over the
// entire period. It never builds or transfers a list of paths or accounts.
func (r *Repo) overview(ctx context.Context, w Window, out *Insights) error {
	rows, err := r.db.QueryContext(ctx, `
  SELECT coalesce(to_char(occurred_at AT TIME ZONE $3,'YYYY-MM-DD'),''),
         count(DISTINCT actor_id),count(DISTINCT (actor_id,session_id)),
         count(*) FILTER (WHERE name='page.view'),count(*) FILTER (WHERE name='ui.click')
  FROM events WHERE occurred_at >= $1 AND occurred_at < $2 AND actor_id IS NOT NULL
   AND (name='page.view' OR (name='ui.click' AND props->>'target' IS NOT NULL))
  GROUP BY GROUPING SETS ((to_char(occurred_at AT TIME ZONE $3,'YYYY-MM-DD')),())
  ORDER BY 1`, w.From, w.To, w.Zone)
	if err != nil {
		return fmt.Errorf("overview activity: %w", err)
	}
	defer rows.Close()
	out.Days = []Day{}
	for rows.Next() {
		var d Day
		if err := rows.Scan(&d.Date, &d.People, &d.Visits, &d.Views, &d.Clicks); err != nil {
			return err
		}
		if d.Date == "" {
			out.Totals = Totals{People: d.People, Visits: d.Visits, Views: d.Views, Clicks: d.Clicks}
		} else {
			out.Days = append(out.Days, d)
		}
	}
	return rows.Err()
}
