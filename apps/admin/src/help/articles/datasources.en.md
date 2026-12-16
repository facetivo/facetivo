# Connect and manage datasources

A datasource stores a database connection and its credentials. Administrators use it to browse tables, run native SQL, and publish data for Workbench.

## Create and test a connection

1. In **Datasources**, select **+** (New datasource). Enter a name and slug, then select the engine. The available engines are MySQL, PostgreSQL, StarRocks, and ClickHouse.
2. Enter the host, port, database, and database account. Engines with catalog support can also take a connection default. The database and catalog defaults affect how native SQL resolves object names.
3. On the **Connection** tab, select the pulse icon (**Test connection**). Review the result, then select **Create**. When editing an existing connection, leave the password blank to keep the stored password.

If the test fails, check network access from the API service, host and port, database name, and credentials. If the test passes and a table is missing, check whether the database account can read its metadata and access the table.

## Limit who can use a connection

1. Under the datasource’s **Access** tab, verify that the connection is **Enabled**.
2. Turn on **Who may query** to restrict the connection. The grant list becomes available after the connection is saved.
3. Reopen the connection and add authorized users or groups. An administrator publishing a dataset on a restricted connection also needs access to that connection.

Workbench users query published datasets. Set their permissions on the dataset or domain. Datasource grants govern who can use the connection in Admin.

To inspect the source database directly, open the [native SQL workbench](./native-sql) from the connection row.

## Edit, disable, or delete a connection

Choose the connection’s name to edit it. Select the pulse icon at the end of the row to test the connection again. With delete permission, select the trash icon to open the confirmation dialog. Deleting removes the saved connection and credentials from Facetivo. Before changing a connection, check the datasets, domains, and SQL workbenches that rely on it, then test it again.
