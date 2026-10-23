-- A draft is the page somebody is writing, kept apart from the page as it is published.
--
-- Why a table rather than a column on `documents`: the published body is what a reader gets, and a
-- draft is what one writer is in the middle of. They have different lifetimes (a draft is deleted
-- when it is published), different write rates (a draft is written every couple of seconds while
-- typing, a page changes when somebody decides it is done), and — once a page can be shared — a
-- different number of them. A column would carry a second copy of every body and answer none of
-- that.
--
-- `base_version` is the published version this draft started from. It is what lets publishing say
-- "the page moved underneath you" instead of quietly overwriting an edit nobody saw.

CREATE TABLE IF NOT EXISTS document_drafts (
    document_id  uuid NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    owner_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title        text NOT NULL DEFAULT '',
    body         text NOT NULL DEFAULT '',
    base_version bigint NOT NULL DEFAULT 1,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    -- One draft per writer per page. Today a page has one writer, so this is also a limit of one;
    -- the second column costs nothing now and is the whole answer when it is not.
    PRIMARY KEY (document_id, owner_id)
);

CREATE INDEX IF NOT EXISTS document_drafts_owner
    ON document_drafts (owner_id, updated_at DESC);
