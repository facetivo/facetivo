# Run native SQL

Open the SQL workbench from **Datasources** to browse database objects, test queries, or run scripts in the engine’s native dialect. Statements use the database privileges of the configured connection account.

## Open the workbench and run a statement

1. Find the connection in **Datasources** and follow its **SQL** link to open the editor.
2. Choose a database or schema in the left pane and browse or search the tables. Select a table to inspect its columns or insert table and column references into the editor.
3. Enter SQL in the editor. **Run** executes the selection when text is selected, or the statement at the cursor otherwise.
4. Check the status and data under Results. You can request cancellation for a queued or running query. Use **My queries** to reopen a run you submitted.

## Run a PostgreSQL script

**Run script** sends the editor contents to one database session. Completed statements produce results in order. Table results, command results, and statement errors each have their own position in Results.

If a statement fails, open its result and review any earlier results. The engine and the script’s transaction boundaries determine whether later statements ran and work was rolled back. The other engines provide **Run** for the selection or current statement.

## Configure queues and timeouts

Open **Query limits** in the workbench to set connection concurrency, queue timeout, and execution timeout. New submissions use updated timeouts. A shorter dataset timeout still applies.

The results area stores bounded previews. A completed preview can be reopened for one hour. Access is checked again when you reopen it.

## Publish a statement as a dataset

If you can create datasets, select one query or put the cursor inside it, then choose **Save as dataset**. Enter the name, slug, and domain. In **Datasets**, review field usage, measures, and access before verifying with the intended account. Published data is queried through Dataset SQL and its configured governance rules in Workbench.
