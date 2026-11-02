-- A dashboard: answers arranged on a grid, and the filters that narrow all of them; and the folders
-- they are filed in.
--
-- The body is one jsonb document rather than a table of panels. A layout is read and written whole —
-- dragging one card moves the others — and a row per panel would make every drag a transaction over
-- N rows that still has to agree about what "the same layout" means.
--
-- Ownership is the page's rule, not a second one: a null `group_id` is somebody's own board, a
-- group's board is visible to its members. There is no grant table because a board is not a
-- capability: it draws answers, and every answer still asks its dataset for permission.
CREATE TABLE IF NOT EXISTS dashboard_folders (
    id         uuid PRIMARY KEY,
    name       text NOT NULL,
    parent_id  uuid REFERENCES dashboard_folders (id) ON DELETE CASCADE,
    -- NULL is a personal folder: its whole access rule is `created_by`, the same as a dashboard's.
    group_id   uuid REFERENCES groups (id) ON DELETE CASCADE,
    created_by uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    position   integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS dashboard_folders_place
    ON dashboard_folders (group_id, parent_id, position);

-- Folders are a table of their own rather than a parent on `dashboards`: a folder may hold folders, a
-- dashboard holds nothing, so the tree grows in one table and the dashboards hang off it. Deleting a
-- folder returns its dashboards to the top — a dashboard is somebody's work and a folder is a label on
-- it — while a folder inside it goes with it, since a folder's only content is the label.
CREATE TABLE IF NOT EXISTS dashboards (
    id          uuid PRIMARY KEY,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    group_id    uuid REFERENCES groups (id) ON DELETE RESTRICT,
    body        jsonb NOT NULL DEFAULT '{}'::jsonb,
    version     bigint NOT NULL DEFAULT 1,
    created_by  uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    -- Last, because this column arrived after the table did: a fresh database has to agree with an
    -- upgraded one about what order the columns are in.
    folder_id   uuid REFERENCES dashboard_folders (id) ON DELETE SET NULL,
    CONSTRAINT dashboards_name_length CHECK (char_length(name) BETWEEN 1 AND 120),
    CONSTRAINT dashboards_body_size CHECK (pg_column_size(body) <= 262144)
);

CREATE INDEX IF NOT EXISTS dashboards_group ON dashboards (group_id);
CREATE INDEX IF NOT EXISTS dashboards_owner ON dashboards (created_by);
CREATE INDEX IF NOT EXISTS dashboards_folder ON dashboards (folder_id);
