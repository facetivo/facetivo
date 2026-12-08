# Receive webhooks and send messages

An inbound webhook starts an Agent from an event. An outbound channel gives an Agent a destination it can use when asked to send a message. Set up both in the workspace where the Agent will run.

## Receive a signed event

1. In **Integrations → Connections**, create an **Inbound Webhook**. Copy the URL and signing secret when the connection is created. Give them only to the trusted sending service.
2. Select **Add trigger**, choose an Agent, and configure the input. For example, if the payload has an order region, write `Review the new shipment in {{order.region}}`. You can also filter on a specific payload field.
3. Save and enable the trigger. The sender posts JSON containing a stable `eventId` and a `payload` object. It sends `Content-Type: application/json` and the current Unix time in seconds in `X-Event-Timestamp`. For `X-Event-Signature`, use the signing secret to calculate a hex HMAC-SHA256 of the timestamp, a dot, and the exact JSON body bytes.
4. Use **Test trigger** to review the Agent result, then check the sender’s first signed event in **Run history**. A test bypasses the actual endpoint and its signature.

## Give the Agent a destination

Create or choose a suitable outbound connection in **Connections**. Under the Agent’s **Settings → Outbound channels**, choose the connection and give it a recognizable name. You can also add or override a destination from **More actions → Outbound channels** in an existing conversation. For a WeCom WebSocket destination, choose a chat that has already messaged the bot. To make a group available to select, mention the bot in that group.

Ask the Agent to send specific content to the named destination and check the delivery outcome.

## If an event or delivery is missing

If a signed request is rejected, check the sender’s clock and whether it signed the bytes it actually sent. When retrying the same event, reuse its `eventId` with the same payload.

If an outbound action is absent, check the enabled channel and the Agent’s send instructions. In **Run history**, check the error before retrying a rejected delivery. A missing acknowledgement leaves delivery unconfirmed.
