-- Access follows ownership; a rank is only for what nobody owns.
--
-- Seven capabilities described "may this account use the product" rather than a decision about a
-- particular row, and every row behind them already had an owner: a conversation is its creator's,
-- an agent is its author's, a memory is a note somebody wrote for themselves, and a dataset or a
-- connection is either open to everybody here or restricted to named people and groups. Kept, they
-- made the default role's first experience "nothing works until an administrator grants it" — a
-- member could open the workbench and not start a conversation, hold a grant to a dataset and still
-- be refused with a message about their role.
--
-- What stays is what has no owner to ask: the platform itself (users, roles, settings), the model
-- endpoints, and editing a shared connection or dataset.
DELETE FROM permissions WHERE key IN (
    'ai:conversations:create',
    'ai:conversations:delete',
    'ai:agents:create',
    'ai:memories:write',
    'data:datasources:query',
    'data:datasets:query',
    'platform:groups:create'
);

-- A group is somebody's, and making one is not a platform act.
--
-- Membership is what every access rule reads: the pages that live in a group, an agent shared with
-- it, a grant to it. Only an administrator could add somebody, so "let these four read this" waited
-- on an administrator — while the same four could already write into the group. The creator now
-- owns it and decides who is in it, and anybody signed in may make one, because the alternative was
-- that the deployment's first group waited for an administrator while a page did not.
--
-- `platform:groups:*` stays as the administrator's answer, which covers every group — including one
-- whose creator has gone. Existing rows keep NULL for that same reason: nobody recorded who made
-- them, and inventing an owner would hand somebody control of a group they never ran.
ALTER TABLE groups ADD COLUMN IF NOT EXISTS created_by uuid REFERENCES users (id) ON DELETE SET NULL;
