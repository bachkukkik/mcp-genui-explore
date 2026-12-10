---
title: A2UI
created: 2026-12-10
updated: 2026-12-10
type: entity
tags: [genui, integration]
sources: [raw/articles/2026-12-10-mcp-genui-hosting-evidence.md]
confidence: high
---

# A2UI

A declarative UI format: the server ships a JSON description of components and
a renderer draws it. v1.0 was published 2026-11-11 under Apache-2.0, and a
documented guide renders A2UI *inside* an MCP App, with actions sent back
through `tools/call`.
^[raw/articles/2026-12-10-mcp-genui-hosting-evidence.md]

## Why this format

- **One authoring format, many hosts.** The same document renders in claude.ai,
  Open WebUI and our own web UI, because the renderer travels with the app
  ([[genui-multi-host-delivery]]).
- **Data, not code.** The payload describes components; it is not markup a host
  has to trust beyond the iframe sandbox.
- **A translation target exists.** Block Kit is a lossy but workable mapping for
  Slack, where the payload becomes header/section/actions blocks.

## How it sits in the stack

The MCP tool returns the A2UI document plus a `ui://` resource whose HTML
carries the renderer. Actions from the rendered card come back as `tools/call`,
so authorization runs on the same path as any other tool
([[mcp-authorization-server]]). Card state lives in PocketBase ([[pocketbase]]),
which is why a click in Slack is visible on the next claude.ai render.

## Limits observed

- The renderer runs in an opaque-origin iframe: `localStorage` can throw, so
  storage access must be guarded.
- Hosts differ in how they hand the payload to the iframe — resource item,
  `structuredContent`, or flattened text — so the client reads all three in a
  defined order.
- v1.0 is weeks old at ingest and single-sourced here; the spec's own
  versioning policy has not been read.

Confidence is high for *this repo's* use — the format renders end-to-end in the
2026-12-10 host run — and medium for the spec's long-term stability.

Related: [[genui-multi-host-delivery]], [[mcp-authorization-server]],
[[pocketbase]]
