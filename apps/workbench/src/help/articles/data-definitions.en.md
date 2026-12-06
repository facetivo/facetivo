# Create reusable data definitions

A data definition gives a metric calculation or a filter a stable SQL name for one dataset in your workspace. Use it to keep a reporting convention consistent across SQL, Agents, and dashboard panels. Queries resolve the current definition and apply the dataset's published rules to its expression.

## Choose the right dataset and workspace

Select **Personal** to maintain your own definitions. In a team space, editors can maintain shared definitions. People who can query the dataset can use the definitions visible in that space. A definition from another workspace is resolved separately even if it has the same name.

Open **Resources → Datasets**, select a dataset you can query, then open **Data definitions**. For an existing administrator-published calculation, look in **Measures** on the same dataset. Measures can be referenced by their published name, while workspace definitions use an `@` reference.

## Create a metric and a filter

Select **New definition**. In **Field type**, choose **Metric** for a numeric expression or **Filter** for a boolean row condition. Set a **SQL reference name**. It starts with a lowercase letter or underscore, followed by lowercase letters, digits, or underscores, and is fixed after creation.

On an example `shipments` dataset, create the following definitions. Use your own dataset and its published fields if these differ.

- Create a **Metric** with SQL name `shipment_count` and expression `COUNT(*)`.
- Create a **Filter** with SQL name `direct_channel` and expression `channel = 'direct'`. The dataset needs to allow this field in filters.

Enter just the expression, then fill in **Display name**. Use the platform's default content language if one is configured. Add translations in the language tabs as needed. Use the description to record what gets counted, the unit, and any assumptions that another person needs to reuse it correctly. Select **Save changes**.

## Use and check the definitions

Run the following in **SQL query**. The result should be one row counting the shipments that meet the filter.

```sql
SELECT @shipment_count AS shipment_count
FROM shipments
WHERE @direct_channel
```

With multiple sources in a query level, identify where a definition belongs using an alias such as `s.@direct_channel`. Inside a CTE, use the reference where the dataset is read. The outer query can then use the resulting column name.

In a dashboard data panel, open **Data definitions** in the fields pane. Add the metric to the panel's numbers or add the filter as a fixed condition. Preview the result against a known case. Tell an Agent the definition's name and the data you want, and it can find the same definition when analyzing in this workspace with access to the dataset.

## Change or retire a definition

Edit the expression or wording on the definition's details. An expression change applies to subsequent queries and saved panels using that name. Verify affected reports before changing what it counts. **Retire definition** makes that reference unavailable to future runs, so replace it in affected SQL and panels first.

If a reference is missing, check the spelling, active workspace, source dataset, and whether the definition is still active. If the expression fails validation, review field permissions and output type. Use a numeric expression for a metric and a boolean condition for a filter. Dataset access and the published field rules still apply wherever you use the reference.
