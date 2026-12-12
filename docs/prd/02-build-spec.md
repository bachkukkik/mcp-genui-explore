# PRD 02 — Build Spec

> Funnel stage 4 (intent). Grounded in the stage-2 sources
> `kb/raw/articles/2026-12-10-mcp-genui-hosting-evidence.md` and
> `kb/raw/articles/2026-12-10-pockethost-pricing.md`, and in PRD 01's
> principles (`docs/prd/01-build-philosophy.md`). No layer-2 `kb/` page exists
> yet, so claims cite the raw file inline; anything it does not state is
> `[ASSUMPTION]`-marked. Targets and figures are intent, not measurements —
> measurements belong in `docs/NN-*.md`.

## Context

The app is one Go binary built as a PocketBase extension: PocketBase supplies
auth, data, realtime and files, and the app supplies A2UI generation plus the
protocol adapters that carry it to each host. The goal is a single artifact that
renders the same generated UI in Open WebUI, claude.ai, Slack and our own web
UI, at a monthly cost near zero while idle.

This topic fixes *what* ships and *which numbers count as done*. PRD 01 fixes
*why* these are the choices.

## Targets

| ID | Target | How it is met | Cost shape |
|---|---|---|---|
| T1 | Local | `docker compose up` builds the one image; app on `:8090`, data in a named volume | $0 |
| T2 | Self-host | Dokploy runs the same image on an existing VPS | VPS only |
| T3 | Fly.io | Same image; `shared-cpu-1x` 256 MB, auto-stop, 1 GB volume | ~$0.16/mo idle |
| T4 | PocketHost data tier | Stock PocketBase tenant reached over its REST API; app stays on T2/T3 | per tenant, see Cost budget |

T4 is a data tier only. PocketHost states that custom binaries are not
supported, so the app binary never runs there.

## Surfaces

| ID | Surface | Host | Transport | Format |
|---|---|---|---|---|
| S1 | MCP server | claude.ai, Open WebUI, any MCP client | streamable HTTP at `/mcp` (`modelcontextprotocol/go-sdk` `StreamableHTTPHandler`) | per-instance tools returning A2UI plus one `ui://` app resource |
| S2 | claude.ai custom connector | claude.ai web + desktop | the S1 server | MCP App, inline and side panel (`fullscreen`) |
| S3 | Open WebUI MCP App | Open WebUI >= 0.13 | the S1 server | MCP App, inline only |
| S4 | Slack app | a Slack workspace | slash command + interactivity endpoint, signed requests only | Block Kit, translated from A2UI |
| S5 | Own web UI | our container | `GET /` + PocketBase auth, instance-scoped JSON API and SSE | the same A2UI renderer bundle as S1 |

S1 is the only server. S2 and S3 consume it unchanged; S5 mounts the same
renderer bundle at `/`; S4 is the one adapter that rewrites the payload into a
different host format.

Open WebUI's Artifacts side panel is not a surface — it opens only for `html`
or `svg` code fences in model text, not for tool output. Its MCP Apps support
(v0.13.0) is the surface we target, inline only.

## Stack

| Layer | Choice | Note |
|---|---|---|
| Language | Go 1.27, pinned in `app/go.mod` | one static binary |
| Auth + data | PocketBase as a Go module | SQLite in `pb_data`, `go:embed` assets |
| MCP | `github.com/modelcontextprotocol/go-sdk` | `StreamableHTTPHandler`, `ui://` resource |
| UI format | A2UI v1.0 | single authoring format, Apache-2.0 spec |
| Renderer | one A2UI web renderer bundle, shared by S1 and S5 | [ASSUMPTION: Lit is the lightest option] |
| Slack | Block Kit translator, no SDK required for phase 1 | JSON in, JSON out |

## Data mode

One small interface, two implementations:

- **Embedded (default)** — the app calls PocketBase in-process; `pb_data` holds
  everything. This is T1, T2 and T3.
- **Remote (T4)** — the same interface is served by a PocketBase REST
  client pointed at a PocketHost tenant. The app is unchanged above the
  interface.

Keeping this behind one interface is what lets PRD 01 P6 hold without a
rewrite: the adapter is chosen by configuration, not by build tag.

Tenants are configured in one env var, `GENUI_TENANTS` — a JSON object mapping
a slug to the tenant's URL and the **names** of the env vars holding its
superuser credentials:

```json
{"acme": {"url": "https://acme.example",
          "email_env": "ACME_PB_EMAIL",
          "password_env": "ACME_PB_PASSWORD"}}
```

