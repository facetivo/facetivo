# Workbench integrations

Open **Integrations** in the personal or team workspace that owns the connection. Each workspace
has its own connections, inbound triggers, and run history. Team managers maintain connections,
triggers and Agent outbound channels. Members can use those Agent channels and configure
outbound overrides on their own conversations. A run and its conversation are visible to the
account that ran it. Select targets and connections from the same workspace. Use **Add trigger**
from an inbound connection to carry that connection into the trigger editor.
Configure **Outbound channels** in the Agent's settings, or open **More actions** in the
composer to review and override channels. A conversation with an Agent also links to the
Agent's configuration.

A trigger runs with the current permissions of the account that set it up. Connections keep
their credentials and approved recipients in one place. The same WeCom WebSocket connection
can receive messages, reply to the chat that sent a message, and send proactively to a configured
recipient.

| Trigger | What it does |
| --- | --- |
| Schedule | Starts an Agent or conversation at a calendar time |
| Inbound Webhook | Starts an Agent or conversation after a signed JSON event matches |
| WeCom WebSocket | Starts an Agent or conversation on a matching direct message or mention in an approved group |

## Trigger context

Triggers target an Agent. Scheduled and Webhook events start a fresh conversation and enter the
persistent turn queue. WeCom messages start a fresh conversation by default. When configuring
the trigger, choose to continue the same WeCom chat if you want shared context within each group
chat and separate context for each private sender.

Real WeCom conversations are internal to their trigger. Their messages and replies stay out of
Workbench conversations and run history. An explicitly submitted test uses a separate
conversation with external delivery disabled. Run history shows its sample input and result.

## Scheduling

Choose daily, one or more weekdays, one day of the month, an exact date and time, or a five-field
crontab. Recurring schedules use the selected IANA time zone. A day of the month that does not
exist is skipped. At daylight saving transitions, a missing wall-clock minute is skipped and
both real instants in a repeated minute are eligible to run. A single date and time resolves to
one absolute time. A single run that comes due while the server is offline is submitted on
restart. Recurring schedules resume at the current or next scheduled minute.

## Signed inbound events

Create an **Inbound Webhook** connection, and copy the endpoint and secret at creation. The
secret is encrypted in the database. The sender supplies a stable event ID in
`{"eventId":"order-123-shipped","payload":{"type":"order.shipped","region":"east"}}`.
Send a POST with these headers:

| Header | Value |
| --- | --- |
| `Content-Type` | `application/json` |
| `X-Event-Timestamp` | Unix seconds, within five minutes of the server's time |
| `X-Event-Signature` | Hex HMAC-SHA256 over the timestamp, a dot, and the exact JSON body bytes, keyed by the text form of the secret |

Each inbound Webhook or WeCom connection can have one inbound trigger. A paused trigger
reserves its connection until the trigger is deleted or assigned to another connection.
Agents and conversations may continue to use a WeCom connection for outbound deliveries.
Deleting the connection pauses and detaches its inbound trigger. The trigger can be assigned
another connection, and its history remains available.
The same endpoint and event ID return the same
receipt if the payload and thread key match. Reusing an ID with different values returns a conflict.
The receipt identifies the runs, skipped bindings, and validation failures.

## Trigger input

Each trigger supplies the variables for the Agent input template. Scheduled runs supply
`scheduledAt`. WeCom supplies `text` and `chatType`. An inbound Webhook supplies the fields
from the sender's `payload` object. For example, a template can reference `{{order.region}}`
when the payload contains `{"order":{"region":"east"}}`.

You can filter an event by one field. In WeCom, select direct message or group chat for a
chat type filter. Values remain literal after template substitution. If a
matching event is missing a field used in its template, the run records the missing field.

## Delivery

An Agent supplies default outbound declarations. A conversation can add its own destinations
and override the Agent's declaration for the same destination. Disabling a conversation's
override also disables its inherited declaration for that destination. Declarations are
resolved with the current account's access to the connections.

The Agent sees the destination labels and the conditions from its current declarations. It
decides whether to call `channel_send` and writes the outbound text. For a WeCom WebSocket
destination, choose a chat that has already contacted the bot. Group chats also require approval
in the connection settings. You can change a declaration's name or conditions. Create a
declaration to choose a different destination.

Choose a reply mode on the WeCom trigger. **Reply tool** adds `channel_reply` and any
configured reply conditions to the Agent's instructions. Only text passed to the tool is sent.
**Final assistant answer** updates one message in the original chat. For a longer turn the message
first shows that the Agent is working. When the Agent calls `begin_final_answer`, the text from the
next model step appears as it is written. A model that answers directly still sends its completed
answer. Reasoning and tool output stay internal. **No reply** leaves the chat unanswered.
Existing triggers with replies enabled use the reply tool.

WeCom controls who can send a direct message to the bot. A direct message can start the
connection's enabled trigger when the message matches its conditions. For group chats, ask a
member to @mention the bot once. Refresh the group list in the connection settings and approve that
chat. A group member can then start a request with an
@mention followed by the question. Each chat's messages run in order, while separate chats can
run independently.

Temporary disconnects retry automatically. If credentials are rejected, check the Bot ID and
Bot Secret and save the connection. If another WebSocket client has taken over the same bot,
disconnect that client before saving to reconnect.

## Debug a WeCom chat

On a saved WeCom WebSocket connection, open **Debug** and generate a command. The connection
owner or a team manager chooses whether to include history and how long the authorization
lasts, from 1 to 120 minutes. The one-use command expires in five minutes.

Send the `/facetivo debug <token>` command to the bot in the chat being debugged. In an approved
group, @mention the bot before the command. The sender can override the initial options with
`--history`, `--no-history`, or `--ttl=15m`. Authorization covers only that chat's messages
with the bot and can be revoked in the chat with `/facetivo debug stop`. In a group, any member may
revoke. The person who generated the command can also revoke it in Workbench.

The message timeline shows WeCom input and Agent responses in time order. Open a message's
diagnostics to see the message and sender IDs, request and stream IDs, and WeCom
acknowledgement outcomes. A rejection shows the WeCom error code. An
acknowledgement timeout indicates unknown delivery and should be checked in the original chat.
The debugger captures frame diagnostics while a chat is authorized. History can include
earlier turns traceable to that chat, including the current continuing conversation. Earlier
individual new-conversation turns created before chat correlation was added cannot be recovered
by chat. Ordinary conversation and run-history pages continue to exclude live WeCom chats.

Run history shows delivery results and the first error. A delivery can be retried once when
the original destination is still available and the receiver definitively rejected the request.
An attempt with a missing acknowledgement stays unconfirmed. Changing an HTTP destination
prevents retrying earlier deliveries through the new address.
