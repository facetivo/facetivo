# Identity

Two questions get asked on every request. **Who is calling** may be answered here or somewhere
else, depending on which door the deployment has. **What they may do** is never answered
anywhere else: the role, its rank and its permissions are read from `users`, `roles` and
`role_permissions` on every request, so a demotion lands on the next call and no credential can
outlive it.

## Two doors, never both

`APP_AUTH_MODE` picks one. A process that served both would have to answer "and if this fails,
try that" on every request, which is how a fallback becomes the way in.

| | `standalone` | `external` |
| --- | --- | --- |
| who checks the credential | this process (`password_hash`) | the issuer (a signature) |
| what opens an account | a password | a `(issuer, subject)` pair |
| who signs the session | this process (`APP_JWT_SECRET`) | the issuer, for a front door to keep |
| routes | `login`, `logout`, `me/password`, `users/{id}/password` | none of those: they do not exist |
| a new account appears | when an administrator creates it | on the subject's first request |

## One account table

Both doors write the same row. Which column is populated is the deployment's decision, so both
are nullable and the schema does not have to know:

```sql
password_hash     text                                              -- standalone
external_issuer   text                                              -- external
external_subject  text
CHECK (external_subject IS NULL OR external_issuer IS NOT NULL)
CREATE UNIQUE INDEX users_external_subject_uniq
    ON users (external_issuer, external_subject) WHERE external_subject IS NOT NULL;
```

An identity is a pair, not a string: `sub` is only unique *within* an issuer, so keeping the
issuer on the row is what makes a changed `APP_EXTERNAL_ISSUER` an explicit `403` instead of a
silent re-bind. The partial index matters because a row whose subject an administrator has
cleared has none, and every such row would collide with every other under a plain unique index.

## The local door

`UserService.Authenticate(identifier, password)` — the handle or the address, and the secret.
The address is contact metadata, not a second credential: both resolve to the same row, and the
hash is the only secret there is.

The two failures it can report — no such account, wrong password — are one answer, down to the
time it takes to say it. An account that has no hash (created by an issuer) costs the same.

A session is a token this process signs, carrying **which account and nothing else**:

```go
claims{ Sub: userID, Iss: "facetivo", Exp: now + APP_TOKEN_TTL }
```

No role, no permissions. Authority is read from the database on every request, exactly as it is
for a token from an issuer, so a session issued before a demotion cannot outlive it. The token
goes into an `HttpOnly`, `SameSite=Lax` cookie and is never handed to a script.

| | |
| --- | --- |
| `PATCH /auth/me/password` | needs the current password: a browser left signed in must not be enough to lock its owner out |
| `POST /users/{id}/password` | somebody else's secret; needs `platform:users:update` and outranking them |
| `POST /auth/logout` | clears the cookie. A stateless session cannot be recalled, only outlived — which is why its lifetime is a policy |

## A password somebody else typed

Two places write a secret the account's owner did not choose: creating an account, and replacing
one somebody forgot. Both go through `IssuePassword`, which sets `must_change_password` on the row
alongside the hash. `SetPassword` — the account changing its own — clears it. The fact lives in the
row, not in the client that would otherwise have to remember it.

While it is set, `requireAuth` serves three things and refuses the rest with
`403 password_change_required`: `GET /auth/me`, `PATCH /auth/me`, `PATCH /auth/me/password`.
Logging out needs no session, so it is not on the list. This is the difference between a prompt and
a rule: a script holding that cookie gets an answer, not a suggestion.

The session is not reissued when the password is replaced. The claims carry which account, not what
state it is in, so the same cookie keeps working and the console only has to refetch `/auth/me` to
be let back in.

`APP_BOOTSTRAP_PASSWORD` is *not* flagged: whoever runs the deployment chose it, and there is
nobody standing behind the account to replace it.

Only the local door consults the flag. An external deployment has no form to replace a password on,
so honouring it there would be a locked door with no key — the check runs only where the process
signs its own sessions.

## The external door

`SignIn.Resolve(ctx, token)` — the only path from a token to a caller:

```
1. verifier.Verify(token)                → (issuer, subject), and nothing trusted beyond it
2. GetBySubject(issuer, subject)         → the account
3. not found                             → create it — there is no other branch
4. status == suspended                   → 403 account_suspended
5. touchLogin                            → last seen, at most once every five minutes
```

| `APP_EXTERNAL_JWKS_URL` | `APP_EXTERNAL_HMAC_SECRET` |
| --- | --- |
| RS256/ES256/PS256… from a published key set | HS256 with a shared secret |
| preferred: this process cannot mint tokens | fallback: whoever holds the secret can |

