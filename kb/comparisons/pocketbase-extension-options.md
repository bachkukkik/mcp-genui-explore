---
title: PocketBase extension options
created: 2026-12-10
updated: 2026-12-10
type: comparison
tags: [decision, architecture, hosting]
sources: [raw/articles/2026-12-10-mcp-genui-hosting-evidence.md]
confidence: high
---

# PocketBase extension options

The choice: how to add app code to PocketBase. Three candidates appear in the
2026-12-10 evidence — compile it in as a Go framework, drop JavaScript into
`pb_hooks`, or run a Rust process beside it — and only the first is both
sanctioned and host-portable.

## Comparison

| Dimension | Go framework | `pb_hooks` (JS) | Rust sidecar |
|---|---|---|---|
| Status | documented extension route | documented, hosted by PocketHost | unofficial REST client only |
| Runs inside PocketBase | yes — same binary | yes, in the embedded JS VM | no |
| Portable to PocketHost | no (custom binaries rejected) | yes | n/a |
| API ceiling | full Go SDK + `app` | JS VM mirrors the Go APIs | whatever REST exposes |
| Deployment unit | one static binary | stock binary + hook files | two processes |
| Migration cost | — | a port, not a rewrite | a second service to operate |

^[raw/articles/2026-12-10-mcp-genui-hosting-evidence.md]

## Why Go wins here

The app needs things a REST client cannot express and `pb_hooks` cannot host
cheaply: an MCP streamable-HTTP handler, a hand-rolled OAuth 2.1 authorization
server, request hooks that enforce role and tenant rules, and `go:embed`
assets. All of those live in-process in the Go build
([[pocketbase-single-binary-hosting]]).

`pb_hooks` is not a dead end, it is the **portability escape hatch**: because
the JS VM mirrors the Go API, a future PocketHost-hosted variant is a migration
of handlers, not a rewrite of the data model. That keeps the option alive, and
it argues for thin handlers with one concern each.

The Rust route fails on the first criterion. `pocketbase-sdk` is an unofficial
REST client and Rust cannot run inside PocketBase; choosing it would add a
second process and a second deployment to operate for no capability gain.

## Verdict

**Go framework, now.** Keep `pb_hooks` compatibility as a migration target
rather than a runtime; do not adopt the Rust client as an in-process strategy.
The hosting half of the decision — per-instance pricing at [[pockethost]] — is
exactly why the portable path stays open.

Related: [[pocketbase]], [[pockethost]],
[[pocketbase-single-binary-hosting]]
