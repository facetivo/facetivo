ALTER TABLE conversations RENAME COLUMN wecom_private TO channel_private;

-- Channel routing is owned by the conversation independently of scheduling.
CREATE TABLE conversation_channel_routes (
    conversation_id uuid PRIMARY KEY REFERENCES conversations(id) ON DELETE CASCADE,
    binding_id uuid NOT NULL REFERENCES integration_bindings(id) ON DELETE CASCADE,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    agent_id uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    connector_id uuid NOT NULL REFERENCES connectors(id) ON DELETE CASCADE,
    group_id uuid REFERENCES groups(id) ON DELETE CASCADE,
    account_key text NOT NULL CHECK (btrim(account_key) <> ''),
    peer_type text NOT NULL CHECK (btrim(peer_type) <> ''),
    peer_id text NOT NULL CHECK (octet_length(peer_id) BETWEEN 1 AND 512)
);

CREATE INDEX conversation_channel_routes_binding ON conversation_channel_routes(binding_id);
CREATE INDEX conversation_channel_routes_peer ON conversation_channel_routes(connector_id,peer_type,peer_id);

CREATE TABLE conversation_channel_participants (
    turn_id uuid PRIMARY KEY REFERENCES conversation_turns(id) ON DELETE CASCADE,
    sender_id text NOT NULL CHECK (octet_length(sender_id) BETWEEN 1 AND 512)
);

ALTER TABLE conversation_turns
    ADD COLUMN publish_reply boolean NOT NULL DEFAULT false,
    ADD COLUMN reply_queued_at timestamptz;

CREATE INDEX conversation_turns_publish_reply ON conversation_turns(updated_at,id)
    WHERE publish_reply AND reply_queued_at IS NULL AND status='completed';

ALTER TABLE connector_socket_deliveries
    ADD COLUMN turn_id uuid REFERENCES conversation_turns(id) ON DELETE CASCADE;

CREATE UNIQUE INDEX connector_socket_deliveries_turn ON connector_socket_deliveries(turn_id) WHERE turn_id IS NOT NULL;

CREATE TABLE conversation_reminder_series (
    id uuid PRIMARY KEY,
    conversation_id uuid NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    origin_turn_id uuid NOT NULL REFERENCES conversation_turns(id) ON DELETE CASCADE,
    tool_call_id uuid NOT NULL UNIQUE REFERENCES tool_calls(id) ON DELETE CASCADE,
    task text NOT NULL CHECK (octet_length(task) BETWEEN 1 AND 8000),
    locale text NOT NULL,
    schedule jsonb NOT NULL,
    status text NOT NULL DEFAULT 'pending_confirmation' CHECK (status IN ('pending_confirmation', 'active', 'paused', 'canceled', 'expired')),
    generation bigint NOT NULL DEFAULT 0,
    confirm_by timestamptz NOT NULL,
    next_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((next_at IS NOT NULL) = (status = 'active'))
);

CREATE INDEX conversation_reminder_series_due ON conversation_reminder_series(next_at,id) WHERE status = 'active';
CREATE INDEX conversation_reminder_series_confirmation ON conversation_reminder_series(confirm_by) WHERE status = 'pending_confirmation';
CREATE INDEX conversation_reminder_series_conversation ON conversation_reminder_series(conversation_id);

CREATE TABLE conversation_reminders (
    id uuid PRIMARY KEY,
    conversation_id uuid NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    origin_turn_id uuid NOT NULL REFERENCES conversation_turns(id) ON DELETE CASCADE,
    tool_call_id uuid NOT NULL REFERENCES tool_calls(id) ON DELETE CASCADE,
    routine_id uuid REFERENCES conversation_reminder_series(id) ON DELETE CASCADE,
    routine_generation bigint NOT NULL DEFAULT 0,
    task text NOT NULL CHECK (octet_length(task) BETWEEN 1 AND 8000),
    locale text NOT NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'submitted', 'failed', 'completed')),
    failure_code text NOT NULL DEFAULT '',
    due_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at > due_at),
    available_at timestamptz NOT NULL,
    lease_token uuid,
    turn_id uuid REFERENCES conversation_turns(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT conversation_reminders_turn_receipt_check CHECK (status NOT IN ('submitted', 'completed') OR turn_id IS NOT NULL)
);

CREATE INDEX conversation_reminders_due ON conversation_reminders(available_at, id) WHERE status IN ('pending', 'submitted');
CREATE INDEX conversation_reminders_expiry ON conversation_reminders(expires_at);
CREATE INDEX conversation_reminders_conversation ON conversation_reminders(conversation_id);
CREATE UNIQUE INDEX conversation_reminders_one_shot ON conversation_reminders(tool_call_id) WHERE routine_id IS NULL;
CREATE UNIQUE INDEX conversation_reminders_occurrence ON conversation_reminders(routine_id, due_at) WHERE routine_id IS NOT NULL;

