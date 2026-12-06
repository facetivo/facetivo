# Connect and publish external tools

Publish operations from an OpenAPI service or an MCP server to make them selectable in Agents. In team spaces, managers maintain connections and members can browse published operations.

## Create a connection

1. Open **Resources → External tools** and select **New tool connection**.
2. For **OpenAPI**, enter the API base URL and paste an OpenAPI 3.x document in YAML or JSON. Start from a service address and specification supplied by its owner. Drag the bottom edge of the document editor to make it taller.
3. For **MCP**, enter a Streamable HTTP endpoint. Save the connection, then select **Discover operations** to fetch its tools.

### Choose authentication

- **HTTP Basic** uses a username and password. **Bearer token** uses a token.
- **Mutual TLS** uses a PEM client certificate and private key. Include the CA certificate when required.
- **Workload identity** uses a deployment-approved alias. Ask the deployment administrator to configure an alias if the list is empty.
- **Personal OAuth** uses a registered client. Register the form’s **Redirect URL** with the provider. OpenAPI needs issuer, authorization URL, and token URL. MCP can discover those endpoints from metadata when you leave them blank. To discover a protected MCP server, use **Authorize account** first if required.

## Publish and verify

Select the supported operations you intend to offer, then select **Publish selection**. Open the Agent’s **Tools → Choose external tools**, select the operations, and save. Start a conversation and ask for a known task that calls the service. Account authorization is prompted in the conversation for personal OAuth operations. Scheduled and inbound runs exclude tools that require personal OAuth.

See [Agent configuration](./agents) for tool selection and [signed inbound events](./webhooks-and-outbound) for webhook setup.

## If an operation is missing

If an operation is missing, check its publication and selection in this workspace. If discovery fails, check the HTTPS endpoint and authentication. For internal services, ask the deployment administrator to check network policy.
