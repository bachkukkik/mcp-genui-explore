# 01 — Service Architecture

## What

The product is one Go binary. PocketBase is linked as a Go framework, so one
process serves auth, SQLite data, realtime and files; the app adds the MCP
server, the A2UI renderer, OAuth 2.1, Slack and an admin console. A Vite bundle
is embedded with `go:embed` at build time. The same image runs on Dokploy
(compose) and Fly.io (`fly.toml`). There is no Python service.

## Why

- One binary and one file keep idle cost near zero: a stopped Fly machine
  bills only volume and rootfs (PRD 01 P1/P2, PRD 02 cost budget).
- One process means one thing to patch, one health probe and one data file;
  every extra runtime would add a monthly line item and a failure mode.
- The surfaces must be provable in real hosts, so the same server carries the
  MCP transport, the web UI and the Slack adapter instead of three deployments.
- The image is `scratch`: no shell, no libc, no package manager. That shrinks
  the attack surface and the image size, and makes the CA bundle explicit.

## How

### Routes

`app/main.go` registers the app routes on PocketBase's router; `app/admin.go`,
`app/login.go`, `app/oauth.go` and `app/slack.go` own their own.

| Route | Methods | Auth | Purpose |
|---|---|---|---|
| `/health` | GET | none | probe; `?verbose=1` adds RSS |
| `/` | GET | none | embedded A2UI web UI |
| `/mcp` | GET, POST, DELETE | bearer or OAuth token | MCP streamable HTTP, stateless |
| `/.well-known/oauth-protected-resource` | GET | none | resource metadata |
| `/.well-known/oauth-authorization-server` | GET | none | issuer metadata |
| `/oauth/register` | POST | none | dynamic client registration |
| `/oauth/authorize` | GET, POST | browser session | consent + code |
| `/oauth/token` | POST | client | code → access token |
| `/login` | GET, POST | none | PocketBase password login |
| `/link` | GET, POST | browser session | bind a Slack identity |
| `/admin` | GET | admin | role and tenant console |
| `/admin/users`, `/admin/users/{id}/roles` | POST | admin | form writes |
| `/api/admin/users` | GET, POST | admin | JSON user list/create |
| `/api/admin/users/{id}/roles` | PUT | admin | JSON role write |
| `/admin/users/{id}/tenant`, `/api/admin/users/{id}/tenant` | POST, PUT | admin | tenant write |
| `/api/genui/card` | GET | session or bearer | render the A2UI card |
| `/api/genui/action` | POST | session or bearer | run the card action |
| `/slack/commands`, `/slack/interactions` | POST | Slack `v0` signature | slash command + button |

Every app action passes `authorize(principal, app, action)` before it reads or
writes state. Request parameters never select an identity or a tenant.

### Collections

PocketBase owns storage; the app owns the schema and guards. The collections
that exist at boot:

| Collection | Holds |
|---|---|
| `genui_state` | app data: one record per card instance (`kind`, `count`, `left`, `right`, `owner`) |
| `users` | PocketBase auth records, plus `roles` and `tenant` |
| `apps` | app ids, display names and per-role permissions |
| `oauth_clients` | dynamically registered MCP clients |
| `oauth_codes` | one-time authorization codes |
| `oauth_tokens` | token hashes and audience (never a usable token) |
| `identities` | host identity → PocketBase user binding |
| `link_nonces` | one-time Slack link nonces with an expiry |

`users` rules are closed: public signup is off and `roles`/`tenant` are
superuser-only plus this server's guarded write path.

### Container image

`Dockerfile` is a three-stage build:

1. `node:26-alpine` runs `npm install` and `npm run build` over `ui/`.
2. `golang:1.27-alpine` downloads modules, copies `app/`, copies the built
   `dist/index.html` to `app/web/index.html`, and builds a static binary with
   `CGO_ENABLED=0 -trimpath -ldflags="-s -w"`.
3. `scratch` receives the CA bundle, `/pb_data`, a world-writable `/tmp` and
   the binary, then runs as UID 65532 and exposes 8090. The healthcheck runs
   `/genui healthcheck`, so the image needs no `curl`.

Measured: a local `go build` (the tracked placeholder UI) is 39,091,623 bytes
(37.3 MiB); the image is 39.7 MB on the 2026-12-10 e2e run, under the 50 MB cap
in AC-GEN-101.

### Compose and Fly

`docker-compose.yml` defines one service, `genui`, built from the repo root,
with a `pb_data` volume and a binary healthcheck. It tracks no `ports:`
mapping (AC-GEN-006); host access is a gitignored
`docker-compose.override.yml`, and Dokploy reaches 8090 through its proxy.

`fly.toml` targets the same image: app `mcp-genui-explore`, region `sin`,
internal port 8090, `force_https`, `auto_stop_machines = "stop"`,
`min_machines_running = 0`, `shared-cpu-1x` with 256 MB, and a `pb_data`
volume. No Fly machine runs now: the previous app was torn down 2026-12-12.
Secrets come from `fly secrets set`; `MCP_BEARER_TOKEN` is never in the
file.

