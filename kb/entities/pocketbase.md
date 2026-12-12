---
title: PocketBase
created: 2026-12-10
updated: 2026-12-12
type: entity
tags: [architecture, data-model, hosting]
sources: [raw/articles/2026-12-10-mcp-genui-hosting-evidence.md]
confidence: high
---

# PocketBase

A single-file Go backend: SQLite storage, auth, REST/realtime APIs, file
uploads and an admin dashboard in one binary. Here it is compiled in as a Go
module (v0.40.6, `app/go.mod`) rather than run as a separate service.

## What it provides this app

- **Auth store** — email/password `users` records and the `roles` field
  (`viewer` / `operator` / `admin`) that RBAC reads
  ([[mcp-authorization-server]]).
- **Data** — `genui_state`, one record per card instance (`kind`, `count`,
  `left`, `right`, `owner`), plus per-tenant records for the remote data mode
  (`docs/13-card-instances.md`).
- **Hooks** — request-level rules that forbid anonymous signup and role
  self-escalation, and pin a user's `tenant`.
- **Embedding** — `go:embed` serves the UI bundle and migrations from the one
  binary.

## Extension surface

"PocketBase can be used as a framework, extended in Go or JavaScript"; the JS VM
mirrors the Go API, so a JS → Go migration is gradual. Go is the route taken
here ([[pocketbase-extension-options]]); the JS route is what a hosted
[[pockethost]] tenant would accept, and it cannot host this binary at all.
^[raw/articles/2026-12-10-mcp-genui-hosting-evidence.md]

## Two data modes

| Mode | Target | How |
|---|---|---|
| Embedded | T1–T3 | in-process calls, `pb_data` on a volume |
| Remote | T4 | REST client per tenant, selected by config |

The interface is the same in both modes, so moving a tenant between them does
not touch callers ([[pocketbase-single-binary-hosting]]).

## Notes and limits

- The remote client is REST-only: no in-process hooks, and no realtime
  guarantees beyond what the tenant exposes. Superuser credentials arrive as
  env-var *names*, never values.
- PocketBase's own OAuth2 providers are untested as a Google-login path for the
  web surface; that question is parked in [[mcp-authorization-server]].

Related: [[pockethost]], [[pocketbase-single-binary-hosting]],
[[pocketbase-extension-options]]
