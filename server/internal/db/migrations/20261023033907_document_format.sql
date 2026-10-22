-- A page is written in one of two formats, and both of them are text.
--
-- The column has been there since the first schema, with one value and a note explaining why it
-- carried a CHECK at all: "a page that is not markdown is a different renderer and a different
-- escaping problem, and that should be a deliberate migration rather than a string typed into a
-- form." This is that migration.
--
-- `html` exists for the page that arrives as markup rather than as prose: an exported report, a
-- snippet pasted from somewhere, anything that needs a table with a rowspan or a `<details>` that
-- folds. Markdown cannot express those, and turning the whole page into a markdown page just to
-- store it would mean the reader seeing something other than what the author wrote.
--
-- What the second format does NOT change is storage: the body is still the page as text, one
-- representation, what the editor edits and what a search reads. Nothing is sanitized on the way in
-- and nothing is rewritten on the way out, so the sanitizer stays a property of the renderer —
-- which means it can be tightened without touching a single page somebody already wrote.

ALTER TABLE documents DROP CONSTRAINT IF EXISTS documents_format;
ALTER TABLE documents ADD CONSTRAINT documents_format CHECK (format IN ('markdown', 'html'));
