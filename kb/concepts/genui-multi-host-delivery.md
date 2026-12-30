---
title: GenUI multi-host delivery
created: 2026-12-10
updated: 2026-12-30
type: concept
tags: [genui, architecture, integration]
sources: [raw/articles/2026-12-10-mcp-genui-hosting-evidence.md, raw/articles/2026-12-30-render-contract-evidence.md]
confidence: high
---

# GenUI multi-host delivery

One MCP server at `/mcp` delivers the same generated card to claude.ai, Open
WebUI, Slack and our own web UI. The delivery splits into a **vessel** every MCP
host already accepts, a **payload** we author once, and one **translation** for
the host that is not an MCP client.

## The vessel: MCP Apps

The UI reaches a host as an HTML app in a sandboxed iframe, declared as a
`ui://` resource with mime `text/html;profile=mcp-app`; the declarative UI rides
inside as tool input or result, and the renderer is bundled *inside* that HTML.
^[raw/articles/2026-12-10-mcp-genui-hosting-evidence.md]

Three consequences follow, and they are the whole design:

1. **No host SDK.** A host only mounts the iframe; nothing is installed per
   host.
2. **One bundle, two MCP hosts.** claude.ai and Open WebUI mount the same
   resource, so the card has one implementation ([[a2ui]]).
3. **The sandbox is the environment.** An opaque origin means storage calls can
   throw — the 2026-12-10 run hit exactly that in Open WebUI, where a
   `localStorage` read at module load failed with "App did not initialize"
   (`docs/11-genui-host-delivery.md`).

## Host capability matrix

| Host | MCP App | Display | Note |
|------|---------|---------|------|
| claude.ai | yes | inline + `fullscreen` side panel, web + desktop | not mobile; tools cannot create artifacts |
| Open WebUI ≥ 0.13.0 | yes | inline only | the Artifacts panel is *not* a tool-output surface |
| Slack | not stated by any source | Block Kit, in-channel | translation, not rendering |
| Own web UI | our own bundle at `/` | full page | same renderer as the MCP app |

Open WebUI's Artifacts side panel opens only for `html`/`svg` code fences in
model text, never for tool output — a tempting shortcut that is not a surface.
^[raw/articles/2026-12-10-mcp-genui-hosting-evidence.md]

## Slack is a translation, not a host

No source states that Slack hosts MCP Apps. Slack is reached by translating the
payload into Block Kit (header, section, actions) and posting it; the round-trip
runs through a signed interactivity endpoint and `response_url`. That
translation is verified in this repo (`docs/11-genui-host-delivery.md`,
`docs/12-identity-hosts.md`), but "Slack renders MCP Apps" stays an
[ASSUMPTION] until a workspace proves it.

## Where the payload rides

A host may hand the tool result to the iframe as a resource item, as
`structuredContent`, or flattened into text. claude.ai flattens the embedded
resource into one prefixed text item and drops the resource itself, so the
server sends `structuredContent` as well and the client reads it first. This is
a per-host seam, not an A2UI concern ([[a2ui]]).

## One contract, many modalities (2026-12-30)

The reusable part of the template is not a modality; it is the contract
between a server and the viewer. `genui/1` is an envelope that names a `kind`
(`a2ui`, `html`, `image`, `media`, `model`, `markdown`) and carries `data`.
The app reads it from `structuredContent`, else from a resource text, else
from a text item, and draws today's card payload when none matches.
^[raw/articles/2026-12-30-render-contract-evidence.md]

The bundle is one 945 KB file and a consumer repo may cap a tracked file at
20 KB, so two implementations can share the contract but not the bytes. This
repo stays the reference (Go server, Vite bundle); a consumer implements the
same wire shape with its own stack. [[a2ui]]

## Open questions

- Whether every host gates each `tools/call` behind a user confirmation: Open
  WebUI's changelog says it does and the run observed a dialog; claude.ai did
  not prompt after the first allow.
- Slack-side rendering of anything richer than Block Kit remains unproven.

Related: [[a2ui]], [[mcp-authorization-server]],
[[pocketbase-single-binary-hosting]], [[qc-test-tiers]]
