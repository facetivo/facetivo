# Review audit, query logs, and usage

Use **Audit** for configuration changes, **Query log** for SQL execution records, and **Insights** for product usage.

## Investigate a configuration change

1. Open **Audit** and filter by resource and action, such as a dataset access change.
2. Open the record to see the actor, time, and recorded changes. Narrow the filters to check related events.
3. To check record integrity, choose **Verify the chain**. The result confirms the chain or identifies where it stops matching.

## Investigate slow or failed SQL

1. In **Overview**, select the failure count under **Query activity** for all failed statements in the same period. Select a target to see just its failures. You can also open **Query log** directly and search for part of a statement. Use the funnel icon (**Filters**) to narrow by time, status, dataset, datasource, actor, minimum elapsed time, or minimum row count.
2. Open a record to review the statement, status, duration, row count, and any recorded error details. Select the copy icon in the top right to copy the full SQL statement. Use these to narrow down the query scope, datasource, or execution stage.
3. Compare nearby records to see whether the issue recurs. To reopen results for a SQL workbench run you submitted, use **My queries** on the relevant connection.

## Review product usage

1. **Overview** shows the last seven days of Workbench activity. Under **Daily activity**, choose a metric and hover or use the arrow keys to compare a full day with the day before. A striped bar shows a partial day up to the report cutoff. Click a bar or press Enter to inspect that day. Use your browser’s Back button to return to the same date and metric.
2. In **Insights**, choose today, the last 7, 30 or 90 days, or use the calendar to select a day. Dates use your browser’s time zone. Refresh updates the cutoff.
3. Choose a page or an action such as **Preview analysis**. In **Paths**, switch between **Previous step** and **Next step** and select a row to follow up to eight consecutive steps. Choose an earlier step to shorten the path.
4. Select the user or visit count beside a path to see the matching list. Choose a user for individual activity, or open a visit to see the highlighted steps in context.

Occurrences include repeated matches within a visit. Visit and user counts each remove duplicates. **No later step** can mean that subsequent activity fell outside the period. Visible time counts only time in the foreground, up to 30 minutes per page view.

If you know the account, open **Users** and select the **Insights** icon in its row. Returning to the list restores the search and filters.

Individual usage, visit details and the query log have separate permissions. Review roles under **Access**. Seeing an account on a visit requires both individual usage and visit details.

## Review token usage by user

1. In **Insights**, open **Token usage**. This requires access to individual activity. Accounts with the most tokens over the last seven days appear first.
2. Search by name or username. Totals, daily usage and shares cover all matching accounts across pages. Select a column heading to sort, or use the sort menu and direction button on a narrow screen.
3. Select an account to see usage by model. Select a bar to inspect a single day. Returning to the user list restores your search, sort and page.

Total tokens equal input plus output. Input includes cache reads and writes. One question can trigger several model requests, including context summaries and automatic titles. Counts include background runs under the account and only cover requests with reported usage. Usage is retained for 90 days even when the chat is deleted.