Unset or empty runs embedded mode exactly as before, so every existing
deployment is untouched. A bad entry — a malformed map, an unknown key (an
inline credential), a slug that is not `[a-z0-9][a-z0-9_-]{0,31}`, a URL that
is not http(s), a missing env name, or an env var that is unset — refuses the
boot rather than starting a tenant the app cannot reach. In remote mode the
client authenticates to the tenant as a superuser, caches the token,
re-authenticates on 401/403, and creates `genui_state` on first use — adding
any instance field an older collection lacks — so a tenant needs no
provisioning step.

### Card instances

Every shown card is one instance: one `genui_state` record whose id is the
instance id. It carries `kind` (`counter` or `mindlink`), `count`, `left`,
`right` and `owner`, beside the legacy `surface_id` and `counter` fields,
which stay for shape and are never read as state. Two placements hold two ids
and two counts; sharing a state means attaching to the id you were given.

A kind is also its catalogue slug, so `counter` and `mindlink` each hold an
`apps` row (view = viewer, act = operator). Knowing an unguessable id is what
lets a principal reach a card; the role gate still applies per kind, and the
tools say so: no `instance` makes a new card, one attaches.

The store is instance-scoped — `Create(kind, owner)`, `Get(instance)`,
`Apply(instance, args)` — with one state machine above both modes. The
embedded store feeds the hub behind `GET .../{id}/events`; a remote tenant
pushes nothing.

Tenant membership is identity data in the control plane, not tenant data: a
`tenant` text field on `users`, writable only by a superuser or this server,
exactly like `roles`. The admin console (`/admin`) and the JSON API
(`PUT /api/admin/users/{id}/tenant`) are the write surfaces; the select appears
only where tenants are configured, and only a configured slug or empty is
accepted. `set_user_roles` stays roles-only. **Every data access resolves its
tenant from the authenticated
principal's user record** — Slack through its linked user, MCP and the web API
through the bearer or session identity — and request parameters, headers and
tool arguments never select one. In remote mode a user with no assignment is
denied with `no tenant assigned`; the static service principal gets a tenant
only from the optional `GENUI_SERVICE_TENANT`, and is denied otherwise. One
function maps principal to store, and every surface calls it.

## Cost budget

| Target | Idle $/month | One tenant | N tenants |
|---|---|---|---|
| Self-host (Dokploy) | $0 | $0 marginal | $0 marginal; one PocketBase process per tenant on the same box |
| Fly, auto-stop | ~$0.16 (volume + rootfs) | ~$2.34 while awake | ~$2.34 per tenant while awake, one volume each |
| Fly, always-on | $2.34 | $2.34 + $0.02/GB egress | $2.34 per tenant plus egress |
| PocketHost (T4) | not applicable | $9.99/month or $59.99/year (~$5.00/month) | $9.99 per tenant per month; ~$1.67 effective with five bonus instances [ASSUMPTION] |

The Fly figure is $2.19 (started machine) + $0.15 (1 GB volume) = $2.34/month,
which fits the $5 Free plan for a personal org. Idle with auto-stop is the
volume plus the rootfs charge at $0.15/GB/month, about one cent for a 50 MB
image.

PocketHost prices one instance at $9.99/month, $59.99/year or $149.99 lifetime.
Each paid instance adds 10 GB of shared storage, and up to five loyalty bonus
instances carry no storage and count only while a paid instance exists. One
paid instance plus five bonus instances therefore serves six tenants at about
$1.67 each per month. The bonus rule is a published term, not an eligibility
guarantee, so the figure carries an assumption marker. Figures:
`kb/raw/articles/2026-12-10-pockethost-pricing.md` (pockethost.io/pricing,
read 2026-12-10).

## Success criteria

AC-GEN-010..014, AC-GEN-017, AC-GEN-060..064, AC-GEN-101, AC-GEN-102,
AC-GEN-160..166, AC-GEN-201 and AC-GEN-202 are written and green. AC-GEN-015
and AC-GEN-016 are manual host runs recorded in
`docs/11-genui-host-delivery.md`; AC-GEN-017's render half is the manual Slack
run in the same doc. Each AC names the test file that carries it.

- **AC-GEN-010** — `fly.toml` pins `shared-cpu-1x` with 256 MB of memory and
  sets auto-stop with no always-on machine.
  _Verify:_ `tests/unit/test_genui_config.py` (AC-GEN-010).

