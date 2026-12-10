# 11 — GenUI Host Delivery

## What

One MCP server delivers the same A2UI card to Open WebUI 0.14.0, claude.ai
(web, Pro) and a Slack workspace on 2026-12-10. Every host renders or
translates the card, and every button round-trip runs by hand against one
shared PocketBase counter.

## Why

PRD 02 defines three surfaces whose evidence is manual by nature: AC-GEN-015
(claude.ai), AC-GEN-016 (Open WebUI) and the render half of AC-GEN-017
(Slack). No CI runner holds a claude.ai session or a Slack workspace, so a
live run is the only record that counts. The run also exposes three
host-specific defects that no local test can reach.

## How

### Deployment

| Item | Value |
|---|---|
| Platform | Dokploy compose, project `mcp-genui-explorer`, stack `genui` |
| Source | GitHub `bachkukkik/mcp-genui-explorer`, branch `main`, auto-deploy |
| Public host | `https://mcp-genui-kmchze-bbfda1.bachkukkik.com` |
| Edge | Cloudflare in front of the Dokploy host |
| Environment | `MCP_BEARER_TOKEN`, `SLACK_SIGNING_SECRET` (values in Dokploy only) |
| Image | 39.4 MB, `scratch` base |
| Idle RSS | 32.9-41.2 MB |

One Go binary (PocketBase plus the app) serves `/health`, `/`, `/mcp`,
`/api/genui/card`, `/api/genui/action`, `/slack/commands` and
`/slack/interactions`.

### Shared state

The three hosts and the web UI served at `/` read and write one PocketBase
record in `genui_state`. The counts below therefore move a single row: a
Slack click shows up on the next claude.ai render.

### Open WebUI 0.14.0 (S3, AC-GEN-016)

Steps:

1. Register the server as a tool server of type `mcp` (Streamable HTTP) with
   bearer auth, through the admin API `/api/v1/configs/tool_servers`.
2. Select model `claude-haiku-5-5` on a LiteLLM gateway connection. The
   instance's OpenAI connection has no credits; its "no credits remaining"
   error blocks the first attempt.
3. Ask the model for `show_genui_card`.

Open WebUI mounts the `ui://` app in a `srcdoc` iframe with
`sandbox="allow-scripts"`, which gives the frame an opaque origin. The first
render fails with "App did not initialize": the bundle reads `localStorage` at
module load, and that read throws in an opaque origin. Commit `405800d` wraps
both storage helpers in `try`/`catch`.

After that fix the card renders inline (GenUI Explorer, Count, Increase
counter). A click opens an Open WebUI confirmation dialog for the app's
`tools/call`; after Confirm the card updates in place, 0 to 1.

### claude.ai (S2, AC-GEN-015)

The connector comes from Settings > Connectors > Add custom connector. The
dialog holds Server URL, a sign-in method auto-detected as "No sign-in" and an
"Add extra header" option. The URL uses the form `.../mcp?key=<token>`; the
server accepts `?key=` when no Authorization header arrives (commit `1da03c9`).
`show_genui_card` then appears under "Interactive tools", and its first call
needs "Allow once".

claude.ai renders apps in a sandbox at `<hash>.claudemcpcontent.com` with an
inner frame. The `ui/initialize` handshake succeeds, protocol version
`2026-01-26`, and the host advertises display modes `inline` and `fullscreen`.

The first render is empty. claude.ai flattens the `EmbeddedResource` into one
text item, `[Resource from GenUI_Explorer at a2ui://genui/card] <json>`, and
drops the resource item itself. Commit `26767fb` makes the server also send
`structuredContent {a2ui: [...]}`; the UI ingests `structuredContent.a2ui`
first, then the resource, then the prefixed text.

After that fix the card renders inline. A button click round-trips 1 to 2
without a prompt, and "Expand view" opens the same app in a side panel (frame
735x205 to 1104x1163).

### Slack (S4, AC-GEN-017)

The app "GenUI Explorer" (`A0CS4F2EJHW`) comes from a manifest: slash command
`/genui` to `/slack/commands`, interactivity to `/slack/interactions`, bot
scope `commands` only. It is installed in workspace `bachkukkik`, and it holds
no bot token. The server verifies `X-Slack-Signature` as HMAC-SHA256 over
`v0:<timestamp>:<body>` with `SLACK_SIGNING_SECRET` and a 5-minute window. An
unsigned request gets 401; an unset secret gets 503.

`/genui` posts the A2UI card translated to Block Kit (header, section,
actions) in the channel. A button click makes the server increment the counter
in PocketBase and POST `replace_original` to `response_url`, which the server
allows only on `https *.slack.com`.

The first click increments 2 to 3 but leaves the message unchanged. The image
has no CA bundle, so the TLS POST to `hooks.slack.com` fails. Commit `d6abba1`
copies `ca-certificates.crt` into the image; after that the click updates the
message in place, 3 to 4.

