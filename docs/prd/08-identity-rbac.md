# PRD 08 — Identity & RBAC

> Funnel stage 4 (intent). Grounded in the stage-2 source
> `kb/raw/articles/2026-12-10-mcp-identity-evidence.md`, which carries one URL
> per claim. No layer-2 `kb/` page exists yet — the `llm-wiki` pass over
> `./kb/` is pending — so facts cite the raw file inline, and anything it does
> not state is `[ASSUMPTION]`-marked (funnel rule 2). ACs follow the AGENTS.md
> §5 numbering; the automated ones are measured by the Go unit tests and the
> identity e2e driver.

## Context

Four surfaces reach one server: our own web UI, claude.ai, Open WebUI and
Slack. Each already knows who the person is, in its own way — a PocketBase
session, an OAuth access token, a Slack user id. The server's job is to
*verify* that claim and then *decide what the person may do*. It is not to
invent an identity, and not to hand every caller the same credential.

The current build has three holes.

1. `MCP_BEARER_TOKEN` authenticates a *deployment*, not a person. Every caller
   is the same principal, so no per-user decision is possible. Claude's own
   connector docs say a static credential must not be used to identify the
   user.
2. The `?key=` fallback puts a credential in the query string. The MCP
   authorization spec prohibits access tokens in the query string and Claude's
   docs restate it. AC-GEN-013 in PRD 02 currently promises that fallback.
3. There is no authorization step at all: an authenticated caller can invoke
   any tool, and any app the server exposes.

Constraints are the standing ones: solo operator (P1), one binary and one data
file (P2), PocketBase owns auth and data (P3). Any identity design that adds a
second auth service, a session store or an external IdP violates one of the
three and is out.

## Decision

**Identity is established by the surface the user is already in. Our server
never trusts an unauthenticated identity claim, and every action passes one
authorization check.**

Four choices follow from it.

- **One identity store.** PocketBase's `users` collection is the only place a
  person exists and the only place a role is stored (P3). No parallel user
  table, no role in a token claim, no per-surface user record.
- **Our binary is the OAuth 2.1 authorization server for MCP hosts.** claude.ai
  and Open WebUI connect to `/mcp` as OAuth clients. The endpoints that make
  that work are served by the same Go process, on top of PocketBase users, so
  no second service is introduced.
- **Slack identity is a bound mapping, not a credential we mint.** Slack proves
  the request is Slack's; the `team_id` + `user_id` pair is then resolved to a
  PocketBase user through a one-time link the person completes behind our own
  login.
- **One decision function.** `authorize(user, app, action)` answers allow or
  deny. MCP tools, Slack handlers and the web API all call it; none of them
  re-implements a role check.

### Supersedes

This topic supersedes the `?key=` sentence in PRD 02 AC-GEN-013. A query-string
token is rejected from now on, so AC-GEN-013 and its e2e assertion need a
matching edit. Until that edit lands, the two documents disagree; the
disagreement belongs in a `docs/gaps/` file or an issue, not in code.

## Design

### Identity per surface

| Surface | Who authenticates | Artifact that reaches us | How we verify it |
|---|---|---|---|
| Own web (S5) | PocketBase auth | PocketBase session | PocketBase request middleware |
| claude.ai (S1/S2) | our authorization server | opaque bearer access token | issued by us, audience checked |
| Open WebUI (S3) | our authorization server | opaque bearer access token | same path as claude.ai |
| Slack (S4) | Slack, then our link | `team_id` + `user_id` | HMAC, then `identities` lookup |
| Script / CI | deployment operator | `MCP_BEARER_TOKEN` header | constant-time compare, service role |

Own web logs in with a PocketBase password now. Google sign-in is expected to
come from PocketBase's built-in OAuth2 providers rather than a second flow
[ASSUMPTION: PocketBase's provider list covers Google; not stated in the raw
source].

### Authorization server endpoints

All of these are served by the Go binary, on the public origin of `/mcp`.

