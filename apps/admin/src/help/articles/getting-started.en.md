# Get started in Admin

Confirm the service is healthy, then set up sign-in, models, business data, or time series for Workbench. Verify each setup with an account that will use it.

## Open Admin for the first time

1. Sign in using your deployment’s sign-in method. Password deployments accept a username or email and password. External identity deployments use the configured sign-in entry.
2. Open **Overview** and check the API status, environment, and version to confirm you are configuring the intended deployment.
3. Open **Users** to inspect existing accounts. Use **Access** to confirm that operators have the roles they need to manage the platform, models, or data. Some pages and actions appear according to your permissions.

## Enable the capabilities the team needs

| Team needs | Set up in Admin | Verify in Workbench |
| --- | --- | --- |
| Conversations and agents | [Connect a provider](./providers) and enable at least one model with the **Chat** purpose | Open the model picker and send one test message |
| Relational queries | [Test the datasource](./datasources), then [publish a dataset](./datasets) and grant access | Open **Datasets** in the intended workspace and run a query |
| Time-series queries | [Connect Prometheus and grant access](./prometheus) | Check the connection in a Prometheus panel or agent in the intended workspace |
| Team collaboration | [Create a group](./roles-and-groups) and save its members | Switch to the team workspace as a member |

## Verify before handing over

- Have an operator sign in to Admin and perform a routine task, such as testing a connection or updating a field.
- Have a user find and query data in the intended Workbench space. Verify personal and team workspaces separately.
- Use **Audit** to check recent configuration changes and **Query log** to troubleshoot SQL failures. For model or Prometheus connections, start with the test result on the relevant page.
