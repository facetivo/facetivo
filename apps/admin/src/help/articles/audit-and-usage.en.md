# Review audit, query logs, and usage

Use **Audit** for configuration changes, **Query log** for SQL execution records, and **Insights** for product usage.

## Investigate a configuration change

1. Open **Audit** and filter by resource and action, such as a dataset access change.
2. Open the record to see the actor, time, and recorded changes. Narrow the filters to check related events.
3. To check record integrity, choose **Verify the chain**. The result confirms the chain or identifies where it stops matching.

## Investigate slow or failed SQL

1. Open **Query log** and search for part of a statement. Use the funnel icon (**Filters**) to narrow by time, status, dataset, datasource, actor, minimum elapsed time, or minimum row count. Apply the filters.
2. Open a record to review the statement, status, duration, row count, and any recorded error details. Select the copy icon in the top right to copy the full SQL statement. Use these to narrow down the query scope, datasource, or execution stage.
3. Compare nearby records to see whether the issue recurs. To reopen results for a SQL workbench run you submitted, use **My queries** on the relevant connection.

## Review product usage

Open **Insights** to review visits, conversations, page activity, and failed queries. Switch between the last 7, 30, or 90 days. Individual activity and session trails require additional permissions. Check them under **Access**.