| Method and path | Spec | Behaviour |
|---|---|---|
| `GET /.well-known/oauth-protected-resource` | RFC 9728 | `resource` is the public `/mcp` URL; `authorization_servers` lists our issuer |
| `GET /.well-known/oauth-authorization-server` | RFC 8414 | advertise authorize, token and registration endpoints; `S256` only; no `client_credentials` |
| `POST /oauth/register` | RFC 7591 | dynamic client registration; public clients, `token_endpoint_auth_method: none`; returns `client_id` |
| `GET /oauth/authorize` | OAuth 2.1 | PocketBase login, then consent; exact `redirect_uri` match; PKCE `S256` required; issues a single-use code |
| `POST /oauth/token` | OAuth 2.1 | `authorization_code` and `refresh_token` grants; verifies the PKCE verifier; returns an opaque access token |
| `POST /mcp` | MCP 2025-06-18 | 401 plus `WWW-Authenticate: Bearer resource_metadata="..."` when the token is missing, invalid or for another audience |

Token rules: access tokens are random opaque strings, never JWTs, so
revocation is a row delete. Only a SHA-256 of the token is stored. Access
tokens live one hour and refresh tokens thirty days [ASSUMPTION: lifetimes are
our choice; no host page fixes them]. Codes live sixty seconds and are single
use. A 200 response never carries `WWW-Authenticate` — claude.ai ignores it
there, so the header carries meaning only on a 401.

`client_credentials` is not offered: claude.ai does not support it, and a
machine token is what `MCP_BEARER_TOKEN` is for.

Register `https://claude.ai/api/mcp/auth_callback` for claude.ai and a loopback
`http://localhost:<port>/callback` for Claude Code. The callback is a client
property, so it is recorded at registration and compared exactly at
`/oauth/authorize`.

### Data model

| Collection | Fields | Purpose |
|---|---|---|
| `users` (auth) | `email`, password, `roles` multi-select | the only identity and role store |
| `apps` | `slug`, `title`, `required_role_view`, `required_role_act`, `admin_only` | the gated app catalogue |
| `oauth_clients` | `client_id`, `client_name`, `redirect_uris`, `created` | DCR registrations |
| `oauth_tokens` | `user`, `client`, `audience`, `expires_at`, `token_sha256`, `refresh_sha256` | issued tokens, hashed at rest |
| `identities` | `provider`, `subject`, `user` | `slack:<team>:<user>` resolved to a user |
| `link_nonces` | `provider`, `subject`, `nonce_sha256`, `expires_at`, `used_at` | one-time Slack binding |

Roles are `viewer`, `operator`, `admin`, a multi-select on the user record so
one person can hold more than one [ASSUMPTION: PocketBase's multi-select field
carries this; the field type is a PocketBase detail, not a host contract].

No collection stores a usable token. A copy of `pb_data` yields hashes only.

### Authorization

`authorize(user, app, action) -> allow | deny`, with `action` in `view` or
`act`. The rule set is deliberately small:

- `view` needs the app's `required_role_view`; `act` needs
  `required_role_act`. A missing requirement means the app is not exposed for
  that action at all.
- `admin` satisfies every requirement; `operator` satisfies `viewer`.
- Unknown app, unknown action, or no role on the user denies. Fail closed, not
  open.

Three callers, three renderings of a deny:

| Caller | Deny appears as |
|---|---|
| MCP tool | a tool error naming the app and the action, no A2UI generated |
| Slack handler | an ephemeral "not authorized" message to the invoker only |
| Web API | HTTP 403 with a JSON body naming the app and the action |

The gated example is the counter app: `view` requires `viewer`, `increment`
requires `operator`. One admin-only app — `ops` — exists so that hiding is
demonstrable: a non-admin's app list omits it, and a direct call to it denies
rather than 404s, which distinguishes "not for you" from "not found" in logs.

### Static service credential

`MCP_BEARER_TOKEN` stays, header-only. It maps to an explicit service
principal whose role is set in configuration, default `viewer`, never `admin`.
The `?key=` query fallback is removed: a token in the query string gets the
same 401 as no token at all, with `resource_metadata` present so a real client
can still start sign-in.

The two documented reasons are worth keeping next to the code: Claude's docs
forbid reading tokens from query parameters, and the spec forbids access
tokens in the query string. A credential in a URL also lands in access logs and
`Referer` headers, which is the operational half of the same argument.

### Slack binding