-- Earlier installations may have applied the original WeCom reminder schema on its own.
-- Copy every row before removing that schema. A fresh installation needs only the tables above.
DO $$
DECLARE
    legacy_reminders boolean := to_regclass(format('%I.wecom_reminders', current_schema())) IS NOT NULL;
    legacy_routines boolean := to_regclass(format('%I.wecom_routines', current_schema())) IS NOT NULL;
    legacy_outbox boolean := EXISTS (
        SELECT 1 FROM pg_attribute
        WHERE attrelid=to_regclass(format('%I.connector_socket_deliveries', current_schema()))
            AND attname='reminder_id' AND NOT attisdropped);
BEGIN
    IF NOT legacy_reminders AND NOT legacy_routines AND NOT legacy_outbox THEN
        RETURN;
    END IF;
    IF NOT (legacy_reminders AND legacy_routines AND legacy_outbox) THEN
        RAISE EXCEPTION 'incomplete legacy reminder schema';
    END IF;

    -- Identical copies collapse. Conflicting conversation routes or turn participants must fail
    -- the migration rather than pick an arbitrary destination or participant.
    INSERT INTO conversation_channel_routes
        (conversation_id,binding_id,actor_id,agent_id,connector_id,group_id,account_key,peer_type,peer_id)
    SELECT conversation_id,binding_id,actor_id,agent_id,connector_id,group_id,bot_id,chat_type,chat_id
    FROM wecom_routines
    UNION
    SELECT conversation_id,binding_id,actor_id,agent_id,connector_id,group_id,bot_id,chat_type,chat_id
    FROM wecom_reminders;

    INSERT INTO conversation_channel_participants(turn_id,sender_id)
    SELECT origin_turn_id,sender_id FROM wecom_routines
    UNION
    SELECT origin_turn_id,sender_id FROM wecom_reminders;

    INSERT INTO conversation_reminder_series
        (id,conversation_id,origin_turn_id,tool_call_id,task,locale,schedule,status,generation,confirm_by,next_at,created_at,updated_at)
    SELECT id,conversation_id,origin_turn_id,tool_call_id,task,locale,schedule,status,generation,confirm_by,next_at,created_at,updated_at
    FROM wecom_routines;

    -- The old worker could have submitted a turn immediately before a restart, while the reminder
    -- row still lacks its turn receipt. Recover the known turn from the durable client key.
    UPDATE wecom_reminders r SET turn_id=(
        SELECT t.id FROM conversation_turns t
        WHERE t.conversation_id=r.conversation_id
            AND (t.client_message_id='wecom-reminder:'||r.id::text OR t.source->>'reminderId'=r.id::text))
    WHERE r.turn_id IS NULL;
    IF EXISTS (SELECT turn_id FROM wecom_reminders WHERE turn_id IS NOT NULL GROUP BY turn_id HAVING count(*)>1) THEN
        RAISE EXCEPTION 'multiple legacy reminders share an owning turn';
    END IF;

    INSERT INTO conversation_reminders
        (id,conversation_id,origin_turn_id,tool_call_id,routine_id,routine_generation,task,locale,status,failure_code,
        due_at,expires_at,available_at,lease_token,turn_id,created_at,updated_at)
    SELECT id,conversation_id,origin_turn_id,tool_call_id,routine_id,routine_generation,task,locale,
        CASE WHEN status IN ('delivery_queued','sent','unknown') THEN 'completed' ELSE status END,failure_code,
        due_at,expires_at,available_at,lease_token,turn_id,created_at,updated_at
    FROM wecom_reminders;

    UPDATE connector_socket_deliveries d SET turn_id=r.turn_id
    FROM wecom_reminders r WHERE r.id=d.reminder_id;

    -- Keep old delivery IDs and payloads. A receipt without its owning turn must fail the upgrade.
    IF EXISTS (SELECT 1 FROM connector_socket_deliveries WHERE reminder_id IS NOT NULL AND turn_id IS NULL) THEN
        RAISE EXCEPTION 'legacy reminder delivery has no owning turn';
    END IF;

    -- Historical settled replies must stay settled, even if their old delivery receipt was pruned.
    UPDATE conversation_turns t SET publish_reply=true, reply_queued_at=COALESCE(
        d.created_at,
        CASE WHEN r.status IN ('delivery_queued','sent','unknown','failed') THEN r.updated_at END)
    FROM wecom_reminders r LEFT JOIN connector_socket_deliveries d ON d.reminder_id=r.id
    WHERE t.id=r.turn_id;

    ALTER TABLE connector_socket_deliveries DROP COLUMN reminder_id;
    DROP TABLE wecom_reminders;
    DROP TABLE wecom_routines;
END $$;
