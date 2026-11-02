-- Asking a dataset a question is its own capability, separate from describing one: a dataset is
-- published to be read, and the people who read it are not the people who edit its columns.
INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('data:datasets:query', 'Query datasets',
     'Ask a dataset a question: its measures over its dimensions, narrowed by its filters.',
     'data', 63)
ON CONFLICT (key) DO NOTHING;