1. A signed slash command or interaction arrives with `team_id` and `user_id`.
   The signature is verified first, as it already is (AC-GEN-017).
2. We look up `identities` for `subject = "<team_id>:<user_id>"`.
3. No row: mint a nonce, store its hash with ten-minute expiry, and answer with
   an ephemeral message carrying `<public-origin>/link?nonce=...`. The channel
   sees nothing.
4. The person opens the link, logs in through PocketBase, and confirms. The
   nonce is marked used and an `identities` row is written.
5. Later interactions resolve to the user, and `authorize` runs as that user.

A reused or expired nonce answers 410 and binds nothing. An unlinked user who
tries a gated action gets the link message, not a silent failure and not a
generic deny — the difference matters when someone is setting the workspace up.

[ASSUMPTION: ten minutes and single use are our choice. Slack's binding page
prescribes the nonce-and-ephemeral shape but not its lifetime.]

### Multi-tenant

Roles are per deployment today: one `users` collection, one role per person,
one app catalogue. Per-tenant scoping arrives with remote data mode, where each
tenant gets its own PocketBase tenant and therefore its own users and roles
(PRD 02, AC-GEN-201) [ASSUMPTION: the tenant boundary carries the role
boundary; not tested until that data mode exists].

## Success criteria

IDs follow AGENTS.md §5: `0NN` unit, `1NN` e2e, `2NN` integration. The manual
host checks reuse the `04N` slot the way PRD 02 used `AC-GEN-015/016` for host
renders — their evidence is a verdict doc, not a CI job. Every test named
below exists and runs in the unit or e2e tier; the manual ones land as a
verdict doc.

### Unit — authorization surface

- **AC-GEN-030** — `POST /oauth/register` accepts a public client with a
  redirect URI and returns a `client_id` with no client secret.
  _Verify:_ `app/oauth_test.go` (AC-GEN-030).

- **AC-GEN-031** — `/oauth/authorize` rejects a request with no
  `code_challenge`, and one with `code_challenge_method=plain`; `S256` is
  accepted. PKCE is required, not optional.
  _Verify:_ `app/oauth_test.go` (AC-GEN-031).

- **AC-GEN-032** — `/oauth/authorize` rejects a `redirect_uri` that does not
  exactly match a registered URI, and does not redirect anywhere on rejection.
  _Verify:_ `app/oauth_test.go` (AC-GEN-032).

- **AC-GEN-033** — `/oauth/token` rejects an authorization code presented with
  the wrong PKCE verifier, and a code replayed after use.
  _Verify:_ `app/oauth_test.go` (AC-GEN-033).

- **AC-GEN-034** — A token whose `audience` is not the public `/mcp` resource
  is rejected at `/mcp`, even when it is otherwise valid and unexpired.
  _Verify:_ `app/oauth_test.go` (AC-GEN-034).

- **AC-GEN-035** — A 401 from `/mcp` carries `WWW-Authenticate: Bearer
  resource_metadata="<public>/.well-known/oauth-protected-resource"`; a 200
  never carries the header.
  _Verify:_ `app/oauth_test.go` (AC-GEN-035).

- **AC-GEN-036** — `authorize` denies a `viewer` on `act`, allows an
  `operator`, lets `admin` do both, and denies an unknown app, an unknown
  action and a user with no role.
  _Verify:_ `app/identity_test.go` (AC-GEN-036).

- **AC-GEN-037** — A link nonce binds once: the second use, and a use past its
  expiry, both fail and leave `identities` unchanged.
  _Verify:_ `app/identity_test.go` (AC-GEN-037).

- **AC-GEN-038** — An unlinked `team_id` + `user_id` produces the link message
  path; a linked pair resolves to the stored user; a pair from another team
  does not resolve to the same user.
  _Verify:_ `app/identity_test.go` (AC-GEN-038).

- **AC-GEN-039** — The token store never holds a usable token: the minted value
  has no match in `oauth_tokens`, and its SHA-256 does.
  _Verify:_ `app/identity_test.go` (AC-GEN-039).

### E2E — the wire

- **AC-GEN-130** — Discover, register, authorize, exchange, call: metadata →
  DCR → PocketBase login plus consent → `/oauth/token` → `tools/call` on `/mcp`
  succeeds against a running container.
  _Verify:_ `tests/e2e/identity_e2e.py` (AC-GEN-130).

