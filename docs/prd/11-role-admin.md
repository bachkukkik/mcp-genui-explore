# PRD 11 — Role Administration

> Funnel stage 4 (intent). Grounded in `docs/prd/08-identity-rbac.md` (the
> identity model, the `authorize()` gate and AC-GEN-137) and in that topic's
> raw source. No layer-2 `kb/` page covers user administration yet, so this
> topic cites the stage-4 doctrine it extends and marks what it invents as
> `[ASSUMPTION]` (funnel rule 2). ACs follow AGENTS.md §5 numbering.

## Context

PRD 08 puts every person and every role in PocketBase's `users` collection and
guards the `roles` field: the collection rules refuse a self-update that
carries `roles`, and the request hooks reject any request-driven role change
that is not a superuser's (AC-GEN-137, `app/identity_guard.go`). That closes
privilege escalation, but it also closes *administration*. The build has
exactly two ways to create a user or grant a role:

1. `GENUI_BOOTSTRAP_ADMIN_EMAIL` / `GENUI_BOOTSTRAP_ADMIN_PASSWORD`, which
   reconcile that account on every boot: the env password is re-applied when
   the stored one no longer validates, `verified` and the `admin` role are
   re-asserted while other roles survive, and a `_superusers` record is
   upserted from the same pair so PocketBase's own `/_` dashboard accepts it.
   The env pair wins, so an in-app password change reverts on the next
   restart.
2. The superuser CLI (`genui superuser upsert`) plus a superuser REST PATCH.

A deployment with no shell — the Dokploy target this project is built for —
has neither. Adding a second person, promoting a viewer to operator, or
demoting someone who left therefore needs infrastructure access. Solo
operation (P1) tolerates that on day one and fails on day two.

Constraints are PRD 08's: one binary, one data file, PocketBase owns auth and
data (P1–P3). A second admin UI stack, a separate admin database or a role
claim in a token are all out.

## Decision

**One admin-only surface, three faces, and one write path per noun.** The
console, the JSON API and the MCP tool all call `applyRoles`, which calls the
store's `setRoles`, which is a server-side `app.Save`. Request hooks never see
these writes, so the AC-GEN-137 guard stays exactly as it is. Passwords have
their own write path, `applyPassword` → `setPassword`, on the console and the
JSON API only: a model must never set a credential.

| Face | Path | Identity | Deny |
|---|---|---|---|
| Console | `GET /admin`, `POST /admin/users`, `POST /admin/users/{id}/roles`, `POST /admin/users/{id}/password` | browser session cookie, CSRF double-submit on every POST | 303 to `/login`, then 403 |
| JSON API | `GET/POST /api/admin/users`, `PUT /api/admin/users/{id}/roles`, `PUT /api/admin/users/{id}/password` | `authenticator.resolve`: cookie, OAuth bearer, or PocketBase users token | 401 unauthenticated, 403 non-admin |
| MCP | tool `set_user_roles` `{email, roles[]}` | the request's principal | tool error, no payload |

Three rules make the surface safe:

- **Admin means a real user.** `adminOnly` requires `kind == user` and the
  `admin` role. The static `MCP_BEARER_TOKEN` principal is a deployment
  credential; `newAuthenticator` refuses to give it `admin`, and `adminOnly`
  checks the kind as well, so even a misconfigured `GENUI_SERVICE_ROLE=admin`
  cannot administer users (PRD 08, *Static service credential*).
- **One vocabulary.** `parseRoles` accepts only `viewer`, `operator`, `admin`,
  collapses duplicates, refuses anything else, and returns rank order so a
  form round-trip is stable. Every face parses with it.
- **No lockout by that surface.** `applyRoles` refuses to remove `admin` from
  the acting user. Because only an admin may act, the actor always remains an
  administrator, so a sequence of console/API/MCP writes cannot reach zero
  admins. A superuser CLI or REST write is outside that guarantee and stays an
  operator escape hatch.

`set_user_roles` stays registered on every MCP server, so a non-admin's direct
call gets a named denial rather than "unknown tool"; `toolsListFilter` removes
it from that caller's `tools/list`. Hiding and denying are both true, matching
the `show_ops_card` precedent.

The console is server-rendered `html/template` with no build step: one table
row per user, one form per row, a create form below it. The API exists because
a script or a chat host cannot fill in a form; the MCP tool exists because the
host can. All three are thin adapters over the same store calls.

## Design

### Create and role rules

- A created user is `verified` with the submitted roles and no signup flow.
- Email is required; password is at least 12 characters (`minPasswordLen`).
- A duplicate email is `409` on the API and the page, never a silent update;
  the operator changes that user's roles instead.
