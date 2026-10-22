-- A document is a page somebody writes: one row of markdown, held in a tree.
--
-- `parent_id` is the tree. There is no separate folder table on purpose: a folder is a document
-- with children, which is what a page in a wiki is anyway, and two tables in one tree means two
-- sets of rules for moving, deleting and naming things that look identical to a reader.
--
-- `body` is the whole page as text, not a set of blocks. A block model would be a second
-- representation of the same writing, and everything that edits it — a tool, an editor, a renderer
-- — would have to agree on the block shapes. Text needs no such agreement.
--
-- `slug` is what a URL carries, and it is fixed once the page exists: renaming a document must not
-- silently break a link somebody pasted into a chat. It is unique across the platform rather than
-- per owner, so a link means one page and never "whoever's page has that name".
--
-- `format` has one value today. The column exists because a page that is not markdown is a
-- different renderer and a different escaping problem, and that should be a deliberate migration
-- rather than a string typed into a form.

CREATE TABLE IF NOT EXISTS documents (
    id         uuid PRIMARY KEY,
    owner_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    parent_id  uuid REFERENCES documents (id) ON DELETE CASCADE,
    position   integer NOT NULL DEFAULT 0,
    title      text NOT NULL DEFAULT '',
    slug       text NOT NULL,
    format     text NOT NULL DEFAULT 'markdown',
    body       text NOT NULL DEFAULT '',
    version    bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT documents_title_length CHECK (char_length(title) <= 200),
    CONSTRAINT documents_body_length CHECK (char_length(body) <= 1000000),
    CONSTRAINT documents_format CHECK (format IN ('markdown'))
);

CREATE UNIQUE INDEX IF NOT EXISTS documents_slug_uniq ON documents (lower(slug));

-- The tree is read one owner at a time and painted in sibling order, so the index is the query:
-- whose pages, under which parent, in the order somebody put them.
CREATE INDEX IF NOT EXISTS documents_owner_tree
    ON documents (owner_id, parent_id, position, created_at);