- **AC-GEN-131** — A token minted for another audience, and an expired token,
  both get 401 with `resource_metadata` at `/mcp`.
  _Verify:_ `tests/e2e/identity_e2e.py` (AC-GEN-131).

- **AC-GEN-132** — A `?key=` query token and an unknown bearer token both get
  401; the static header token still works, and maps to the service role.
  _Verify:_ `tests/e2e/identity_e2e.py` (AC-GEN-132).

- **AC-GEN-133** — With a `viewer` token, `counter.view` succeeds and
  `counter.increment` returns a tool error; no A2UI payload is produced for
  the denied call.
  _Verify:_ `tests/e2e/identity_e2e.py` (AC-GEN-133).

- **AC-GEN-134** — With an `operator` token, `counter.increment` succeeds and
  the stored count moves.
  _Verify:_ `tests/e2e/identity_e2e.py` (AC-GEN-134).

- **AC-GEN-135** — A signed Slack request from an unlinked user returns an
  ephemeral link message; after binding, a `viewer` is denied `increment` and
  an `operator` is allowed, both as ephemerals or Block Kit replies.
  _Verify:_ `tests/e2e/identity_e2e.py` (AC-GEN-135).

- **AC-GEN-136** — The web API answers 401 without a session, 403 for a
  `viewer` on `act`, and 200 for an `operator`; the `ops` app is absent from a
  non-admin list and denies a direct call.
  _Verify:_ `tests/e2e/identity_e2e.py` (AC-GEN-136).

- **AC-GEN-137** — `roles` is writable only by a superuser: anonymous signup
  with `roles` is rejected, a self-PATCH of `roles` fails and leaves the stored
  roles unchanged, and a superuser PATCH succeeds.
  _Verify:_ `tests/e2e/rbac_checks.py` (AC-GEN-137), run by the identity driver.

### Manual host checks

- **AC-GEN-040** — claude.ai connects as a custom connector over DCR, shows
  the counter app, increments as `operator` and is refused as `viewer`.
  _Verify:_ manual, recorded in `docs/12-identity-hosts.md`.

- **AC-GEN-041** — Open WebUI connects with OAuth 2.1 and a per-user token,
  and the same deny/allow pair is observed for two different users.
  _Verify:_ manual, recorded in `docs/12-identity-hosts.md`.

- **AC-GEN-042** — In a real workspace, an unlinked user receives the link
  message, completes `/link`, and then gets the gated deny/allow pair.
  _Verify:_ manual, recorded in `docs/12-identity-hosts.md`.

- **AC-GEN-043** — Our own web UI logs in through PocketBase and shows the
  gated deny/allow pair for a `viewer` and an `operator`.
  _Verify:_ manual, recorded in `docs/12-identity-hosts.md`.

## Test mapping

| Expected behavior | Test file | Test IDs |
|---|---|---|
| DCR returns a public `client_id` | `app/oauth_test.go` | AC-GEN-030 |
| PKCE required, `plain` rejected | `app/oauth_test.go` | AC-GEN-031 |
| `redirect_uri` must match exactly | `app/oauth_test.go` | AC-GEN-032 |
| Code bound to verifier, single use | `app/oauth_test.go` | AC-GEN-033 |
| Audience must be the `/mcp` resource | `app/oauth_test.go` | AC-GEN-034 |
| 401 carries `resource_metadata`, 200 does not | `app/oauth_test.go` | AC-GEN-035 |
| `authorize` all cases, fail closed | `app/identity_test.go` | AC-GEN-036 |
| Link nonce single use and expiry | `app/identity_test.go` | AC-GEN-037 |
| Slack pair resolves, or gets the link path | `app/identity_test.go` | AC-GEN-038 |
| Token store holds hashes only | `app/identity_test.go` | AC-GEN-039 |
| Full OAuth dance to a `tools/call` | `tests/e2e/identity_e2e.py` | AC-GEN-130 |
| Wrong audience and expired token get 401 | `tests/e2e/identity_e2e.py` | AC-GEN-131 |
| `?key=` and unknown token rejected | `tests/e2e/identity_e2e.py` | AC-GEN-132 |
| `viewer` denied `increment` over MCP | `tests/e2e/identity_e2e.py` | AC-GEN-133 |
| `operator` allowed `increment` over MCP | `tests/e2e/identity_e2e.py` | AC-GEN-134 |
| Slack link, then deny and allow | `tests/e2e/identity_e2e.py` | AC-GEN-135 |
| Web 401 / 403 / 200 and the hidden app | `tests/e2e/identity_e2e.py` | AC-GEN-136 |
| `roles` writable only by a superuser | `tests/e2e/rbac_checks.py` | AC-GEN-137 |
| claude.ai connect and gated pair | manual, `docs/12-identity-hosts.md` | AC-GEN-040 |
| Open WebUI per-user connect and gated pair | manual, `docs/12-identity-hosts.md` | AC-GEN-041 |
| Slack link and gated pair in a workspace | manual, `docs/12-identity-hosts.md` | AC-GEN-042 |
| Own web login and gated pair | manual, `docs/12-identity-hosts.md` | AC-GEN-043 |