- An unknown role is `400`; an unknown user id is `404`; a self-demotion is
  `400` with a message naming the reason.

### Passwords

- An admin sets any user's password from that user's console row or through
  `PUT /api/admin/users/{id}/password`. Both call `applyPassword`, a
  server-side `app.Save`; no collection rule is loosened and no MCP tool
  exists, so a model cannot set a credential.
- Setting an admin's own password is allowed on purpose: it is the recovery
  path on a host that offers no command to run — a `scratch` image with no
  shell. For the bootstrap account it is a stopgap, because the env pair is
  re-applied on the next restart; the durable change is a deployment secret.
- One rule governs sessions: **you keep the session you are using, and anyone
  else whose password you reset is signed out.** PocketBase rotates a user's
  auth token key on every password change, and that rotation invalidates every
  PocketBase auth token the user holds — the browser cookie session and bearer
  calls to `/mcp` alike. `setPassword(id, password, keepSession bool)` takes
  the standard rotation by default and writes the key back only when asked.
- A reset of another user therefore always rotates that user's key. The
  console renders one checkbox, `revoke_sessions`, labelled *Sign out all my
  sessions (including this one)*, on the actor's own row only; every other row
  carries the hint *Signs this user out everywhere.* The API reads the same
  flag: ignored for another user, `false` by default for the actor's own row.
- OAuth access and refresh tokens (`oauth_tokens`) and Slack identity links
  are independent of the token key, so they outlive a password change. A reset
  revokes PocketBase sessions, not granted OAuth tokens.
- The value is never logged and never echoed. The row form asks for it twice
  (`autocomplete="new-password"`), the log line names actor, target and
  whether sessions ended, and both faces answer with `id` and `email` only.

### Why a PocketBase users token is accepted

`authenticator.resolve` already accepts a `users` collection auth token
(`userFromToken`, which refuses a `_superusers` token). A script can therefore
log in through `/api/collections/users/auth-with-password` and call the admin
API without an OAuth dance. The token identifies a person, not the deployment,
so `adminOnly` sees the same shape a cookie session produces.

## Success criteria

Unit IDs are `AC-GEN-05N`, e2e `AC-GEN-15N`, per AGENTS.md §5.

### Unit — rules and guards

- **AC-GEN-050** — `parseRoles` accepts a subset, collapses duplicates,
  returns rank order, trims whitespace and refuses an unknown or empty value.
  _Verify:_ `app/admin_test.go` (AC-GEN-050).
- **AC-GEN-051** — `applyRoles` refuses an admin's self-demotion and leaves
  the stored roles unchanged; a second admin may demote that user; a promotion
  lands; an unknown id is `errNotFound`.
  _Verify:_ `app/admin_test.go` (AC-GEN-051).
- **AC-GEN-052** — `adminOnly` is true only for a `user`-kind principal holding
  `admin`; it is false for a viewer, an operator, a nil principal, and a
  service principal carrying `admin`.
  _Verify:_ `app/admin_test.go` (AC-GEN-052).
- **AC-GEN-053** — `createManagedUser` refuses a short password and an empty
  email (`errBadInput`), creates a verified viewer, and refuses a duplicate
  email (`errConflict`).
  _Verify:_ `app/admin_test.go` (AC-GEN-053).
- **AC-GEN-054** — `setPassword` refuses a short password (`errBadInput`) and
  an unknown id (`errNotFound`); the new password authenticates while the old
  one fails. `applyPassword` rotates another user's token key whatever
  `revokeSelf` says, so a token minted before the reset no longer resolves. An
  actor's own reset keeps its pre-change token while `revokeSelf` is false, and
  drops it when true. Neither the log line nor the user JSON carries a value.
  _Verify:_ `app/admin_test.go` (AC-GEN-054).

### E2E — the wire

- **AC-GEN-150** — signed out, `GET /admin` answers 303 to `/login`; an admin
  cookie gets 200 and the user table; a viewer cookie gets 403; the admin API
  lists both users.
  _Verify:_ `tests/e2e/admin_e2e.py` (AC-GEN-150).
- **AC-GEN-151** — a form POST without a CSRF token is 400; with one, the
  admin creates a viewer which then logs in; the viewer's
  `show_genui_card` succeeds and `genui_action` is a tool error; after the
  admin promotes it to operator over `PUT /api/admin/users/{id}/roles`, the
  same user's `genui_action` succeeds.
  _Verify:_ `tests/e2e/admin_e2e.py` (AC-GEN-151).
- **AC-GEN-152** — an admin's self-demotion is 400; creating a duplicate email
  is 409; a viewer's `GET /api/admin/users` is 403; the static service token's
  `GET /api/admin/users` is 403.
  _Verify:_ `tests/e2e/admin_e2e.py` (AC-GEN-152).
