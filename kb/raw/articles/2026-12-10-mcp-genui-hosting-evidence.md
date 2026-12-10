---
source_url: https://pockethost.io/docs/custom-binaries
ingested: 2026-12-10
sha256: d4a90cbe9589a779732d8714380b47b44f875deb64c340db7b75567d9eb04511
---

## Scope

Evidence for the hosting, extension and UI-surface decisions behind
`mcp-genui-explorer`: what PocketHost will run, how PocketBase extends as a Go
framework, what Fly.io charges, and which hosts render MCP Apps today. Captured
2026-12-10 from the pages named in the Source column. One canonical `source_url`
carries this file; the table below is the full source set.

## Evidence

| Claim | Quote | Source |
|---|---|---|
| PocketHost rejects custom binaries | "Custom PocketBase binaries are currently not supported due to security concerns." | https://pockethost.io/docs/custom-binaries |
| PocketHost allows `pb_hooks` only | "Custom backend code is supported via `pb_hooks`. Support for custom PocketBase binaries and custom Node.js backends is in development." | https://pockethost.io/docs/faq |
| PocketHost runtime version | PocketBase "0.23+" is supported (FAQ, same page as the `pb_hooks` quote). | https://pockethost.io/docs/faq |
| PocketBase extends as a framework | "PocketBase can be used as a framework, extended in Go or JavaScript"; the JS VM mirrors the Go APIs, so a JS → Go migration can be gradual. | https://pocketbase.io/docs/use-as-framework/ |
| Fly.io machine and storage prices | shared-cpu-1x 256 MB started machine $2.19/month; 512 MB $3.69; a stopped machine bills $0.15/GB/month of rootfs only; volume $0.15/GB/month. | https://fly.io/docs/about/pricing/ |
| Fly.io free allowances | Shared IPv4 + IPv6 free; first 10 single-hostname certs free; egress $0.02/GB in NA/EU; Free plan (personal org) = $5 of usage per month, up to 3 Machines. | https://fly.io/docs/about/pricing/ |
| Official Go MCP SDK | `github.com/modelcontextprotocol/go-sdk` ships `StreamableHTTPHandler`, an `http.Handler` that serves streamable MCP sessions. | https://github.com/modelcontextprotocol/go-sdk |
| MCP Apps delivery | The UI reaches the host as an HTML app in a sandboxed iframe (`ui://` resource, mime `text/html;profile=mcp-app`); a declarative format rides inside as tool input/result, drawn by a renderer bundled in that HTML. | https://blog.modelcontextprotocol.io/posts/2026-01-26-mcp-apps |
| Open WebUI is an MCP Apps host (v0.13.0, 2026-11-02) | "MCP Apps in chat ... in a sandboxed frame that can only reach the sites the server declares, and every tool call the app wants to make waits for you to confirm it." | https://github.com/open-webui/open-webui/blob/main/CHANGELOG.md |
| Open WebUI Artifacts is not a tool-output surface | The Artifacts side panel opens only for `html`/`svg` code fences in model text, not for tool output. | https://docs.openwebui.com |
| claude.ai display modes | Renders MCP Apps inline and can move the same app to a side panel (display mode `fullscreen`) on web + desktop, not mobile; tools cannot create artifacts. | https://claude.com/docs/connectors/building/mcp-apps/display-modes |
| A2UI v1.0 | Spec published 2026-11-11, Apache-2.0; a documented guide renders A2UI inside MCP Apps with actions sent back via `tools/call`. | https://a2ui.org/guides/a2ui-in-mcp-apps |
| PocketBase Rust SDK is unofficial | `pocketbase-sdk` (crate) exists but is an unofficial REST client; Rust cannot run inside PocketBase. | https://github.com/sreedevk/pocketbase-sdk-rust |

## What this settles

- PocketHost runs stock PocketBase plus `pb_hooks` JavaScript. It will not run
  our Go binary, so the app cannot be hosted there.
- PocketBase's Go framework path is the sanctioned way to extend it, and its JS
  VM mirrors the Go API — a later `pb_hooks` port is a migration, not a rewrite.
- Fly.io is cheap at idle: one 256 MB machine plus a 1 GB volume is
  $2.19 + $0.15 = $2.34/month, inside the $5 Free plan allowance.
- MCP Apps is the delivery vehicle both claude.ai and Open WebUI accept, and the
  renderer ships inside the HTML — so one A2UI bundle can serve both hosts.

## What this leaves open

- No source above states that Slack hosts MCP Apps. Block Kit translation stays
  an assumption until a real workspace round-trip is recorded in `docs/`.
- Whether Open WebUI confirms each tool call of a `ui://` app exactly as its
  changelog says is untested here. The click round-trip must be recorded in a
  `docs/NN-*.md` doc, not assumed.
- PocketHost's own plan prices are not captured here; the data-tier cost in
  phase 2 is therefore unpriced.

## Provenance notes

Quotes are verbatim from the pages named in each row, read 2026-12-10. The Fly
prices are the `iad`/`ewr` regions as published on that date. Where a row
paraphrases rather than quotes (Fly allowances, MCP Apps delivery, A2UI, the
Rust SDK), the paraphrase stays inside what the page states and cites it.
