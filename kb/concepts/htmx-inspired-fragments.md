---
title: htmx-inspired hypermedia fragments
created: 2026-12-12
updated: 2026-12-12
type: concept
tags: [hypermedia, genui, architecture]
sources: [raw/htmx-patterns.md]
confidence: high
---

# htmx-inspired hypermedia fragments

Two interaction patterns borrowed from the htmx UI catalog and implemented
natively in the admin console, keeping htmx's wire contract so the real
library remains a drop-in option.

## Why borrow patterns but not the library

The console is already hypermedia-shaped: server-rendered HTML, forms, no
client framework. htmx's catalog is the reference set for what such a
surface should be able to do, and the console had two gaps — the user list
could only be scanned, and changing one role meant submitting an entire
page of forms.

The library itself is not vendored. Its bundle is about 48 KB, and the
repo caps every tracked file at 20 KB with no exemption for vendored
assets; a CDN reference is also impossible, because an MCP App iframe
forbids it. What is kept is the contract, not the code:

```text
request:  HX-Request: true
response: an HTML fragment, not a document
```

The client is roughly sixty lines of `fetch` served from
`GET /vendor/genui-live.js`.

## Two render paths, one handler

| Pattern | Route | Fragment | Fallback |
|---------|-------|----------|----------|
| Active search | `GET /admin/users?q=` | table body | whole filtered page |
| Inline edit | `GET /admin/users/{id}/roles/edit` | roles form | form on its own page |

Progressive enhancement is structural, not decorative: without the header
the same URL renders a full page, so the feature degrades instead of
disappearing. Search debounces at 250 ms and ignores keystrokes that do not
change the value.

## Authorisation is unchanged

The fragment paths reuse the console's existing guards — `guard` for a
read, `formActor` for a write, which checks the CSRF token before it
checks the admin role. A fragment response is not a reason to skip either
one. This is the same session-and-role model as
[[mcp-authorization-server]], applied to browser requests rather than
bearer tokens.

## Recorded but not implemented

Click To Load, Bulk Update, Delete Row and Inline Validation fit this
domain and are recorded for later; Infinite Scroll and Value Select do not.
The full per-pattern reasoning lives in `docs/prd/16-htmx-inspirations.md`
and the verbatim upstream catalog in `raw/htmx-patterns.md`.

## Related

- [[genui-multi-host-delivery]] — where the console sits among the hosts
- [[design-token-pipeline]] — the appearance these fragments inherit
- [[quality-controls]] — the gates that keep the fragment paths honest
- Empirical record: `docs/16-htmx-inspirations.md`
