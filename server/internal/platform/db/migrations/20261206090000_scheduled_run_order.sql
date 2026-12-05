CREATE INDEX conversation_turns_active_schedule
    ON conversation_turns ((source->>'bindingId'))
    WHERE source->>'kind' = 'schedule' AND NOT (source ? 'test')
      AND status IN ('queued', 'running', 'waiting');

CREATE INDEX integration_runs_schedule_order
    ON integration_runs (binding_id, created_at, id)
    WHERE status IN ('pending', 'submitted') AND NOT test AND binding->>'kind' = 'schedule';
