CREATE TABLE conversation_routine_edits (
    id uuid PRIMARY KEY REFERENCES tool_calls(id) ON DELETE CASCADE,
    routine_id uuid NOT NULL REFERENCES conversation_reminder_series(id) ON DELETE CASCADE,
    task text NOT NULL CHECK (octet_length(task) BETWEEN 1 AND 8000),
    status text NOT NULL DEFAULT 'pending_confirmation' CHECK (status IN ('pending_confirmation', 'applied', 'superseded')),
    confirm_by timestamptz NOT NULL
);

CREATE INDEX conversation_routine_edits_routine ON conversation_routine_edits(routine_id);
CREATE UNIQUE INDEX conversation_routine_edits_pending ON conversation_routine_edits(routine_id)
    WHERE status = 'pending_confirmation';
