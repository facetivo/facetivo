# Browse datasets and run compliant SQL

Use the dataset directory to find published fields and Measures, then run a read-only statement against the datasets available in your workspace. Dataset SQL checks every source and field against its published rules before it runs the query on the underlying engine.

## Find a dataset and its fields

1. Switch to **Personal** or the team whose data you need. Open **Resources → Datasets**.
2. Open a **Data domain** to see its datasets. Open **Standalone datasets** for datasets without a domain.
3. Select a dataset. In **About**, copy its **SQL reference** for use in `FROM`. The reference may differ from the name in the directory.
4. In **Columns**, open field details to see its SQL name, type, and allowed uses. Expand nested fields to inspect their children. **Measures** lists administrator-published calculations. Use [data definitions](./data-definitions) to reuse metrics and conditions in the workspace.

A field can have different permissions for output and filtering. Use published dimensions for grouping, filterable fields in predicates, and approved Measures or aggregatable fields for statistics. **Aggregate only** requires a qualifying aggregate or published Measure in the output. `COUNT(*)` qualifies even if grouped by an allowed dimension. Grouping or selecting distinct dimensions alone does not satisfy that policy.

## Start an analysis from a field

Choose a grouping, measure or condition from field details, or open **Analyze** directly. Use **+** beside a measure to compare totals, counts and averages. You can aggregate the same field in several ways. Without a dimension you get a one-row summary table. With a dimension you can rank groups by any measure and choose a chart type and axis per measure. For example, use bars on the left axis for sales and a line on the right for order count. Changing the display reuses the current result. Date groups start with the newest results. Other groups start with the highest measure values. Adjust the sort field, direction and row count to show, for example, the latest 12 months with data.

Choose a time field, range and weekdays in the calendar. For example, group by region and filter order dates to weekdays last month. Analysis resolves relative presets to specific dates and carries them into SQL, charts and documents. For rolling dashboard dates, set a relative default on a panel group.

Add fixed conditions or a filter definition from the workspace as needed. Press the play button to preview the analysis. The table button lets you check the rows behind the chart.

- **Open in SQL** loads the query in the SQL editor. Return to the dataset to continue editing the analysis.
- **Add to dashboard** creates a draft or opens a new panel in an existing dashboard. Choose an independent panel or a group that uses this dataset. Review the chart before applying it to the draft. Any new panel already in progress is preserved.
- **Use in a document** provides code for a Markdown chart or an HTML table. You can also insert data directly in the [document editor](./documents).

Chart and document queries store the selected condition values. Check the fields, conditions and workspace before sharing.

## Choose a query scope

Open **SQL query** from the dataset directory or while a dataset is selected. The selected dataset can prefill the statement and its scope. Use **Query scope** above the editor to choose one of these options.

- **Standalone datasets** lets a statement use one dataset without a domain. Run separate statements to query other standalone datasets.
- Choose a **Data domain** to query one dataset there or join several authorized datasets from that same domain. A join still needs a valid condition. Check the join keys and their types before counting or summing joined rows.

The **Catalog** shows queryable datasets in the selected scope. Select a dataset there to inspect its fields, Measures, and data definitions. The plus buttons insert references into the SQL editor. Changing the scope keeps any existing SQL in the editor. Review its sources before running it again.

## Run an example and read the result

For a published dataset with the SQL reference `shipments` and a dimension named `channel`, enter the statement below. Replace those identifiers with references from your own catalog. If the dataset has no groupable field, run just `SELECT COUNT(*) AS shipment_count FROM shipments`.

```sql
SELECT channel, COUNT(*) AS shipment_count
FROM shipments
GROUP BY channel
ORDER BY shipment_count DESC
```

Select **Run** to submit one statement. Watch its status in the results area. A long query can stay queued or running while you return to **My queries**. Use **Cancel query** to request cancellation. **Details** shows the submitted SQL and can load it back into the editor, including its original scope and row limit. Page through the results or use **Copy page** and **Download page CSV** for the visible page.

## Resolve common errors

- **A dataset is missing.** Confirm the workspace and query scope. If the team has limited **Data admission**, ask a team manager whether the dataset or domain is admitted. Data administrators can check the underlying access grant.
- **A field or Measure is rejected.** Use its exact SQL reference and check its permissions for the operation. Use `COUNT(DISTINCT channel)` for a permitted distinct count.
- **A join is rejected.** Check that every source is in the selected domain and that each source is accessible. For a recurring report across unrelated datasets, ask the data administrator for a published wide table or virtual dataset.
- **The result expired or was cut off.** Rerun the statement for fresh results. Adjust the row limit or add more selective conditions if the preview reached its row cap.
