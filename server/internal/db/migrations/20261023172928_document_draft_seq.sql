-- A draft has two possible writers now: the person typing and a run editing on their behalf. What
-- tells a writer that it lost the race is the order the writes happened in, so every write takes the
-- next number. A writer that computed its change from an older number is refused rather than
-- applied — its edit was made against a page that has since moved.
ALTER TABLE document_drafts ADD COLUMN IF NOT EXISTS seq bigint NOT NULL DEFAULT 1;
