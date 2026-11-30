ALTER TABLE agents ADD COLUMN data_scope jsonb,
    ADD CONSTRAINT agent_data_scope_object CHECK (data_scope IS NULL OR jsonb_typeof(data_scope) = 'object');

-- Keep the reference after an agent is deleted so its threads cannot expand to the group default.
ALTER TABLE conversations ADD COLUMN data_scope_agent_id uuid;
UPDATE conversations SET data_scope_agent_id = agent_id
WHERE group_id IS NOT NULL AND agent_id IS NOT NULL;

ALTER TABLE audit_events DROP CONSTRAINT audit_events_entity;
ALTER TABLE audit_events ADD CONSTRAINT audit_events_entity
    CHECK (entity_type IN ('dataset', 'datasource', 'dataset_domain', 'group', 'agent'));
