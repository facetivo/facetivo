-- What a page *is* is its body, and the address it lives at is not: a slug survives a rewrite, so
-- "this page was allowed to run" has to be about the bytes. Each body carries its digest, written
-- by the same statement that writes the text so the two can never disagree.
--
-- sha256 is in the server rather than in the browser: one computation per write instead of one per
-- keystroke, and the number is then a property of the stored page that anything can compare — the
-- reading pane today, an audit or a run tomorrow.
ALTER TABLE documents ADD COLUMN IF NOT EXISTS body_sha256 text NOT NULL DEFAULT '';
ALTER TABLE document_drafts ADD COLUMN IF NOT EXISTS body_sha256 text NOT NULL DEFAULT '';

UPDATE documents
SET body_sha256 = encode(sha256(convert_to(body, 'UTF8')), 'hex')
WHERE body_sha256 = '';

UPDATE document_drafts
SET body_sha256 = encode(sha256(convert_to(body, 'UTF8')), 'hex')
WHERE body_sha256 = '';