- **AC-GEN-011** — An A2UI fixture translates into the expected Block Kit
  fixture, byte for byte.
  _Verify:_ `app/genui/genui_test.go` (AC-GEN-011, `go test ./genui`); the
  fixtures it pins live in `tests/fixtures/`.

- **AC-GEN-012** — `/mcp` lists the GenUI tool and the `ui://` app resource
  with mime type `text/html;profile=mcp-app`.
  _Verify:_ `tests/e2e/genui_e2e.py` (AC-GEN-012) against a running
  container — the claim is about the wire, so it is a wire test.

- **AC-GEN-013** — A call with no credential, or a bad one, is rejected before
  any A2UI is generated. The credential travels in `Authorization: Bearer`
  only: the static `MCP_BEARER_TOKEN`, an OAuth 2.1 access token minted by this
  server, or a PocketBase auth token for a record in the `users` collection —
  never a `_superusers` token. PRD 08 supersedes the former `?key=` fallback:
  a query-string token now gets the same 401 as no token at all. The bearer
  then passes `authorize(user, app, action)` before any tool runs.
  _Verify:_ `tests/e2e/genui_e2e.py` (AC-GEN-013): a token minted in the
  container for a `users` record opens `/mcp`; a `_superusers` token, an
  unsigned JWT, and `?key=<valid token>` are refused.
  `tests/e2e/identity_e2e.py` (AC-GEN-132) repeats the query-string refusal
  and pins the static token's service role.

- **AC-GEN-014** — The A2UI fixture pins the A2UI v1.0 payload, and the
  Markdown degrade path renders the card when a surface rejects the app: the
  heading, the text lines with their data-model bindings resolved, and each
  button as an `_Action: ..._` hint naming its tool. That rendering is the
  text item of every tool result, so a host that reads only text still shows
  the state.
  _Verify:_ `app/genui/genui_test.go` (AC-GEN-014, `go test ./genui`) pins
  `tests/fixtures/markdown_counter_card.md`; `tests/e2e/genui_e2e.py`
  (AC-GEN-014) asserts the same text on the wire.

- **AC-GEN-060** — Every shown card is its own instance: two `show_genui_card`
  calls make two records at 0, and a click on one leaves the other unchanged.
  _Verify:_ `app/store_test.go` (AC-GEN-060);
  `tests/e2e/instances_e2e.py` (AC-GEN-160).

- **AC-GEN-061** — A counter increment adds the step clamped to 1..100
  (default 1) to that instance only, and refuses the mind-link operation.
  _Verify:_ `app/store_test.go` (AC-GEN-061).

- **AC-GEN-062** — A bump moves one half and sets the other equal, in one
  payload patching `/left` and `/right`.
  _Verify:_ `app/genui/genui_test.go` and `app/store_test.go` (AC-GEN-062);
  `tests/e2e/instances_e2e.py` (AC-GEN-162) asserts 1/1 then 2/2.

- **AC-GEN-063** — A tool called with `instance` attaches to that card, refuses
  the other kind by naming the tool that fits, and answers
  `unknown card instance` for an id no store holds.
  _Verify:_ `app/store_test.go` (AC-GEN-063);
  `tests/e2e/instances_e2e.py` (AC-GEN-161, AC-GEN-163).

- **AC-GEN-064** — The web API is instance-scoped (`POST /api/genui/instances`,
  `GET .../{id}`, `POST .../action`, `GET .../events`) and the Slack forms each
  address one instance.
  _Verify:_ `app/store_test.go` (AC-GEN-064) drives the handlers with
  `httptest` and the stream; `tests/e2e/instances_e2e.py` (AC-GEN-164..166)
  repeats it on the wire.

- **AC-GEN-101** — The container builds and serves `/health` and `/`, and the
  image is <= 50 MB.
  _Verify:_ `tests/e2e/genui_e2e.py` (AC-GEN-101).

- **AC-GEN-102** — Idle RSS stays <= 64 MB after 60 s with no requests.
  _Verify:_ `tests/e2e/genui_e2e.py` (AC-GEN-102).

- **AC-GEN-160** — Two show calls answer different ids at 0; two increments on
  A leave A at 2 and B at 0, and `instance: A` reads 2.
  _Verify:_ `tests/e2e/instances_e2e.py` (AC-GEN-160).

- **AC-GEN-161** — The wrong attach tool errors and names the right one.
  _Verify:_ `tests/e2e/instances_e2e.py` (AC-GEN-161).

- **AC-GEN-162** — Bump left -> 1/1, bump right -> 2/2, one payload.
  _Verify:_ `tests/e2e/instances_e2e.py` (AC-GEN-162).

