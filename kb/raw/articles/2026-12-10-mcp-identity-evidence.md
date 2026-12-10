---
source_url: https://claude.com/docs/connectors/building/authentication
ingested: 2026-12-10
sha256: e325ae4d19d01c01c071b5fa40067131bb8693d280f553bac5fec9b9b3affbc5
---

## Scope

Evidence for how each surface establishes a user's identity before a request
reaches `mcp-genui-explorer`: claude.ai custom connectors, Open WebUI's MCP
client, Slack's interaction payloads, and the MCP authorization specification
the two MCP hosts implement. Captured 2026-12-10 from the pages named in the
Source column. One canonical `source_url` carries this file; the table below is
the full source set.

## Evidence

| Claim | Quote | Source |
|---|---|---|
| Claude custom connectors choose one auth mode | The connector is configured as `oauth_dcr` (OAuth 2.0 with Dynamic Client Registration), `oauth_cimd` (Client ID Metadata Document), `static_headers` (custom connectors on Free/Pro/Max/Team/Enterprise), or `none`. | https://claude.com/docs/connectors/building/authentication |
| Sign-in starts on a 401 | "A 401 is required to start sign-in, and Claude ignores a WWW-Authenticate header on a 200 response." | https://claude.com/docs/connectors/building/authentication |
| One authorization server, 10 s endpoints, no client_credentials | Claude reads only the first `authorization_servers` entry; discovery, registration and token endpoints get 10 s; `client_credentials` is not supported. | https://claude.com/docs/connectors/building/authentication |
| Redirect URIs to register exactly | claude.ai hosted apps: `https://claude.ai/api/mcp/auth_callback`. Claude Code: loopback `http://localhost:<port>/callback`. | https://claude.com/docs/connectors/building/authentication |
| No access token in the query string | "Never accept it in the URL: don't read tokens from query parameters such as ?token= or ?apiKey= ... the MCP authorization specification prohibits access tokens in the query string" | https://claude.com/docs/connectors/building/authentication |
| Static headers are not a user identity | "Don't use it to identify the user ... If your tools need to act as the individual user, use OAuth instead" | https://claude.com/docs/connectors/building/authentication |
| The MCP server is an OAuth 2.1 resource server | "MCP server is an OAuth 2.1 resource server"; it MUST implement RFC 9728 Protected Resource Metadata carrying `authorization_servers`. | https://modelcontextprotocol.io/specification/2025-06-18/basic/authorization |
| A 401 carries resource metadata | The server MUST send `WWW-Authenticate` on a 401, naming the `resource_metadata` URL. | https://modelcontextprotocol.io/specification/2025-06-18/basic/authorization |
| Authorization-server metadata and DCR | Authorization servers MUST provide RFC 8414 metadata and SHOULD support RFC 7591 Dynamic Client Registration. | https://modelcontextprotocol.io/specification/2025-06-18/basic/authorization |
| Resource parameter and audience check | Clients MUST send the RFC 8707 `resource` parameter; servers MUST validate the token audience and MUST NOT pass tokens through. | https://modelcontextprotocol.io/specification/2025-06-18/basic/authorization |
| Open WebUI supports OAuth 2.1 per user | "OAuth 2.1: A per-user token from the server's authorization server, client registered by Dynamic Client Registration (DCR)". | https://docs.openwebui.com/features/extensibility/mcp |
| Slack carries the invoker's ids | Every slash command and interaction request carries the invoking user ID and the team ID. | https://docs.slack.dev/authentication/binding-accounts-across-services |
| Slack account binding | Generate a nonce stored with the Slack user ID, send an ephemeral message with an association URL behind the internal app's login; after login, store the internal user id plus the Slack user id. | https://docs.slack.dev/authentication/binding-accounts-across-services |
| Slack request authenticity | `X-Slack-Signature` is an HMAC over the request with the signing secret; already implemented here against `SLACK_SIGNING_SECRET`. | https://docs.slack.dev/interactivity/handling-user-interaction |

## What this settles

- claude.ai and Open WebUI both behave as OAuth clients toward our `/mcp`, so
  the server itself must publish RFC 9728 and RFC 8414 metadata, accept DCR,
  and check the token audience. The spec makes those MUST or SHOULD; both host
  pages describe the same flow.
- Authentication must fail closed: sign-in starts on a 401 that names
  `resource_metadata`, and a 200 carrying `WWW-Authenticate` is ignored, so a
  server cannot hint at auth and then answer anonymously.
- A static header or API key is a service credential, never a user identity.
  Claude's own guidance says to use OAuth when tools must act as the person.
- Slack proves request authenticity with a signature but carries identity only
  as `team_id` + `user_id`, so binding that pair to our own user is a required
  step before any per-user decision.

## What this leaves open

- Whether PocketBase's built-in OAuth2 providers are enough for a Google login
  on our own web surface. That is a PocketBase question, not a host contract,
  and this source set does not answer it.
- Open WebUI's page names OAuth 2.1 but does not say whether its client sends
  the RFC 8707 `resource` parameter; only the real host proves the audience
  check.
- Slack's binding page fixes no nonce lifetime and does not say single use.
  Both are our choice and need recording as such.
- No page here describes roles or authorization. RBAC is this repo's design,
  not a host contract.

## Provenance notes

Quotes are verbatim from the pages named in each row, read 2026-12-10. Rows
that summarise rather than quote stay inside what the page states and cite it.
The Slack signature row describes this repo's existing implementation
(`app/slack.go`), which the page independently documents.
