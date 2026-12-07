# Use Facetivo tools from an external Agent

1. Open **MCP access** in the Workbench account menu and copy the server URL.
2. Add it as a Streamable HTTP server in Codex or another external Agent.
3. Sign in when the browser opens. The list includes your personal workspace, teams you belong to and teams open to everyone. Select a workspace and choose the tools the client may call. Switch workspaces to choose more tools, then choose an access duration and approve.

Renewable access expires after 30 days without a refresh. A fixed authorization expires after 1, 7, or 30 days, even if the client refreshes during that time. Calls use the selected tools and your current permissions in each workspace. The client can query data or use workspace assets directly. Tools such as conversation notes need the ID of a conversation you own in the selected workspace.

In **MCP access** in the account menu, choose **Edit permissions** on a client authorization to change its workspaces and tools. The changes take effect on the next request with the client's current tokens. You can also review fixed deadlines or revoke an authorization. To change the duration, sign in from the client to create a new authorization. The previous grant stays active until it expires or you revoke it.
