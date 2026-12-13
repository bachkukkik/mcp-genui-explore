# 12 — Identity Across Hosts

## What

Records how claude.ai, Open WebUI, Slack and our own web UI establish a
person's identity against one PocketBase user store, and what each surface
allows that person to do.

## Why

PRD 08 replaces one deployment-wide token with per-surface identity: each host
authenticates its own user, and every action passes one `authorize()` gate. Its
four host checks (AC-GEN-040..043) are manual, because no CI runner holds a
claude.ai session, an Open WebUI instance or a Slack workspace. This doc is
their evidence. A pre-deploy review also found a role self-escalation hole in
the first identity build, so the finding, its fix and the token rotation stay
beside the host results.

## How

### Deployment under test

| Item | Value |
|---|---|
| Commit | `fd14e71` on `main`; denial UX re-verified on `99f28c0`; role admin and the Open WebUI viewer path on `b7b8bd6`; admin password reset on `af01e64` |
| Dokploy | stack `genui`, `https://mcp-genui-kmchze-bbfda1.bachkukkik.com` |
| Fly (historical) | `https://mcp-genui-explorer.fly.dev`, `shared-cpu-1x` 256 MB, auto-stop, 1 GB volume, region `sin`; torn down 2026-12-12 |
| Identity store | PocketBase `users`, roles `viewer` / `operator` / `admin` |
| Idle shape | Fly idle RSS ~32 MB; self-host `$0` marginal |

### Discovery and transport

Both hosts read the same two metadata documents, and the 401 is the sign-in
trigger: the client reads `WWW-Authenticate`, fetches the protected-resource
metadata, registers a client (DCR) and opens `/oauth/authorize`.

| Request | Observed |
|---|---|
| `GET /.well-known/oauth-protected-resource` | 200; `resource` is the public `/mcp` URL |
| `GET /.well-known/oauth-authorization-server` | 200; authorize, token and registration endpoints |
| `POST /mcp`, no token | 401 with `WWW-Authenticate: Bearer resource_metadata=...` |
| `POST /mcp`, header bearer of the static token | 200; service role |
| `POST /mcp?key=<static token>` | 401, same as no token |
| anonymous `POST /api/collections/users/records` | 403; public signup disabled |

### Identity build security review

The first identity build shipped PocketBase's default `users` rules. Anonymous
signup accepted `roles: ["admin"]`, and a signed-in user could PATCH `roles` on
their own record, so any visitor could self-promote. The fix sets the `users`
`createRule` to nil, forbids `roles` in `updateRule`, and enforces both in
request hooks; `tests/e2e/rbac_checks.py` (AC-GEN-137) pins the regression.
The same two layers now cover `tenant` (`b7b8bd6`), because that field decides
which tenant's data a request reaches (PRD 02 AC-GEN-202).

The static `MCP_BEARER_TOKEN` had travelled in a `?key=` URL during the earlier
host run, so it was rotated on Dokploy, Fly and Open WebUI, and the old
claude.ai connector was deleted. A header-only token remains the service
principal described in PRD 08.

### claude.ai (AC-GEN-040)

1. Add a custom connector at Settings > Connectors, plain `/mcp` URL.
2. claude.ai detects "Sign-in method OAuth, OAuth client Automatic
   registration (DCR)".
3. The browser runs `/oauth/authorize` -> `/login` -> consent page "Authorize:
   Claude asks to use the GenUI card. Signed in as <admin>" -> Allow.
4. The connector shows Connected, Authorization "Sign-in required". Its name
   comes from the server info: "Bachkukkik MCP" on Dokploy,
   "Mcp-genui-explorer MCP" on Fly.

Admin chat: the card renders, `show_ops_card` is listed (admin only), and a
click moves the count 4 -> 5. Viewer chat on Fly, through a second connector
signed in as a viewer-role user: the card renders at Count 0, a click returns
`isError` "not authorized: counter.act needs role operator", and
`show_ops_card` is absent from `tools/list` and denied on a direct call.

### Open WebUI 0.14 (AC-GEN-041)

1. Settings > Integrations > Configure: switch the connection auth from Bearer
   to "OAuth 2.1" (DCR).
2. "Register Client" answers "Registration successful"; Save.
3. "Authorize OAuth" opens `/oauth/authorize`, consent "Open WebUI asks to use
   the GenUI card. Signed in as <admin>" -> Allow -> back to Open WebUI.

