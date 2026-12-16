# Connect Prometheus and grant access

Make a Prometheus or compatible service available to Workbench. Verify it with the built-in PromQL runner and grant access to the spaces that need its metrics.

## Create a connection and choose authentication

1. In **Prometheus**, select **+** (New connection). Enter a name and the base URL before `/api/v1`. For Amazon Managed Service for Prometheus (AMP), include the workspace path.
2. Choose **None**, **Basic**, **Bearer token**, or **AWS SigV4** according to the service. Authenticated connections require HTTPS.
3. On the **Connection** tab, select the pulse icon (**Test connection**). Once the test succeeds, configure access and select **Create**. When editing saved authentication credentials, follow the field hint to leave a stored password, token, or secret unchanged.

### Set up AWS SigV4

Enter the AWS region and pick a **Credential source**. **Server AWS credential chain** uses credentials available to the API service. **Access keys** requires an access key ID and secret, with a session token for temporary credentials. Use `aps` as the signing service for AMP. If the test fails, check region, signing service, workspace path, and the credentials’ read permissions.

## Choose the workspaces that can query

In **Access**, choose **All signed-in users** or **Selected people and teams**. Open connections are available in personal and team spaces.

For a restricted connection, a person’s grant applies in their personal space, and a team’s grant applies in its team space. You can also grant **All personal workspaces**. After narrowing access, verify affected personal and team spaces separately. Workbench metric patterns select relevant metrics on an authorized connection.

## Verify PromQL

1. Use the query icon on the connection row to open **PromQL query**. Enter `up` or another known expression.
2. **Instant** evaluates at one time. **Range** uses start and end times and a step in seconds.
3. Run the query and review the samples and times. If the connection test succeeds and there are no samples, check the expression, time range, and the source metric. If queries work in Admin and the connection is missing in Workbench, check the workspace’s grant.