- **AC-GEN-163** — An unknown id answers `unknown card instance`; a viewer
  renders both kinds while `genui_action` is denied per kind.
  _Verify:_ `tests/e2e/instances_e2e.py` (AC-GEN-163).

- **AC-GEN-164** — The web API creates, reads and moves one instance by id and
  answers 404 for an id no store holds.
  _Verify:_ `tests/e2e/instances_e2e.py` (AC-GEN-164).

- **AC-GEN-165** — A stream on one instance receives a second client's change
  within 5 s, as an `event: a2ui` frame carrying the count.
  _Verify:_ `tests/e2e/instances_e2e.py` (AC-GEN-165).

- **AC-GEN-166** — `/genui`, `/genui link` and `/genui show <id>` each address
  one instance, and a signed click moves the instance its message carries.
  _Verify:_ `tests/e2e/instances_e2e.py` (AC-GEN-166).

- **AC-GEN-201** — With `GENUI_TENANTS` set, app data is read from and written
  to a stock PocketBase tenant over its REST API: the app authenticates as the
  tenant's superuser, creates `genui_state` on first use, and two MCP
  increments leave the tenant's own row at 2. With the variable unset the app
  is embedded, unchanged.
  _Verify:_ `tests/integration/test_pockethost_data_mode.py` (AC-GEN-201) —
  builds the binary, starts a stock PocketBase tenant, reads the count back
  with the tenant's own superuser token.

- **AC-GEN-202** — In remote data mode, every request resolves its tenant from
  the authenticated identity, never from a request parameter, header or tool
  argument: a user of tenant A can neither read nor write tenant B's records,
  a `tenant` key in the tool arguments is inert, a user with no assignment is
  denied with `no tenant assigned`, and a non-superuser cannot write its own
  `tenant` field over the PocketBase REST API.
  _Verify:_ `tests/integration/test_tenant_isolation.py` (AC-GEN-202) — two
  tenants, two users, every assertion read back from the tenants directly.

- **AC-GEN-015** — claude.ai renders the app inline and, on request, in the
  side panel.
  _Verify:_ manual, recorded in a `docs/NN-*.md` doc.

- **AC-GEN-016** — Open WebUI renders the app inline, and a click round-trips
  through `tools/call` after confirmation.
  _Verify:_ manual, recorded in a `docs/NN-*.md` doc.

- **AC-GEN-017** — Slack shows the Block Kit message and a button click
  round-trips through the interactivity endpoint. No bot token: both endpoints
  verify the `v0` request signature (5-minute window) and answer 503 when
  `SLACK_SIGNING_SECRET` is unset. The image carries a CA bundle (>= 50
  certificates), because the `response_url` POST is outbound HTTPS.
  _Verify:_ `app/slack_test.go` (AC-GEN-017) pins the HMAC vector and the
  reply; `tests/e2e/genui_e2e.py` (AC-GEN-017) signs a slash command and a
  block action against the local container, asserts the stored count moved,
  that a non-Slack `response_url` was never called, and that the image's
  `/etc/ssl/certs/ca-certificates.crt` holds the trust store; plus the manual
  screenshot of the rendered message in a real workspace, recorded in a
  `docs/NN-*.md` doc.

## Test mapping

| Expected behavior | Test file | Test IDs |
|---|---|---|
| `fly.toml` pins 256 MB `shared-cpu-1x` + auto-stop | `tests/unit/test_genui_config.py` | AC-GEN-010 |
| A2UI fixture -> Block Kit fixture | `app/genui/genui_test.go` | AC-GEN-011 |
| `/mcp` lists tool + `ui://` resource with the MCP App mime | `tests/e2e/genui_e2e.py` | AC-GEN-012 |
| No token, bad token, `users` token, `_superusers` token, `?key=` | `tests/e2e/genui_e2e.py`, `tests/e2e/identity_e2e.py` | AC-GEN-013, AC-GEN-132 |
| A2UI v1.0 validity + Markdown degrade path | `app/genui/genui_test.go` | AC-GEN-014 |
| Markdown degrade text on the wire | `tests/e2e/genui_e2e.py` | AC-GEN-014 |
| Container builds, `/health` and `/` answer, image <= 50 MB | `tests/e2e/genui_e2e.py` | AC-GEN-101 |
| Idle RSS <= 64 MB | `tests/e2e/genui_e2e.py` | AC-GEN-102 |
| Instances: isolation, clamp, mind-link, attach, unknown id | `app/store_test.go`, `tests/e2e/instances_e2e.py` | AC-GEN-060..063, 160..163 |
| Instance-scoped web API, SSE stream, Slack forms | `app/store_test.go`, `tests/e2e/instances_e2e.py` | AC-GEN-064, 164..166 |
| Remote data mode against a stock PocketBase tenant | `tests/integration/test_pockethost_data_mode.py` | AC-GEN-201 |
| Tenant resolved from identity; cross-tenant read and write denied | `tests/integration/test_tenant_isolation.py` | AC-GEN-202 |
| claude.ai inline + side panel render | manual, `docs/NN-*.md` | AC-GEN-015 |
| Open WebUI inline render + click round-trip | manual, `docs/NN-*.md` | AC-GEN-016 |
| Slack `v0` signature verify + Block Kit reply | `app/slack_test.go` | AC-GEN-017 |
| Slack signed command + button round-trip | `tests/e2e/genui_e2e.py` | AC-GEN-017 |
| Image ships a CA bundle for the `response_url` POST | `tests/e2e/genui_e2e.py` | AC-GEN-017 |
| Slack message rendered in a real workspace | manual screenshot, `docs/NN-*.md` | AC-GEN-017 |

