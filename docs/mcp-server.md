# Facetivo MCP server

Open **MCP access** from the Workbench account menu and copy the server URL. Add it as a
Streamable HTTP MCP server. The client discovers OAuth and opens Workbench. Sign in, choose
the workspaces the client may use, and select the tools to allow in each workspace.

## Connect a client

Replace the example URL with the complete URL copied from **MCP access** in Workbench.
On first connection, sign in to Facetivo and choose the workspaces and tools to grant.

### Codex

Add the following entry to `~/.codex/config.toml`. Run `codex mcp login facetivo` to start
OAuth. Add `--no-browser` to print the authorization link and enter the callback URL manually.
See the [Codex MCP guide](https://developers.openai.com/codex/mcp).

```toml
[mcp_servers.facetivo]
url = "https://facetivo.example.com/api/workbench/mcp"
```

You can also register and authorize the server from the command line.

```sh
codex mcp add facetivo --url https://facetivo.example.com/api/workbench/mcp
codex mcp login facetivo
```

### Claude Code

Merge this entry into `.mcp.json` in your project root. Approve the project server when prompted,
then run `claude mcp login facetivo` or use `/mcp` inside Claude Code.
See the [Claude Code MCP guide](https://code.claude.com/docs/en/mcp#authenticate-with-remote-mcp-servers).

```json
{
  "mcpServers": {
    "facetivo": {
      "type": "http",
      "url": "https://facetivo.example.com/api/workbench/mcp"
    }
  }
}
```

### DeepSeek Harness

On a build with MCP OAuth support, such as `v0.2.3-alpha.4`, append the following item to
`$DSH_HOME/profiles/<profile>/cordis.patch.yml`. In **Plugins → Experimental plugins**, enable
**Connectors**. Open the `facetivo` server there and select **Connect**.
See the [DeepSeek Harness Connectors guide](https://github.com/deepseek-ai/deepseek-harness/blob/dsh-v0.2.3-alpha.4/packages/experimental/client-ui-connectors/README.md).

```yaml
- insert:
    - id: mcp-server-facetivo
      name: '@deepseek-ai/dsh-mcp-manager/server'
      config:
        serverName: facetivo
        transport: streamable-http
        url: https://facetivo.example.com/api/workbench/mcp
        oauth:
          credentialKey: mcp-client/facetivo
```

### WorkBuddy

Merge this entry into `~/.workbuddy/mcp.json` for all projects, or `.workbuddy/mcp.json` in the
project root. Complete the first sign-in when the client prompts you to connect.
See the [WorkBuddy MCP guide](https://www.codebuddy.cn/docs/workbuddy/From-Beginner-to-Expert-Guide/Function-Description/MCP-Guide).

```json
{
  "mcpServers": {
    "facetivo": {
      "type": "streamableHttp",
      "url": "https://facetivo.example.com/api/workbench/mcp"
    }
  }
}
```

For a WorkBuddy Enterprise custom connector, choose **MCP OAuth 2.1** and **Streamable HTTP**.
WorkBuddy's cloud needs to reach both the MCP API and the OAuth endpoints for cloud-managed credentials.
See the [WorkBuddy Enterprise connector documentation](https://cloud.tencent.com/document/product/1831/134453)
and [WorkBuddy OAuth setup](https://open.workbuddy.cn/docs/connector).

## Authorized workspaces and tools

Each authorization grants specific workspace and tool pairs. For example, a client can query
datasets in one workspace and edit dashboards in another. You can authorize your personal workspace,
teams you belong to and teams open to everyone. On each call the server rechecks workspace
access and applies the current permission rules for the tool and its assets.

- `tools/list` returns the tools available through the current authorization.
- If a tool is authorized in several workspaces, call it with `workspaceId`. If only one workspace
  is available for that tool, Facetivo selects it automatically. Use `personal` for your personal
  workspace and the workspace ID for a team workspace.
- Workspace tools such as dataset queries and document reads can run directly in the selected
  workspace. For a tool that needs a conversation, such as note search, pass `conversationId`
  for a conversation you own in that workspace. Facetivo applies that conversation's Agent
  configuration and data scope when you pass its ID.
- For a tool from a published third-party connection, send its original arguments inside
  the `input` object shown in the tool schema.
- To list the outbound channels available to a conversation, call `channel_send` with the
  conversation ID and omit the message fields. To send, provide `channelId`, `content`, and a
  new UUID in `requestId`. Reuse that request ID if you retry the same send.

The client keeps its own conversation history and presents any `ask_user` questions. WeCom
callback tools `channel_reply` and `begin_final_answer` are created inside a live inbound WeCom run.

## Manage and revoke access

In Workbench, open **MCP access** from the account menu. Choose **Edit permissions** for a
client authorization, update its workspace and tool selections, and save. Facetivo uses the
updated permissions on the next MCP request. The client keeps its current access and refresh
tokens and the authorization keeps its deadline. A client that caches its tool list may need
to refresh that list to show newly available tools. To remove all access, revoke the authorization.

Choose a duration when you approve access. The default is renewable, with a 30-day window
that restarts each time the client refreshes. For a fixed authorization, choose 1, 7, or 30 days.
The fixed period starts when the client first exchanges the authorization code. The client can
refresh during that period, and the original deadline still applies.

Access tokens last up to 10 minutes and expire by the authorization deadline. Refreshing uses
the authorization's current workspace and tool selections. To choose a new duration, sign in
again to create a new authorization. The previous grant stays active until it expires or you revoke it.

The account menu's **MCP access** dialog shows each client's workspaces and tools and the
deadline for a fixed authorization.
Revoking an authorization takes effect on the next call or refresh. Reuse of an unexpired refresh
token that has already been exchanged also revokes its authorization.

## Deploy the endpoint

Deploy the Workbench over HTTPS and route OAuth discovery under
`/.well-known/oauth-protected-resource/api/workbench/mcp` and
`/.well-known/oauth-authorization-server/api/workbench/mcp/oauth` to the API. The supplied
Workbench Nginx configuration and Vite development server already route these paths. Set
`APP_MCP_OAUTH_PUBLIC_ORIGIN` to the public API origin if a proxy changes the host or scheme.
Local `http://localhost` and loopback IPs work for development.

When the MCP API and Workbench use different origins, set both values on the API server.

```dotenv
APP_MCP_OAUTH_PUBLIC_ORIGIN=https://api.facetivo.example.com
APP_MCP_OAUTH_WORKBENCH_ORIGIN=https://workbench.facetivo.example.com
```

Clients connect to the API origin for MCP and OAuth discovery, code exchange and refresh. The
authorization endpoint opens `/s/me/mcp/authorize` on the Workbench origin. Route the Workbench's
`/api/workbench/` calls to the same API server so sign-in and consent use the Workbench session.
With the browser origin unset, the authorization page opens on the API request's origin.