### Gaps left open

| Gap | State |
|---|---|
| Auth | Static shared bearer token; PocketBase user auth and claude.ai OAuth are phase 2 |
| Remote data mode | AC-GEN-201 not built (PocketHost tenant) |
| Degrade path | AC-GEN-014 not built |
| Fly.io | `fly.toml` exists, target not deployed |
| Slack in CI | The e2e test cannot sign a real `response_url`, so the CA defect escapes CI |
| Token transport | `?key=` can reach proxy logs; "Add extra header" is the better path |

## Verification

```bash
export GENUI_URL=https://mcp-genui-kmchze-bbfda1.bachkukkik.com
export MCP_BEARER_TOKEN=...   # Dokploy env value, never tracked

curl -fsS "$GENUI_URL/health"
curl -fsS -X POST "$GENUI_URL/mcp" \
  -H "Authorization: Bearer $MCP_BEARER_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
curl -s -o /dev/null -w '%{http_code}\n' -X POST \
  "$GENUI_URL/slack/commands" -d 'command=%2Fgenui'   # 401
bash tests/run.sh --with-e2e
```

Manual host checks:

- Open WebUI: enable the tool server, ask for `show_genui_card`, confirm that
  the card renders, then click Increase counter and confirm the dialog.
- claude.ai: add the connector, ask for the card, choose Allow once, click the
  button, then Expand view and confirm the side panel.
- Slack: run `/genui`, click Increase counter, confirm the message updates.

## What Works

- Dokploy auto-deploy from `main` serves the stack, and `/health` answers 200.
- Image is 39.4 MB and idle RSS stays at 32.9-41.2 MB on the Dokploy stack,
  inside the AC-GEN-101 and AC-GEN-102 caps.
- `/mcp` lists `show_genui_card` and the `ui://genui/card` resource with mime
  `text/html;profile=mcp-app`.
- Open WebUI renders the card inline and applies a confirmed click in place
  (0 to 1).
- claude.ai renders the card inline, round-trips a click without a prompt
  (1 to 2) and opens fullscreen in a resized frame (735x205 to 1104x1163).
- Slack verifies the signature, answers 401 for an unsigned request and 503
  when `SLACK_SIGNING_SECRET` is unset.
- `/genui` posts Block Kit in-channel, and a click replaces the message in
  place (3 to 4).
- All three hosts and `/` share the one `genui_state` counter.

## What Fails

- **Opaque-origin storage crash** — the Open WebUI sandbox throws on a
  module-load `localStorage` read, so the app dies before its handshake.
- **Flattened resource item** — claude.ai turns the `EmbeddedResource` into a
  text string and drops the resource, so the first render is empty.
- **Missing CA bundle** — the Slack click stores the new count but the TLS
  POST to `hooks.slack.com` fails, so the message never changes.
- **Token in the query string** — `?key=` works, but a proxy log can record
  it, and the connector still uses this path.
- **Slack `response_url` unseen by CI** — the e2e test signs its own payloads
  and cannot receive a real `response_url`, so CI stays green while a live
  click fails.
- **No side panel in Open WebUI** — tool output never reaches the Artifacts
  pane, which opens only for `html` or `svg` code fences in model text.
- **Static shared token** — one bearer token serves every host and user;
  PocketBase user auth and claude.ai OAuth are phase 2.
- **Unbuilt phase-2 paths** — remote data mode (AC-GEN-201), the degrade path
  (AC-GEN-014) and the Fly.io target (`fly.toml` only) have no run.

## Resolution

- `405800d` guards both storage helpers with `try`/`catch`; the token falls
  back to `?token=` and storage stays optional.
- `26767fb` adds `structuredContent.a2ui`, and the UI reads that shape first,
  then the resource, then the prefixed text.
- `d6abba1` copies `ca-certificates.crt` into the runtime image and logs a
  non-2xx `response_url` reply.
- Move the connector to "Add extra header" with an `Authorization` header,
  then retire `?key=` when no host needs it. Phase 2 OAuth replaces both.
- Keep the manual Slack click in this doc as the gate; the e2e test keeps its
  assertion that no non-Slack `response_url` is called.
- Inline is the Open WebUI surface, per PRD 02; the host offers no hook for a
  side panel.
- Phase 2 adds PocketBase user auth and an OAuth flow for claude.ai; until
  then a rotation means a redeploy.
- Each gap has an AC or a plan entry in PRD 02; the Fly deploy waits for a
  decision, and the two ACs stay open there.

## Verdict

**Partial.** All three hosts render the card and round-trip a click against
one shared counter, but delivery rests on a static shared token, two ACs
remain unbuilt, and the Slack click path has no CI coverage.