Setting both is a startup failure, not a preference. `iss` must equal `APP_EXTERNAL_ISSUER` and
must not be `facetivo` — that name is what this process signs its own sessions under, and the two
must never be mistakable for each other. `aud` is checked when set; `exp` is required. The
algorithm allowlist follows the key source: a key set never admits an HMAC algorithm by default,
because "verify this HMAC with the RSA public key" is the one confusion a signature check does
not survive. The default key-set allowlist is `RS256,ES256`; an issuer that signs with Ed25519
needs `APP_EXTERNAL_ALGS=EdDSA` written out, because no default can guess which curve it publishes.
Entries are matched against the name a token carries, so any case works.

The key set is read once at boot — a URL that cannot be read stops the process instead of the first
sign-in — and then kept fresh by a background read every ten minutes, so no request waits for a
fetch. A request naming an unknown `kid` reads it again on the spot, at most once per thirty seconds,
so a forged `kid` cannot turn every request into a fetch. If the issuer is unreachable, a key that
verified a moment ago keeps verifying.

This door has no session of its own: no login route, no logout route, no call to `SetCookie`
anywhere in it. The front door hands the token along as `Authorization: Bearer`, or in a cookie
named by `APP_SESSION_COOKIE`, and a process that never began a session has nothing to end.
`GET /api/admin/auth/config` and `GET /api/workbench/auth/config` both return `{mode, loginUrl, logoutUrl}`.
The original `GET /api/auth/config` also works for existing clients.

## First sight of a subject is the row

There is no "may this person have an account" question, because there is no state in which the
answer is no. Grants, roles, ownership of a conversation and eligibility for a data source all
point at a `users` row; a verified subject without one can be authorized to do nothing, so the
row is created rather than refused. This is an upsert on every request, not a provisioning step
that can be skipped:

| Setting | Default | What happens |
| --- | --- | --- |
| `APP_EXTERNAL_DEFAULT_ROLE` | `member` | what a new account gets; must exist at boot, so a typo stops the process |
| `APP_EXTERNAL_ALLOW_GROUPS` | empty = anyone | the token must intersect the list, or `403 group_not_allowed` — the one remaining gate on *whether* a row appears |

A deleted account keeps its pair, so the person it belonged to cannot come back on their own:
their next request finds no row, tries to create one, and collides with the one still holding the
pair. Deletion is a bar, not a pause; lifting it means an administrator acting on the row.

## What a claim may never decide

The role, the status, the memberships. In external mode `groups` is read for exactly one purpose:
whether a *new* account may be created at all. It never changes an existing account, so a token
that has lost a group loses nothing but the ability to mint further accounts. A standalone session
carries no claims to read in the first place.

## The first account

`APP_BOOTSTRAP_PASSWORD` (standalone) or `APP_BOOTSTRAP_SUBJECT` (external) seeds the owner when
`users` is empty. Either way it is opened like every other account, so there is no second kind of
credential to rotate or to forget. Boot order matters: migrations run first, because the default
role and the password column have to exist before anything is written.

Production refuses to boot with the development password written into this repository.

## Handles

External accounts use the subject itself as the username: no suffix, email localpart, case folding
or truncation. This applies to first sign-in, bootstrap and accounts an administrator creates.
Standalone usernames keep their existing validation. The display name is the token's `name`, or its
address, or its subject. Identity lookup remains `(issuer, subject)`; authority is the local role.

## What this refuses to do

- **No lifecycle sync.** Deleting somebody upstream does not delete them here. This owns login,
  not the roster; SCIM and deprovisioning are a different piece of work with a different failure
  mode.
- **No group-to-role mapping.** Directory groups gate creation; they never decide authority.
- **One identity per account.** Two subjects from the same issuer are two accounts, always.
- **No password in external mode.** Not a fallback, not a break-glass. The routes do not exist.

## What was traded away

- **A password hash is a liability.** `standalone` keeps bcrypt cost 12 and a 72-byte ceiling; it
  also means a leaked database is a leaked set of password hashes, which `external` never has.
- **A stateless session cannot be revoked.** Logout clears the cookie, and a copied token stays
  valid until it expires. `APP_TOKEN_TTL` is the bound on that, not the logout.
- **External needs a front door.** Nothing there can put a token in a cookie, so a browser needs
  a gateway or an issuer redirect that does.
- **`APP_EXTERNAL_HMAC_SECRET` is a shared secret.** Anyone who can reach this process holding it
  can be anybody. A published key set has no equivalent exposure.

## Errors

| Code | Status | Means |
| --- | --- | --- |
| `unauthorized` | 401 | no credential, or one this process will not accept |
| `invalid_credentials` | 401 | handle unknown or password wrong — deliberately indistinguishable |
| `no_password` | 403 | this deployment signs in through an issuer; there is no password here |
| `password_change_required` | 403 | the password on file was typed by somebody else; replace it before anything else |
| `group_not_allowed` | 403 | no account, and the token carries no allowed group |
| `identity_conflict` | 409 | that subject, or the address the issuer supplied, already belongs to another account — a deleted one included |
| `account_suspended` | 403 | the account exists and is suspended — a valid credential does not override this |
| `unknown_role` | 500 | `APP_EXTERNAL_DEFAULT_ROLE` names a role that does not exist |
