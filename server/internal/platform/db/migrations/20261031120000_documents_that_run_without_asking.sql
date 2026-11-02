-- Which documents run as written, without asking each time.
--
-- Three things a person can vouch for, from narrowest to widest: one document as it is now, one
-- writer's documents, one place's documents. All three are the same question — "may this run
-- without asking me again" — so they are one table with a principal, the shape the grant tables
-- already use.
--
-- A document is vouched for as the text it was when somebody said so: a document keeps its address
-- while its body changes, and the body is the code. The other two name a source rather than a
-- text, which is why only a document row carries a digest.
CREATE TABLE IF NOT EXISTS document_run_trust (
    user_id        uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    principal_type text NOT NULL CHECK (principal_type IN ('user', 'group', 'document')),
    -- No foreign key: it points into three tables. A row whose principal is gone matches nobody
    -- and is dropped on the way out, which is how the grant tables live with the same shape.
    principal_id   uuid NOT NULL,
    -- The digest of the body that was trusted, and only for a document.
    body_sha256    text,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, principal_type, principal_id),
    CONSTRAINT document_run_trust_body CHECK ((principal_type = 'document') = (body_sha256 IS NOT NULL))
);
