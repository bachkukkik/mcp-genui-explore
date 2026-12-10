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
| Commit | `fd14e71` on `main`; denial UX re-verified on `99f28c0` |
| Dokploy | stack `genui`, `https://mcp-genui-kmchze-bbfda1.bachkukkik.com` |
| Fly | `https://mcp-genui-explorer.fly.dev`, `shared-cpu-1x` 256 MB, auto-stop, 1 GB volume, region `sin` |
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
upsert EMAIL PASS --dir=/pb_data"` works to create a superuser. PocketBase
truncates the `pbinstall` URL in its logs, so that URL is unusable. Dokploy
offers no exec path at all.

## Verification

```bash
export GENUI_URL=https://mcp-genui-explorer.fly.dev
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

## What Works

- Both hosts serve the protected-resource and authorization-server metadata
  with the correct public URLs.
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
- Slack sends an unlinked user a single-use link, binds the identity on
  confirmation, answers 410 on replay, and updates the message in place 5 -> 6.
- The web login is the sign-in step for every OAuth consent screen and serves
  `/` from the same session.
- One PocketBase counter row backs every surface of a deployment; a Slack click
  shows up on the next claude.ai render.

## What Fails

- **Role self-escalation in the first identity build (historical)** — default
  `users` rules allowed public signup with `roles: ["admin"]` and a self-PATCH
  of `roles`.
- **No in-app role administration** — the app has no admin UI or API to assign
  `viewer` / `operator` / `admin`; a superuser must do it over REST or at
  bootstrap.
- **Dokploy has no exec path** — no shell or `machine exec` equivalent, so a
  superuser and roles exist only through bootstrap env or an external PocketBase
  client.
- **Fly shell access is unavailable** — the `scratch` image has no shell and
  `fly ssh` failed to authenticate from this environment; only `machine exec`
  reaches the binary.
- **Open WebUI per-user authorization** — the grant is stored per account and
  an OAuth 2.1 tool cannot be a default tool, so every user repeats the flow.
- **Open WebUI viewer path untested** — only the admin user completed the
  Open WebUI flow, so AC-GEN-041's second user has no record here.
- **Remote data mode is not built** — AC-GEN-201 and the PocketHost tenant do
  not exist, so roles and data stay per deployment and no tenant boundary is
  enforced.

## Resolution

- The `users` collection gets `createRule` nil and an `updateRule` that forbids
  `roles`, plus request hooks; AC-GEN-137 keeps it closed, and the exposed
  `?key=` token was rotated on all three services.
- Role assignment stays a superuser action for now; an in-app admin API is the
  next build step and belongs in PRD 08.
- Dokploy keeps bootstrap env, or a superuser created outside the stack, as its
  role path until that admin API exists; the runbook records the REST call for a
  superuser session.
- Fly uses `flyctl machine exec <id> "/genui superuser upsert ..."` for
  one-off admin work, because the image stays `scratch` for size.
- Each Open WebUI user authorizes once; the PRD records that the tool cannot be
  a default, so no configuration workaround is attempted.
- A second Open WebUI account repeats the authorize flow and renders the card;
  until that run is recorded, AC-GEN-041 keeps its partial result.
- Remote data mode waits for AC-GEN-201 and AC-GEN-202 (PRD 02); the tenant
  boundary lands with that path, not before.

## Verdict

**Partial.** All four surfaces authenticate their own user and enforce the role
gate on the wire, but role administration is out-of-band on both hosts, remote
data tenancy is open, and AC-GEN-041 covers one user rather than the two the AC
asks for.
