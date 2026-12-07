# Connect a WeCom bot

Receive direct messages and group mentions from a WeCom intelligent bot. A WebSocket connection can trigger an Agent and send its reply back to the originating chat.

## Add and test the connection

1. In the workspace that owns the bot, open **Integrations → Connections**, select the add button, and choose **WeCom WebSocket**.
2. Enter the WeCom Bot ID and Bot Secret. Select **Test connection**, then save and check that the connection shows **Connected**. When editing a saved connection, leave the secret blank to keep it.
3. From the connection, use **Add trigger** and select an Agent. One inbound connection can be assigned to one trigger. Under **Agent input**, select a fresh conversation per message or **Continue the same WeCom chat**.
4. Set **Reply mode** to send the final assistant answer, send only when the Agent calls the reply tool, or send no reply. Save and enable the trigger.

## Verify private and group chats

Send a short private message and check whether the reply matches the selected mode. To use a group, first mention the bot in that group, refresh the group list in the connection settings, and approve the group. Send another mention with the actual question. A continuing trigger keeps separate context for each group or private sender.

To ask about a message, quote it in WeCom and write your question. Mention the bot in group chats. The Agent receives the quoted text, any voice transcript from WeCom, and a type label for quoted images, files, or videos.

## Diagnose missing replies

Check connection status, trigger settings, group approval, and reply mode. A **Test trigger** run checks the Agent with sample input while skipping external delivery. Real chat content stays outside ordinary conversation and run history.

If the same Agent uses a tool in Workbench but cannot call it from WeCom, check whether it requires [personal OAuth](./external-tools). Inbound runs exclude those tools.

To investigate a real chat, open **Debug** on the connection and generate a command. Choose the authorization duration and whether to include history. A participant sends the command in that chat to grant access to its bot messages and reply diagnostics. In a group, mention the bot first. Send `/facetivo debug stop` in the same chat to revoke.