The hundreds digit encodes the tier — `0NN` unit, `1NN` e2e, `2NN` integration
(AGENTS.md §5). Host renders are manual by nature: no CI runner has a claude.ai
session or a Slack workspace, so their evidence is a recorded verdict doc.

## Assumptions

- [ASSUMPTION] Lit is the lightest A2UI renderer bundle for a `ui://` iframe and
  a `/` page. Bundle size decides it; measure before pinning.
- [ASSUMPTION] Idle RSS <= 64 MB is reachable for Go + PocketBase. PocketBase's
  own baseline is not captured in the raw source.
- [ASSUMPTION] A <= 50 MB image is reachable with a CGO-free build. SQLite
  choice (pure-Go vs cgo) is the variable; PocketBase's driver decides it.
- [ASSUMPTION] Slack cannot host MCP App iframes, so S4 is a Block Kit
  rewrite rather than an MCP App. Verify against Slack's platform docs.
- [ASSUMPTION] PocketHost's price fits P1 at the scales we plan. One tenant
  costs $9.99/month against a Fly idle of about $0.16, and the ~$1.67 figure
  assumes one paid instance plus five bonus instances. Bonus instances add no
  storage and count only while a paid instance exists; the page states those
  terms, not who qualifies.

## Confidence

**Low to medium** — targets and surface contracts are grounded in the raw
source (Fly prices, MCP Apps delivery, Open WebUI and claude.ai behaviour,
PocketHost binary limits). The size, memory and bundle figures are unmeasured
targets, and Slack is unverified.

## Source Attribution

- Raw source — `kb/raw/articles/2026-12-10-mcp-genui-hosting-evidence.md`
  (`source_url: https://pockethost.io/docs/custom-binaries`, ingested
  2026-12-10): PocketHost binary policy, PocketBase Go extension, Fly prices,
  Go MCP SDK, MCP Apps delivery, Open WebUI and claude.ai surfaces, A2UI v1.0.
- Raw source — `kb/raw/articles/2026-12-10-pockethost-pricing.md`
  (`source_url: https://pockethost.io/pricing`, ingested 2026-12-10): the
  per-instance monthly, annual and lifetime prices, the 10 GB of shared storage
  per paid instance, and the loyalty bonus instances behind the T4 and
  multi-tenant cost rows.
- Principle source — `docs/prd/01-build-philosophy.md` (P1–P7, rejected
  alternatives).
- Layer-2 page — none yet; the `llm-wiki` pass over `./kb/` is pending.

## CI/CD Gate

AC-GEN-010, AC-GEN-060..064 and the Go half of AC-GEN-011, AC-GEN-014 and
AC-GEN-017 join the **unit** job (`tests/run.sh` runs `go test ./...` beside
pytest); AC-GEN-012, AC-GEN-013, AC-GEN-160..166, the wire halves of
AC-GEN-014 and AC-GEN-017, AC-GEN-101 and AC-GEN-102 join the **e2e** job;
AC-GEN-201 and AC-GEN-202 the **integration** job
(`.github/workflows/ci.yml`), which skips both cleanly when the Go toolchain or
the stock PocketBase binary is missing. The three manual ACs are
evidence, not gates: they land as a `docs/NN-*.md` verdict and the row in
`docs/README.md` before
the surface is called working. No PR merges with a red check.