A chat with the tool renders the card inline. A click opens the Open WebUI
confirmation dialog, and Confirm moves the count 6 -> 7. Each Open WebUI user
authorizes their own account, because the grant is stored per account, and an
OAuth 2.1 tool cannot be a default tool.

The viewer path was then run on the same instance: the admin's grant was
removed with Open WebUI's "Disconnect OAuth", the tool re-authorized as
`viewer@genui.test` (consent "Open WebUI asks to use the GenUI card. Signed in
as viewer@genui.test"), and a chat card rendered at Count 7. Clicking "Increase
counter", after Open WebUI's confirmation, left Count 7 and showed
`not authorized: counter.act needs role operator` in red. The grant was then
switched back to the admin account.

### Slack (AC-GEN-042)

`/genui` from an unlinked Slack user returns an ephemeral "Only visible to
you" message: "Link your account first (10 minutes, single use)" with a
`/link` URL carrying a one-time nonce. Opening that URL with a web session
shows "Bind Slack identity <team>:<user> to <email>? Link account" ->
"Linked". Replaying the same link answers HTTP 410.

The linked admin runs `/genui`: the card shows Count 5 from the same PocketBase
state, and a click updates the message in place to 6.

### Own web (AC-GEN-043)

`/login` accepts a PocketBase password and sets an HttpOnly, `SameSite=Lax`
cookie, `Secure` on https. Every OAuth flow above uses this page as its
sign-in step, so one session serves the web UI and the consent screen.

### Fly and Dokploy operations

The Fly image is `scratch`, so it has no shell, and `fly ssh` failed to
authenticate from this environment. `flyctl machine exec <id> "/genui superuser
upsert EMAIL PASS --dir=/pb_data"` worked to create a superuser. PocketBase
truncates the `pbinstall` URL in its logs, so that URL is unusable. This Fly
path is historical: the app was torn down 2026-12-12, so no machine remains to
exec into. Dokploy offers no exec path at all, which is why role
administration is in-app (PRD 11).

### Admin password reset (af01e64)

The bootstrap admin password sat in an agent scratch directory that gets
pruned, so it was lost, and the production host has no way to mint a new one:
Dokploy runs the `scratch` image with no shell, and the Fly `machine exec`
path is gone with the app. Recovery therefore lives in the console, which
already holds the `adminOnly` gate that role administration uses.

| Face | Call |
|---|---|
| Console | per-row form, `POST /admin/users/{id}/password`, CSRF token |
| API | `PUT /api/admin/users/{id}/password`, `{password, revoke_sessions?}` |

One rule governs sessions: resetting another user's password always signs
that user out everywhere. PocketBase rotates the target's auth token key on
every password change, and the rotation invalidates each PocketBase token the
user holds, both the browser cookie session and bearer calls to `/mcp`. An
admin who sets their own password keeps the running session, unless they tick
*Sign out all my sessions (including this one)* on their own row. Only that row
carries the box; every other row reads *Signs this user out everywhere.*

OAuth access and refresh tokens in `oauth_tokens` and Slack identity links are
independent of the token key, so a reset leaves them alive and a chat connector
keeps working after the password changes. Neither face echoes, logs or returns
the value; both answer with `id` and `email` only. The unit case is AC-GEN-054
and the e2e case AC-GEN-154.

### The `/_` dashboard and env authority

The bootstrap pair is authoritative on every boot. `reconcileBootstrapAdmin`
(`app/identity_store.go`) re-applies the env password to the bootstrap `users`
record when the stored one no longer validates, re-asserts `verified`, and
appends the `admin` role while any other role survives; it then upserts a
`_superusers` record from the same pair. PocketBase's own dashboard at `/_`
therefore accepts the deployment's admin credentials, where the live host had
answered 400 to `POST /api/collections/_superusers/auth-with-password` because
nothing created that record.

The console reset above is still the path for every account, and for the
bootstrap account it holds only until the next restart: the env pair wins, so a
password set through `/admin` or `PUT /api/admin/users/{id}/password` is
reverted on the next boot, and the durable change is a deployment secret plus a
restart. A boot that does take over the password rotates that record's token
key, so the account's live sessions end with it.

Reaching `/_` puts a full database admin UI on the public origin, behind that
one password. It is enabled deliberately because the operator asked for it; the
cost and the mitigations are recorded in `docs/17-auth-and-api-surfaces.md`.

## Verification

```bash
export GENUI_URL=https://mcp-genui-kmchze-bbfda1.bachkukkik.com
export MCP_BEARER_TOKEN=...   # deployment env value, never tracked

curl -fsS "$GENUI_URL/.well-known/oauth-protected-resource" \
  | python3 -m json.tool
curl -fsS "$GENUI_URL/.well-known/oauth-authorization-server" \
  | python3 -m json.tool

# No token: 401 and a WWW-Authenticate challenge naming resource_metadata.
curl -s -D - -o /dev/null -X POST "$GENUI_URL/mcp" \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'

# Header bearer: 200. Query token: 401. Anonymous signup: 403.
curl -s -o /dev/null -w '%{http_code}\n' -X POST "$GENUI_URL/mcp" \
  -H "Authorization: Bearer $MCP_BEARER_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
curl -s -o /dev/null -w '%{http_code}\n' -X POST \
  "$GENUI_URL/mcp?key=$MCP_BEARER_TOKEN"
curl -s -o /dev/null -w '%{http_code}\n' -X POST \
  "$GENUI_URL/api/collections/users/records" \
  -H 'Content-Type: application/json' \
  -d '{"email":"probe@example.com","password":"..."}'
```

Manual host checks:

- claude.ai: add the connector on `$GENUI_URL/mcp`, complete consent, confirm
  Connected, render the card, click it once; repeat with a viewer connector.
- Open WebUI: set the tool server to OAuth 2.1, register, authorize, then
  render and click the card.
- Slack: run `/genui` while unlinked, open the link, confirm the binding, then
  run `/genui` and click.
- Web: open `/login`, sign in, and load `/`.
- Admin: sign in at `/admin`, create a user with a role; in remote data mode
  also set that user's tenant from the select (PRD 11, PRD 02).

Admin password recovery, on the live host:

```bash
# Each password is a mode-0600 file in the gitignored .credentials/ directory.
# No command prints it; no value belongs in this repo.
ADMIN=.credentials/mcp-genui-explore-admin
VIEWER=.credentials/mcp-genui-explore-viewer
ADMIN_EMAIL=${GENUI_ADMIN_EMAIL:?set the admin account address}

login() {  # $1 identity, $2 file holding that account's password
  curl -fsS -X POST \
    "$GENUI_URL/api/collections/users/auth-with-password" \
    -H 'Content-Type: application/json' \
    -d "{\"identity\":\"$1\",\"password\":\"$(cat "$2")\"}" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])'
}

ADMIN_TKN=$(login "$ADMIN_EMAIL" "$ADMIN")
VIEWER_TKN=$(login viewer@genui.test "$VIEWER")

curl -s -o /dev/null -w '%{http_code}\n' \
  -H "Authorization: Bearer $ADMIN_TKN" "$GENUI_URL/api/admin/users"
curl -s -o /dev/null -w '%{http_code}\n' \
  -H "Authorization: Bearer $VIEWER_TKN" "$GENUI_URL/api/admin/users"
```

Expect `200` for the admin and `403` for the viewer, with no password in
either response. In the browser: `/admin` lists the users, the admin's own row
carries the sign-out box, every other row carries the hint, and a form submit
returns to `/admin` with the value absent from the page.

## What Works

- Both hosts served the protected-resource and authorization-server metadata
  with the correct public URLs (the Fly app is torn down, 2026-12-12).
- `/mcp` answers 401 with `resource_metadata` for a missing or bad token, 200
  for the header bearer, and 401 for a `?key=` token.
- Anonymous signup is closed: `POST /api/collections/users/records` answers
  403, and a user cannot change their own `roles`.
- claude.ai completes DCR sign-in, renders the card, and moves the count 4 -> 5
  as admin; a viewer gets a tool error and no `show_ops_card`.
- A denied click reports itself on the card: a viewer click leaves
  `Count: 0`, and the status line shows
  `not authorized: counter.act needs role operator` in red (fixed in
  `99f28c0`, verified 2026-12-10 on the Fly host). The card had not declared
  the `tools` app capability, so the client sent no `tools/call`; the fix
  declares it and writes the `isError` text through `textContent`.
- Open WebUI completes the OAuth 2.1 sign-in, renders the card inline, and
  applies a confirmed click 6 -> 7.
- Open WebUI's viewer path is verified (AC-GEN-041, second user): re-authorized
  as `viewer@genui.test` after "Disconnect OAuth", the card rendered at Count 7,
  and a confirmed click left it at 7 with
  `not authorized: counter.act needs role operator` in red.
- In-app role administration needs no shell (PRD 11, `b7b8bd6`): on Dokploy the
  bootstrap admin signed in at `/admin` and created `viewer@genui.test` with the
  viewer role through the form. The console, `/api/admin/users`, the admin-only
  `set_user_roles` MCP tool and the self-demotion guard are one write path.
- Slack sends an unlinked user a single-use link, binds the identity on
  confirmation, answers 410 on replay, and updates the message in place 5 -> 6.
- The web login is the sign-in step for every OAuth consent screen and serves
  `/` from the same session.
- One PocketBase counter row backs every surface of a deployment; a Slack click
  shows up on the next claude.ai render.
- On the 2026-12-12 `af01e64` deploy, `/admin` listed two users, the admin's
  own row carried the sign-out box and the other row carried the hint *Signs
  this user out everywhere.*
- The admin set the viewer's password through that row form: the page returned
  to `/admin`, the typed value appeared nowhere on it, and the admin session
  still answered `GET /api/admin/users` 200.
- The viewer signed in with the new password (200 through
  `auth-with-password`), saw only `genui_action`, `show_genui_card` and
  `show_mindlink_card`, got its own instance at Count 0, was refused
  `not authorized: counter.act needs role operator` on `genui_action`, and
  `GET /api/admin/users` answered 403.
- The admin set its own password with the box unticked: the same browser
  session kept answering 200, a fresh sign-in with the new password answered
  200, `tools/list` still carried `set_user_roles` and `show_ops_card`, and
  `genui_action` moved a card 0 -> 1.
- Both new passwords live as mode-0600 files in the gitignored `.credentials/`
  directory (`mcp-genui-explore-admin`, `mcp-genui-explore-viewer`), and no run
  prints them.
- The admin's claude.ai connector and Open WebUI 0.14 grant survived the
  password change: each rendered a new card and one click incremented it,
  because OAuth tokens are not PocketBase session tokens.

## What Fails

- **Role self-escalation in the first identity build (historical)** — default
  `users` rules allowed public signup with `roles: ["admin"]` and a self-PATCH
  of `roles`.
- **Fly shell access was unavailable (historical)** — the `scratch` image has
  no shell and `fly ssh` failed to authenticate from this environment; only
  `machine exec` reached the binary, and the app is torn down (2026-12-12).
- **Open WebUI per-user authorization** — the grant is stored per account and
  an OAuth 2.1 tool cannot be a default tool, so every user repeats the flow.
- **Remote data mode is verified locally only** — AC-GEN-201 and AC-GEN-202 are
  green against two stock PocketBase tenants this build started, but no real
  PocketHost instance has run the client, so that tier's cold start, request
  limits and pricing behaviour are unmeasured.
- **Sign-out box and password API unexercised on the live host** — the
  checkbox and `PUT /api/admin/users/{id}/password` have AC-GEN-054 and
  AC-GEN-154 behind them, but the 2026-12-12 run ticked no box and called no
  API path.

## Resolution

- The `users` collection gets `createRule` nil and an `updateRule` that forbids
  `roles`, plus request hooks; AC-GEN-137 keeps it closed, and the exposed
  `?key=` token was rotated on all three services.
- Fly used `flyctl machine exec <id> "/genui superuser upsert ..."` for
  one-off admin work, because the image stays `scratch` for size; historical,
  since the app is torn down (2026-12-12).
- Each Open WebUI user authorizes once; the PRD records that the tool cannot be
  a default, so no configuration workaround is attempted.
- Remote data mode is implemented (PRD 02): `GENUI_TENANTS` names each tenant,
  the tenant comes only from the authenticated user's `users.tenant` record,
  and AC-GEN-201/202 verify two stock PocketBase tenants locally. Running it
  against a real PocketHost instance is the remaining step.
- The next live run closes the last gap: tick the box on the admin's own row
  and reload to confirm the session ends, or send the `PUT` with
  `revoke_sessions: true` and confirm the old token no longer reads
  `/api/admin/users`. Both paths already run in the automated tiers.

## Verdict

**Partial.** All four surfaces authenticate their own user and enforce the role
gate on the wire, in-app role administration covers the Dokploy stack with no
shell, so AC-GEN-041 has its second user, and the same console recovers a lost
admin password on that shell-less host. Two items stay open: remote data
tenancy is implemented and verified locally against stock PocketBase
tenants but not yet against a real PocketHost instance, and Open WebUI's
per-user authorization is a host property — each account authorizes once and an
OAuth 2.1 tool cannot be a default tool.
