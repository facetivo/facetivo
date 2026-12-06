# External tools

In **Resources → External tools**, create an OpenAPI connection by pasting an OpenAPI 3.x document,
or create an MCP connection by entering its Streamable HTTP endpoint and discovering its tools.
Publish individual operations, then select them under **Tools** in the Agent editor. Team managers
maintain the connections and publish their operations. Team members can browse the published tools
in the same section. Each connection's operations are available to Agents in that workspace.
To take an operation out of service for existing conversations, unpublish it on the connection.

| Authentication | Setup | Scheduled and inbound runs |
| --- | --- | --- |
| HTTP Basic | Username and password | Available |
| Bearer | Static token | Available |
| Personal OAuth | Pre-registered OAuth client with Authorization Code and PKCE | Excluded from the Agent's tool catalogue |
| X.509 mTLS | PEM client certificate and private key, with an optional CA bundle | Available |
| Workload identity federation | A deployment-approved alias that exchanges a projected JWT for a short-lived Bearer token | Available |

Use `APP_EXTERNAL_TOOLS_OAUTH_CALLBACK` for the public HTTPS Workbench origin and the
`/api/workbench/external-tools/oauth/callback` path. Register the full redirect URL
displayed in the connection form with the OAuth provider. MCP can discover the issuer
and OAuth endpoints from server metadata. Configure these endpoints when importing OpenAPI.
Each person authorizes their own account when a conversation reaches an OAuth tool.
An authorized account can be disconnected from the Workbench account menu.

For a private HTTPS service, add its exact hostname and optional port to
`APP_EXTERNAL_TOOLS_PRIVATE_HOSTS`. The transport verifies TLS, resolves DNS within
the configured network policy, and refuses redirects.

Configure `APP_EXTERNAL_TOOLS_WORKLOAD_IDENTITIES` as a JSON object keyed by aliases.
Each entry has a display `name`, approved team IDs in `groups` or personal user IDs in
`users`, and a `source`. The source fixes the mounted `tokenFile`, `tokenUrl`,
`resourceEndpoint`, `assertionAudience`, and access-token `audience`. It can include a
`clientId` and `scopes`. The default `mode` is `token_exchange` for RFC 8693.
`entra` uses the token as a client assertion and requires the resource's fixed
`/.default` scope. Workbench selects a name from this configuration.
