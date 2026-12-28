package data

import (
	"strings"

	"github.com/facetivo/facetivo/server/internal/platform/querylang"
)

// Shared signatures appear once. The model view of dataset_describe narrows
// them to an engine without resending the full signatures on every call.
var datasetInstructions = `## Dataset SQL
Use dataset_list for accessible slugs. Read dataset_describe before querying each dataset. Use its fields, permissions, measures, dataDefinitions and supported sqlFunctions/sqlFeatures. sameSQLCapabilitiesAs references an earlier description with identical capabilities.
Ask dataset_ask a single SELECT. FROM names a dataset slug (quote "shop-orders"). Select only needed columns. Compute totals, comparisons, ranks and trends in SQL. Every calculated output needs a unique AS alias, including aggregates in CTEs. Example: SELECT sum(amount) AS total FROM orders.
Rows follow columns in order. truncated means the source stopped early. A preview gives the messageId of the tool result in this conversation. omittedRows counts rows in that message outside this page. If you need them, call context_read_message with messageId, zero-based offset and optional columns. If readyTool is set, skip tool_schema. Never extrapolate missing values or totals from a preview. Keep queryId if provided. If the engine cannot compute the requested statistic, explain the limitation. Do not guess a number, add up long lists by hand or repeat a refused query. Never bypass a refusal via datasource_query or new datasets.

Definitions and scope
- Use @name (o.@name for multiple sources) in the SELECT reading the dataset. Example: SELECT @net_revenue AS net_revenue FROM orders WHERE @valid_order. A metric's requires applies to every WHERE disjunct on that source. Reference all named conditions for mode all, at least one for any. Raw equivalents do not satisfy requires. Preserve the requested population.
- Published measures already aggregate. Use revenue or o.revenue directly. If a legacy measure cannot bind in JOIN, pre-aggregate in a single-source CTE and join its projected result. Supply a common single-connection domainId for distinct datasets, including UNION ALL.
- For shardKeys use literal equality per key in WHERE. No joins (even self-joins). With shardFanout, flat DISTINCT, COUNT(DISTINCT key1, key2) or GROUP BY can span shards when they include every unfixed original key. Windows and grouping sets require one shard.

Fields
- show for output/group/sort, filter for WHERE/ON and conditions inside statistics, aggregate for sum/avg/min/max/percentile inputs. count(*) counts rows, count(value) and count(distinct value) accept direct fields, computed counts require filter. resultMode=aggregate requires a selected aggregate or measure. Expressions, casts, aliases and CTEs retain permissions until an allowed statistic releases its own result.
- Each struct field, array element or map value has independent permissions. Use profile.total, orders[1].amount (one-based) or metrics['key'].amount. map_keys requires keys on the map. Map and bitmap/HLL/percentile/blob states cannot be shown or grouped. map_size, bitmap_count and hll_cardinality return sizes only. Bitmap operations are exact, HLL estimates. bitmap_contains takes a numeric UID.
- On StarRocks, ClickHouse and PostgreSQL expand one array per CROSS JOIN UNNEST(o.tags) AS i(tag). Empty/NULL arrays yield zero rows, a NULL element one. Without element metadata only count rows. Declared children allow e.g. count(distinct i.item.sku). HAVING on expanded fields needs show and filter. Joins multiply rows: 2 items and 3 payments produce 6 rows. Aggregate at the correct grain before joining.

SQL
- with paid as (select order_id, amount from orders where is_paid) select sum(amount) as total from paid
  No recursive, materialized or named column lists on CTEs. Use LEFT SEMI/ANTI JOIN for existence (left fields only). No expression subqueries. UNION ALL preserves duplicates by position and uses first-branch names.
- Group by showable fields or SELECT positions. GROUPING distinguishes subtotal keys. HAVING precedes windows. Use authorized partition/sort keys, explicit ROWS frames for rolling aggregates, a CTE to filter window output. FILTER (WHERE ...) applies to one metric. WHERE/ON cannot aggregate at their own level. CASE branches must match types. StarRocks percentile is approximate.
- Group time fields with date_trunc('day', ordered_on) using declared grains (second, minute, hour, day, week, month, quarter, year). Keep partition fields bare in ranges, e.g. ordered_on >= DATE '2026-07-01' AND ordered_on < TIMESTAMP '2026-08-01 00:00:00'. date_diff takes earlier first and excludes month, quarter and year. now() uses the database clock. Zone conversion needs a known instant/wall kind and zone, never text.
Function signatures (use only those available on the engine)
` + sqlSignatures(querylang.Functions("")) + `
Syntax
` + sqlSignatures(querylang.SyntaxCapabilities(""))

const datasetReplyChartInstructions = `For trends and comparisons in a reply, use a chart fence containing live SQL and visualization settings. Omit title when the preceding sentence introduces it. Include domainId for multiple datasets.
` + "```chart" + `
{"sql":"select region, sum(amount) as revenue from orders group by 1","viz":{"type":"bar","x":"region","y":"revenue"},"labels":{"region":"Region","revenue":{"en":"Revenue"}},"defaultLocale":"en"}
` + "```" + `
Omit viz for a table. Use line or bar with output column names x and y, or number for one cell. A fence can contain {"row":[...]} of independent panels. Each panel's optional span is its relative width (default 1). Use labels for headings and defaultLocale for the authored language.`

func sqlSignatures(capabilities []querylang.SQLCapability) string {
	signatures := make([]string, len(capabilities))
	for i, feature := range capabilities {
		signatures[i] = feature.Signature
	}
	return strings.Join(signatures, "\n")
}
