DO $$
BEGIN
    -- Local previews that ran the final draft already have the target schema.
    IF EXISTS (SELECT 1 FROM schema_migrations WHERE version = '20261209100000_remove_middleware_sharding.sql') THEN
        RETURN;
    END IF;

    ALTER TABLE dataset_domains
        ALTER COLUMN datasource_id DROP NOT NULL,
        ADD COLUMN IF NOT EXISTS sharding jsonb,
        DROP CONSTRAINT IF EXISTS dataset_domains_sharding_check;
    ALTER TABLE datasets DROP CONSTRAINT datasets_source_check;

    -- Move routes saved by the per-dataset preview into their own domains.
    IF EXISTS (SELECT 1 FROM pg_attribute
        WHERE attrelid = 'datasets'::regclass AND attname = 'shard_route' AND NOT attisdropped) THEN
        WITH legacy AS (
            SELECT id, slug, shard_keys, shard_route, gen_random_uuid() AS domain_id,
                CASE WHEN slug ~ '^[a-zA-Z_]' THEN translate(slug, '.-', '__')
                    ELSE 'dataset_' || translate(slug, '.-', '__')
                END AS logical_table
            FROM datasets WHERE shard_route IS NOT NULL
        ), created AS (
            INSERT INTO dataset_domains (id, name, sharding)
            SELECT domain_id,
                CASE WHEN EXISTS (SELECT 1 FROM dataset_domains dd WHERE lower(dd.name) = 'shards · ' || slug)
                    THEN 'Shards · ' || slug || ' · ' || id ELSE 'Shards · ' || slug END,
                jsonb_strip_nulls(jsonb_build_object(
                    'keys', shard_keys,
                    'script', shard_route->'script',
                    'engine', shard_route->'engine',
                    'allowFanout', shard_route->'allowFanout',
                    'tables', jsonb_build_object(logical_table, shard_route->'tables')
                ))
            FROM legacy RETURNING id
        )
        UPDATE datasets d
        SET domain_id = legacy.domain_id, table_name = legacy.logical_table, shard_keys = '[]'::jsonb
        FROM legacy JOIN created ON created.id = legacy.domain_id
        WHERE d.id = legacy.id;

        ALTER TABLE datasets DROP COLUMN shard_route;
    END IF;

    -- Middleware never exposed the physical allowlist. Require a DSL route before resuming reads.
    IF EXISTS (SELECT 1 FROM pg_attribute
        WHERE attrelid = 'datasets'::regclass AND attname = 'shard_keys' AND NOT attisdropped) THEN
        UPDATE datasets d
        SET enabled = false, version = version + 1, updated_at = now()
        WHERE d.shard_keys <> '[]'::jsonb OR (
            d.kind = 'physical' AND EXISTS (
                SELECT 1 FROM dataset_domains dd
                WHERE dd.id = d.domain_id AND dd.sharding->>'mode' = 'external'
            )
        );
        ALTER TABLE datasets DROP COLUMN shard_keys;
    END IF;

    UPDATE dataset_domains
    SET sharding = CASE WHEN sharding->>'mode' = 'internal' THEN sharding - 'mode' END,
        version = version + 1
    WHERE sharding ? 'mode';

    ALTER TABLE datasets ADD CONSTRAINT datasets_source_check CHECK (
        (kind = 'physical' AND table_name <> '' AND (datasource_id IS NOT NULL OR domain_id IS NOT NULL))
        OR (kind = 'virtual' AND datasource_id IS NOT NULL AND statement <> '')
        OR (kind = 'table' AND datasource_id IS NULL)
    );
    ALTER TABLE dataset_domains ADD CONSTRAINT dataset_domains_sharding_check CHECK ((
        (sharding IS NULL AND datasource_id IS NOT NULL)
        OR (datasource_id IS NULL AND jsonb_typeof(sharding) = 'object'
            AND NOT (sharding ? 'mode')
            AND jsonb_typeof(sharding->'keys') = 'array'
            AND jsonb_typeof(sharding->'tables') = 'object'
            AND jsonb_typeof(sharding->'script') = 'string')
    ) IS TRUE);
END;
$$;
