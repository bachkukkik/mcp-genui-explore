---
title: MCP authorization server
created: 2026-12-10
updated: 2026-12-10
type: concept
tags: [identity, integration, architecture]
sources: [raw/articles/2026-12-10-mcp-identity-evidence.md]
confidence: high
---

# MCP authorization server

`/mcp` is an **OAuth 2.1 resource server**, and this app is also its own
authorization server. Both MCP hosts behave as OAuth clients toward it, so the
contract is the MCP authorization specification (2025-06-18), not a vendor API.

## What the spec makes non-optional

| Requirement | RFC | Effect here |
|---|---|---|
| Protected Resource Metadata, named in the 401 | RFC 9728 | `/.well-known/oauth-protected-resource`; `resource` is the public `/mcp` URL |
| `WWW-Authenticate: Bearer resource_metadata=…` on a 401 | RFC 9728 | the sign-in trigger |
| Authorization-server metadata | RFC 8414 | `/.well-known/oauth-authorization-server` |
| Dynamic Client Registration (SHOULD) | RFC 7591 | unregistered clients can connect |
| `resource` parameter + audience check | RFC 8707 | tokens are bound to this server; no pass-through |

Two prohibitions matter as much as the requirements: an access token must never
be accepted from the query string (`?token=`, `?apiKey=`), and a server must not
pass a token through to another service.
^[raw/articles/2026-12-10-mcp-identity-evidence.md]

## Fail closed: the 401 is the only trigger

Sign-in starts on a 401 that names `resource_metadata`. claude.ai ignores a
`WWW-Authenticate` header on a 200 response, so a server cannot advertise auth
and then answer anonymously — the first anonymous request must be refused. That
is why `/mcp?key=…` returns 401 in this repo even when the token is valid
(`docs/12-identity-hosts.md`).

## Client paths differ, the server does not

- **claude.ai** — the connector picks one mode: `oauth_dcr`, `oauth_cimd`,
  `static_headers`, or `none`. Only the first `authorization_servers` entry is
  read, the discovery/registration/token endpoints get 10 s, and
  `client_credentials` is unsupported. Redirect URIs must be registered exactly
  (`https://claude.ai/api/mcp/auth_callback`; loopback for Claude Code).
- **Open WebUI** — OAuth 2.1 with a per-user token and DCR; the grant is stored
  per account, so each user authorizes their own identity.
- **Slack** — no OAuth at all. Every request carries `team_id` + `user_id` and
  an HMAC signature; binding that pair to a local user (nonce, single use) is
  the identity step, while the signature proves authenticity only.
- **Own web UI** — PocketBase password login sets an HttpOnly cookie; the same
  session is the sign-in step inside every OAuth flow above.

A static header or API key is a **service credential**, never a user identity.
Claude's own guidance says to use OAuth when tools must act as the person; here
the static token survives only as a service principal.
^[raw/articles/2026-12-10-mcp-identity-evidence.md]

## Repo bindings

The server is hand-rolled in `app/oauth.go` and every action passes one
`authorize()` gate; roles `viewer` / `operator` / `admin` live in PocketBase
`users` ([[pocketbase]]). E2E coverage is `tests/e2e/identity_e2e.py` plus
`rbac_checks.py` ([[qc-test-tiers]]); design intent is PRD 08.

## Open questions

- Whether PocketBase's built-in OAuth2 providers carry a Google login for our
  own web surface — a PocketBase question the host docs do not answer.
- Whether Open WebUI sends the RFC 8707 `resource` parameter; only a live host
  proves the audience check.
- No source fixes a nonce lifetime or single-use rule for Slack binding; both
  are this repo's choices to record.

Related: [[genui-multi-host-delivery]], [[pocketbase]],
[[pocketbase-single-binary-hosting]], [[qc-test-tiers]]