### Test tiers and CI

| Tier | Runner | What it drives |
|---|---|---|
| Unit | `pytest tests/unit` + `go test ./...` | doc/config guards, A2UI transforms, OAuth, admin, Slack |
| Integration | `pytest tests/integration` | two stock PocketBase tenants over REST |
| E2E | `python3 tests/e2e/*.py` | image on :18090 (genui, identity); binary (admin) |

`tests/run.sh` runs unit, the Go tier, integration and (with `--with-e2e`) the
drivers. `ci.yml` has one job per tier plus `secret-scan`, `doctrine`, `zizmor`
and the `qc-gate` aggregate. The integration job skips the tenant tests when
the runner has no Go toolchain or stock PocketBase binary; the e2e job has
Docker but no Go, so `admin_e2e.py` is a local/`run.sh` step there.

## Verification

```bash
# Build the binary and exercise the routes without Docker
export PATH="$HOME/.local/go/bin:$PATH"
(cd app && go vet ./... && go test ./...)
(cd app && go build -o /tmp/genui .)
MCP_BEARER_TOKEN=probe-token-123456 PUBLIC_BASE_URL=http://127.0.0.1:18091 \
  /tmp/genui serve --http=127.0.0.1:18091 --dir=/tmp/genui-pb &
curl -s http://127.0.0.1:18091/health                  # -> ok
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:18091/
curl -s -o /dev/null -w '%{http_code}\n' -X POST \
  http://127.0.0.1:18091/mcp                            # -> 401
curl -s 'http://127.0.0.1:18091/health?verbose=1'       # -> rss_mb

# Full image + drivers (needs Docker)
docker compose up -d --build
bash tests/run.sh --with-e2e
docker compose ps --format '{{.Name}} {{.Status}}'       # -> (healthy)
```

Expected: `go test` prints `ok` for the root and `genui` packages; `/health`
prints `ok`; `/` and both metadata documents answer 200; `/mcp` without a
token answers 401; `--with-e2e` ends with `RESULT: PASSED`.

## What Works

- `go vet ./...` and `go test ./...` pass for both packages.
- `bash tests/run.sh --with-e2e` passed end to end on 2026-12-10: image
  39.7 MB, container healthy, and the genui, identity and admin drivers green.
- A local build serves `/health` (`ok`), `/` (200), the two OAuth metadata
  documents (200), `/login` (200) and `/admin` (303 to `/login`); `/mcp`
  without a token and `/api/genui/card` without a session both answer 401.
- `POST /slack/commands` answers 503 when `SLACK_SIGNING_SECRET` is unset,
  so the surface fails closed.
- Idle RSS was 29.0 MB on the local build, 30.8 MB in the container e2e run,
  and 33-41 MB on the deployed run in `docs/11-genui-host-delivery.md` — all
  inside the 64 MB AC-GEN-102 cap.
- The image carries the CA bundle, so the outbound Slack `response_url` POST
  works; the same defect is pinned by `tests/e2e/genui_e2e.py`.
- Compose tracks no host port, and `tests/unit/test_compose_no_host_ports.py`
  (AC-GEN-006/007) keeps it that way.
- Every tier has a runner and a CI job; `qc-gate` fails on a skipped tier.

## What Fails

- **The `scratch` image has no shell.** `fly ssh` cannot open a session; use
  `flyctl machine exec <id> "/genui superuser upsert ..."` (docs/12).
- **Integration skips on the GitHub runner.** The tenant tests need Go and a
  stock PocketBase binary at `~/.local/pb/pocketbase`; the job installs
  neither, so a green integration job does not mean tenant coverage.
- **`admin_e2e.py` is not in the CI e2e job.** It builds from source and needs
  Go; the job has Docker only, so the role-administration wire checks run in
  `bash tests/run.sh --with-e2e` on a host with Go.
- **`act push -j e2e` is unsafe on a host serving this stack.** Compose uses
  the directory name as the project, so `docker compose up -d --build`
  replaces live containers (AGENTS.md §6).

## Resolution

- Build locally with `go build` and run `tests/e2e/admin_e2e.py` for a fast
  wire check; `bash tests/run.sh --with-e2e` is the full gate (it passed on
  2026-12-10, including the identity and admin drivers).
- Keep one-off admin work on `flyctl machine exec`; do not add a shell to the
  image for it.
- Treat the integration job's skip as a known gap: run
  `pytest tests/integration` on a host with Go and
  `~/.local/pb/pocketbase` before citing tenant evidence.
- Provision Go in the e2e job before moving `admin_e2e.py` into CI; until
  then, the local runner is the gate.
- Never run unqualified `act push` or `act push -j e2e` on a live host.

## Verdict

**works** — The real architecture verifies: one Go binary, PocketBase
embedded, the route table above live, OAuth metadata and the bearer gate
answering as designed, a 39.7 MB `scratch` image with a CA bundle, 29-31 MB idle
RSS, and every tier wired to a runner and a CI job; `--with-e2e` passed end to
end. The recorded limits are operational: no shell in the image and two
CI-tier provisioning gaps that skip rather than pass.
