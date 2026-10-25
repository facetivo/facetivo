-- A page can be read by anybody, not only by the people it belongs to.
--
-- Personal pages were private by construction: their owner, and nobody else. That left "let
-- somebody read this page" with one answer for a page outside your own tree — a share link — and a
-- link is a credential somebody has to carry around. A public page is readable by any account this
-- deployment has, opened by the slug it already had, which is what an internal wiki is.
--
-- It is visibility, not permission. Writing stays with the owner and the group the page lives in; a
-- stranger reading a page is exactly that. Default private is what every page written before this
-- migration already is, so no row needs rewriting.
ALTER TABLE documents
  ADD COLUMN IF NOT EXISTS visibility text NOT NULL DEFAULT 'private';

ALTER TABLE documents DROP CONSTRAINT IF EXISTS documents_visibility;
ALTER TABLE documents
  ADD CONSTRAINT documents_visibility CHECK (visibility IN ('private', 'public'));

-- A page in a group is read by that group and has no public half: a group that could open its pages
-- to the whole deployment would be a door none of its members agreed to. Rows written while that was
-- still possible are closed here.
UPDATE documents SET visibility = 'private' WHERE group_id IS NOT NULL AND visibility = 'public';
