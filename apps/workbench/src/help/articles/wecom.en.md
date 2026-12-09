# Connect a WeCom bot

Receive direct messages and group mentions from a WeCom intelligent bot. A WebSocket connection can trigger an Agent and send its reply back to the originating chat.

## Add and test the connection

1. In the workspace that owns the bot, open **Integrations → Connections**, select the add button, and choose **WeCom WebSocket**.
2. Enter the WeCom Bot ID and Bot Secret. Select **Test connection**, then save and check that the connection shows **Connected**. When editing a saved connection, leave the secret blank to keep it.
3. From the connection, use **Add trigger** and select an Agent. One inbound connection can be assigned to one trigger. Under **Agent input**, select a fresh conversation per message or **Continue the same WeCom chat**.
4. Set **Reply mode** to send the final assistant answer, send only when the Agent calls the reply tool, or send no reply. Save and enable the trigger.

## Verify private and group chats

Send a short private message and check whether the reply matches the selected mode. In a group where the bot is installed, mention it with your question. A matching message starts the enabled trigger, which follows the configured reply mode. A continuing trigger keeps separate context for each group or private sender.

To ask about a message, quote it in WeCom and write your question. Mention the bot in group chats. The Agent receives the quoted text, any voice transcript from WeCom, and a type label for quoted images, files, or videos.

## Ask for a reminder in WeCom

With replies enabled, ask the bot in the original chat. For example, “Check East China inventory again in ten minutes and send me the result here,” or “Remind me tomorrow at 9 a.m. to review inventory.” Reminders run once, within 365 days. Local times use **Asia/Shanghai** by default. Include a time zone if needed.

The bot confirms the time once the reminder is saved. At that time, it uses the Agent’s current permissions and tools to run any requested query again. The result goes only to the chat where you asked. Chat content and reminders stay outside ordinary Workbench conversation and run history. There is no separate outbound channel to configure for this reminder.

If a delivery acknowledgement is missing, the bot leaves delivery unconfirmed and does not resend it. Check the original chat for the message.

## Schedule recurring tasks in a WeCom group

With replies enabled, group members can ask the bot for recurring tasks.

1. In a group where the bot is installed, mention it and ask for a routine, such as “At the start of each hour, query the previous full hour’s order count and post it here.” You can include a five-field cron expression (minute, hour, day of month, month, weekday). For example, `0 * * * *` runs at the start of each hour. You can also specify a daily, weekday, or weekly schedule. The time zone defaults to **Asia/Shanghai** and can be specified in your message.
2. Within 15 minutes, the requester mentions the bot in the same group and sends the exact `/facetivo routine confirm <id>` command from the proposal. The task starts after confirmation.
3. In the same group, the requester can mention the bot and send `/facetivo routine list` to view their tasks. Use `/facetivo routine pause <id>`, `/facetivo routine resume <id>`, or `/facetivo routine cancel <id>` to manage one.

To edit the task content, mention the bot in the same group, identify the routine, and describe the change. Send the returned `/facetivo routine confirm-edit <proposal-id>` command within 15 minutes. Future runs use the revised content with the original routine ID and schedule.

Each run uses the original WeCom conversation as context, including when normal incoming messages start fresh conversations. The bot queries again when the task requires current data, then posts to the same group through the existing connection. Skipped runs are not backfilled.

## Diagnose missing replies

If your message stays on “Working,” mention the bot in the same group and send `/facetivo stop`. In a direct chat, send the command by itself. The bot requests cancellation of the turn you started. Queued messages continue, and you can resend the original request to run it again. Saved reminders stay scheduled.

Check the connection status, trigger conditions, and reply mode. In a group, check that the bot is installed and that the message mentions it. A **Test trigger** run checks the Agent with sample input while skipping external delivery. Real chat content stays outside ordinary conversation and run history.

If the same Agent uses a tool in Workbench but cannot call it from WeCom, check whether it requires [personal OAuth](./external-tools). Inbound runs exclude those tools.

To investigate a real chat, open **Debug** on the connection and generate a command. Choose the authorization duration and whether to include history. A participant sends the command in that chat to grant access to its bot messages and reply diagnostics. In a group, mention the bot first. Send `/facetivo debug stop` in the same chat to revoke.