## Assumptions

- [ASSUMPTION] PocketBase's built-in OAuth2 providers cover Google sign-in for
  our own web surface, so no second identity flow is needed. The raw source
  says nothing about PocketBase providers.
- [ASSUMPTION] `roles` as a multi-select on `users` is enough to express
  viewer / operator / admin. The raw source fixes no role model; RBAC here is
  this repo's design.
- [ASSUMPTION] Access and refresh lifetimes of one hour and thirty days are
  acceptable to claude.ai and Open WebUI. No host page states a limit; only
  the manual checks settle it.
- [ASSUMPTION] Open WebUI's client sends the RFC 8707 `resource` parameter.
  The spec requires clients to; its page does not say so. If it omits it, the
  audience check in AC-GEN-034 rejects the call and AC-GEN-041 fails.
- [ASSUMPTION] A ten-minute, single-use nonce is the right Slack binding
  shape. The host page prescribes the mechanism, not its lifetime.
- [ASSUMPTION] One deployment is one tenant, so roles need no scoping key yet.
  AC-GEN-201's remote data mode is where that changes.

## Confidence

**Medium** — the host contracts (401-first sign-in, DCR, audience validation,
Slack's binding shape, Open WebUI's per-user OAuth) are quoted from the raw
source with a URL per row. The endpoint layout, token lifetimes, role model and
link flow are this repo's synthesis on top of those contracts. The
PocketBase-specific mechanisms are pinned by the Go unit tests and the e2e
driver; the host behaviours still rest on the manual checks.

## Source Attribution

- Raw source — `kb/raw/articles/2026-12-10-mcp-identity-evidence.md`
  (`source_url: https://claude.com/docs/connectors/building/authentication`,
  ingested 2026-12-10): claude.ai connector auth modes, 401-first sign-in,
  redirect URIs, the query-string prohibition, static credentials as non-user
  identity, the MCP 2025-06-18 authorization requirements, Open WebUI's OAuth
  2.1 option, and Slack's id carrying plus binding flow.
- Principle source — `docs/prd/01-build-philosophy.md` (P1, P2, P3: one
  binary, PocketBase owns auth, near-zero idle cost).
- Build source — `docs/prd/02-build-spec.md` (surfaces S1–S5, `/mcp`, the
  Slack adapter, AC-GEN-013 and AC-GEN-201).
- Layer-2 page — none yet; the `llm-wiki` pass over `./kb/` is pending.

## CI/CD Gate

AC-GEN-030..039 run in the **unit** job: `tests/run.sh` invokes
`go test ./...`, which carries `app/oauth_test.go` and `app/identity_test.go`.
AC-GEN-130..137 run in the **e2e** job through
`tests/e2e/identity_e2e.py` (`.github/workflows/ci.yml`). The four manual ACs
are evidence, not gates: they land as `docs/12-identity-hosts.md` plus a
`docs/README.md` row before the surface is called working. This file also
stays gated by `scripts/audit-chars.py`, `scripts/audit-size.py` and the
`doctrine` and `secret-scan` jobs. No PR merges with a red check.