- **AC-GEN-153** — a non-admin's `tools/list` omits `set_user_roles` and a
  direct call is a tool error naming `admin`; an admin's list contains it and
  the call returns the new role summary.
  _Verify:_ `tests/e2e/admin_e2e.py` (AC-GEN-153).
- **AC-GEN-154** — a viewer's `PUT /api/admin/users/{id}/password` and CSRF'd
  form POST are both 403. After an admin resets that user's password, the
  user's cookie session answers 401 on the admin API and its bearer token
  answers 401 on `/mcp`; the new password logs in while the old fails. An
  admin's own reset keeps the acting session at 200 while the new password logs
  in; the same reset with the checkbox sends the admin to `/login`, kills its
  bearer token, and the new password logs in again. The checkbox renders on the
  actor's own row only. A mismatched confirmation, a short password and a
  missing CSRF token are 400. The API answers 200 with `id` and `email`, and a
  reset of another user revokes its sessions even with
  `revoke_sessions: false`; no response body carries the value.
  _Verify:_ `tests/e2e/admin_e2e.py` (AC-GEN-154).

## Test mapping

| Expected behavior | Test file | Test IDs |
|---|---|---|
| Role vocabulary: subset, duplicates, unknown | `app/admin_test.go` | AC-GEN-050 |
| Self-demotion refused, stored roles intact | `app/admin_test.go` | AC-GEN-051 |
| Service principal and non-admins are not admin | `app/admin_test.go` | AC-GEN-052 |
| Create rules: short password, duplicate email | `app/admin_test.go` | AC-GEN-053 |
| Password write: target signed out, own session kept or revoked | `app/admin_test.go` | AC-GEN-054 |
| Console redirect, 200 table, 403 for a viewer | `tests/e2e/admin_e2e.py` | AC-GEN-150 |
| CSRF form create, then promote and increment | `tests/e2e/admin_e2e.py` | AC-GEN-151 |
| Self-demotion 400, duplicate 409, two 403s | `tests/e2e/admin_e2e.py` | AC-GEN-152 |
| Tool hidden, denied, then allowed as admin | `tests/e2e/admin_e2e.py` | AC-GEN-153 |
| Set password: 403s, target signed out, own kept or revoked, 400s | `tests/e2e/admin_e2e.py`, `admin_password_checks.py` | AC-GEN-154 |

## Assumptions

- [ASSUMPTION] An admin-created account with a 12-character initial password
  is acceptable onboarding; there is no email invitation in this build.
  Nothing in PRD 08 fixes a minimum, so this is the repo's choice.
- [ASSUMPTION] The double-submit CSRF token already used by `/login` is
  sufficient for a same-origin console. No PRD topic specifies a form-token
  scheme; the cookie is HttpOnly, SameSite=Lax, and compared in constant time.
- [ASSUMPTION] Login throttling is PocketBase's own. The console adds no
  per-user rate limit, and the e2e driver logs in a handful of times.
- The actor-remains-admin argument covers this surface only. A superuser CLI
  or REST write can still leave zero admins, by design.

## Confidence

**High** for the Go/PocketBase mechanics: the unit tier exercises the real
collections, and the e2e driver walks every face against a running binary that
needs no Docker. **Medium** for the operational story — the console is one page
with no pagination, no search and no audit log, which is enough for a solo
deployment and not enough for a team. Expanding it is a later topic, not a gap
in this one.

## Source Attribution

- Doctrine — `docs/prd/08-identity-rbac.md`: one identity store, one
  `authorize()`, roles as a `users` multi-select, AC-GEN-137's role-write
  guard, and the static service credential's "never admin" rule.
- Code — `app/identity_guard.go` (rules and hooks), `app/authn.go`
  (`principal`, `resolve`, service role), `app/identity_store.go` (`users`
  collection, `createUser`, `userFromToken`).
- Build source — `docs/prd/01-build-philosophy.md` (P1–P3).

## CI/CD Gate

AC-GEN-050..054 run in the **unit** job: `tests/run.sh` invokes
`go test ./...`, which carries `app/admin_test.go`. AC-GEN-150..154 run in
the **e2e** tier through `tests/e2e/admin_e2e.py`; the driver builds and starts
the binary itself, so it runs in `bash tests/run.sh --with-e2e` on a host with
Go. The GitHub e2e job has Docker but no Go toolchain, so it runs the image
drivers only until the job provisions Go. Both jobs are gated by
`scripts/audit-chars.py`, `scripts/audit-size.py` and the `doctrine` and
`secret-scan` jobs. No PR merges with a red check.
