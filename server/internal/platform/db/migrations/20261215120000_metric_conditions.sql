-- Each metric revision retains its own rule. Names resolve in its workspace and dataset.
ALTER TABLE dataset_definition_versions ADD COLUMN requires jsonb
    CHECK (requires IS NULL OR (kind = 'metric' AND jsonb_typeof(requires) = 'object'
        AND requires ? 'mode' AND requires->>'mode' IN ('all', 'any')
        AND requires ? 'conditions' AND jsonb_typeof(requires->'conditions') = 'array'
        AND jsonb_array_length(requires->'conditions') > 0));
