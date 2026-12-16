# Publish datasets and field rules

A dataset publishes a source table, local table, or query for use in Workbench. The publisher defines field usage, approved measures, and when results may return detail.

## Choose a dataset source

1. In **Datasets**, select the table with a plus sign (**New dataset**). Enter the name and **Slug**. The name is used when browsing, and the slug identifies the dataset in Dataset SQL. Select a data domain or keep the dataset standalone.
2. **Existing table** reads from a datasource. Choose the connection, database or schema, and table. On StarRocks, you can select a catalog or use the connection default. Selecting the table loads its source columns.
3. **Query** uses one native statement as the data source. Enter the SQL and finish editing to load its output fields. Use this to publish a logical table with administrator-approved join logic.
4. **Local table** stores its rows in Facetivo. Add columns and enter rows, or import a file. When there are no columns, the file’s first row can supply their names.

## Set allowed field uses

In **Columns**, find the field and set the flags that reflect its allowed use. Open column properties to see its type, description, or format. Expand complex fields to examine their members.

| Use | Effect |
| --- | --- |
| **Dimension** | Allows outputting, grouping by, or sorting by the field’s value |
| **Filterable** | Allows predicates to use the field |
| **Aggregatable** | Allows approved statistical operations to use the field |
| **Temporal** | Declares time semantics. Set the storage format, epoch unit, or time zone as applicable for text and timestamp encodings |

Review accessible sensitive fields and their nested leaves. Give calculated columns explicit usage flags as well. Accurate display names and descriptions help people and agents understand the business meaning.

## Publish measures and set the result policy

1. In **Measures**, add a reusable measure. Enter its name, expression, and description. Use Dataset SQL expressions over this dataset’s fields, such as `SUM(amount)`.
2. In **Access → Query results**, select **Allow detail** or **Aggregate only**. Aggregate-only results must return an aggregate or published measure. Dimensions can be grouped or returned alongside the aggregate, and a group can still contain only one row.
3. [Configure dataset or domain grants](./domains-and-access), then save the dataset. Changes apply immediately. In the intended Workbench space, test a query that should succeed and another that the field or access rule should reject.

## Troubleshoot missing columns or datasets

Test the datasource and check that its database account can view the table schema. Confirm the database, schema, and catalog. For a query source, verify that the SQL runs on the source and returns the expected columns. If a dataset is missing in Workbench, check dataset and domain grants and the current team’s data admission.
