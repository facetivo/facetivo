# Start and continue conversations

Start a conversation to query data, work with artifacts, or ask an Agent to carry out a task. You can return to existing work from the conversation list.

## Start a task

1. Open **Conversations** in the workspace that contains the resources you want to use.
2. Choose an agent on the home page or pick a model at the bottom of the composer. Selecting an agent’s suggested starting point adds it to your draft so you can edit it before sending.
3. State the time range, criteria, and result you want. For example, “Compare weekly order counts for the last four complete weeks. Show the result by channel and include the SQL.”
4. Send your message. If the Agent asks a clarifying question, respond with the requested details or use the available skip action.

When you return in the same browser tab, your new conversation draft keeps the agent or model you chose. If the agent has changed or your selection is unavailable in the current list, choose again before sending.

From the **More actions** menu, open **Handbook** to attach reference material, **Notes** to review conversation notes, and **Memory** to review remembered information. The menu can also show **Outbound channels** in an existing conversation.

To use Facetivo tools from Codex or another external Agent, open [MCP access](./mcp-server) from the account menu. When a tool needs a conversation, provide the ID of a conversation you own in an authorized workspace.

[Add reusable knowledge to the Handbook](./handbook) or [configure an Agent for recurring work](./agents).

## Find or share an answer

Select **Search conversations** in the header to search by title in the current space. Outside text fields and editors, press Ctrl+K or ⌘K to open search. Use the arrow keys to choose a result and press Enter to open it. In the search field, Esc clears the text. Press Esc with the field empty to close search.

In **Recent conversations** and **All conversations**, **Draft** indicates unsent text saved in this browser tab. To revise an earlier message, select **Use this message again** next to your message. This appends the text to your draft for you to review before sending.

Select the conversation title in the header to rename it. The share action lets you review what a shared link will contain. Select only the turns and attachments you intend to publish.

## When a request pauses

- For a personal OAuth tool, select **Authorize** and complete the provider prompt, or select **Skip authorization**. Use **Authorized apps** in the avatar menu to revoke access.
- If the live stream disconnects, use the reconnect action to refresh the conversation state.
- If a dataset or tool is unavailable, check the workspace, Agent settings, and your own access. Using a shared Agent does not grant access to the owner’s resources.
