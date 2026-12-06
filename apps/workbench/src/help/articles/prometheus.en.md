# Chart Prometheus metrics and focus Agent discovery

Use a Prometheus panel to chart one or more PromQL expressions from a connection available in the current workspace. Team metric patterns give Agents a smaller set of metrics to discover and shared guidance for using them.

## Check your connection and workspace

Choose the workspace that should use the metrics. A platform administrator first configures the Prometheus connection, its authentication, and personal or team access. To build a chart you also need editing access to the dashboard.

## Put two queries in one panel

1. Edit a dashboard and use **Add to dashboard → Prometheus panel**. Choose the **Connection** at the top. The panel uses the same connection for all its queries.
2. Search the left **Metrics** list and choose an available name. Selecting one fills an empty query or adds a query. Use **Add query** to enter an expression yourself.
3. For a simple availability comparison, enter `up{job="api"}` and `up{job="worker"}` in separate queries. Substitute jobs that exist on your connection. Set legends such as `API {{instance}}` and `Worker {{instance}}` to distinguish result series.
4. For a trend, choose **Range** under **Evaluation**, pick a **Time range**, and leave **Step (seconds)** empty to use the automatically calculated interval. Use **Chart** to choose line, bar, area, or table. For a snapshot, choose **Instant** to evaluate each expression once and display the results in a table.
5. Select **Run query** and check each query's preview. Fix errors shown on individual queries and run again after changing the expressions or time settings. Select **Apply to dashboard**, then save the dashboard draft or publish it.

Use compatible units in one chart. If a result is empty, try a known metric and a range with recent samples before adding label filters. For a range or resolution error, shorten the window or increase the step. If the connection disappears, verify that it remains available in the workspace.

## Create a metric pattern for the team

1. A team editor opens **Space settings → Prometheus metric patterns → Configure metric patterns** and adds a pattern.
2. Choose the connection and give the pattern a name such as «HTTP server traffic». Enter a full-name RE2 pattern that matches metrics on that connection. For example, try `http_request_.*` and add **Usage guidance** that explains which labels identify the service and how to calculate request rate.
3. Select **Preview** and page through the matching metric names. If the list is empty, check the connection and the exact metric names. Correct any pattern syntax error before applying.
4. Select **Apply** in the pattern editor. In the workspace settings, choose **All metrics on authorized connections** or **Only selected patterns**. In the second mode, check the patterns to offer by default. Save the settings.

In a saved team Agent's **Settings**, use **Configure metric patterns** to inherit workspace settings or choose its own pattern selection. A custom selection with no checked patterns disables metric discovery for that Agent. These settings guide the Agent's search and context. PromQL execution still follows the connection permissions, and dashboard panels can query authorized connections directly.
