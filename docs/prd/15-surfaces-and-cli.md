# PRD 15 — Four Surfaces: CLI, MCP, HTTP API, Web UI

> Status: Draft
> Date: 2026-12-12
> Funnel: stage 4 (intent)

## Problem

The binary ships two surfaces well (MCP tools and A2UI card surfaces) and
two badly.

- **HTTP API.** Eleven endpoints exist across `app/webapi.go` and
  `app/admin.go`, and none is documented. A caller has to read Go source
  to discover a method, a path, a body shape or which role gates it.
- **CLI.** The binary has exactly one subcommand, `healthcheck`, added so
  the scratch image needs no shell for Docker and Fly probes. There is no
  way to inspect a card, check a role, or run a test tier from the
  binary.
- **Template.** The repo is a working application, not a template.
  `isTemplate` is false, the project name is hardcoded across the module
  path, image tag, Fly app, compose service and every doc, and there is
  no documented path from clone to a renamed project.

An exemplar of GenUI doctrine that cannot be driven from a terminal and
cannot be documented from its own binary is not an exemplar.

## Intent

### 1. The CLI is a first-class surface, built for agents

The binary gains a real command surface, in the same binary, with a
contract designed for machine callers rather than humans only:

| Rule | Behaviour |
|------|-----------|
| Streams | stdout carries data only; logs and progress go to stderr |
| `--json` | exactly one JSON object: `ok`, `data`, `error{code,message}` |
| `--plain` | tab-separated, no header, no ANSI |
| Colour | off when `NO_COLOR` is set or stdout is not a TTY |
| Exit codes | 0 ok, 1 runtime failure, 2 usage error, 3 auth failure |
| Mutation | `--dry-run` prints the intended request and calls nothing |
| Interaction | never prompts; accepts `--yes` for symmetry |
| Discovery | `capabilities --json` describes the whole tree |

Commands: `serve`, `healthcheck`, `doctor`, `card list|show|send`,
`roles ls|grant|revoke`, `api <method> <path>`, `test <tier>`,
`capabilities`, `template init`.

### 2. A specialized test CLI

`genui test <tier>` wraps the existing runners instead of reimplementing
them: `unit` runs the Python unit tier and the Go tests, `integration`
runs the Python integration tier, `e2e` runs the container drivers in the
documented order, `smoke` probes `/health`, and `all` runs unit then
integration then smoke. `--json` emits one record per tier with
`status`, `duration_ms` and a `failures` array. A failing tier must not
prevent the remaining tiers from running — one broken tier cannot hide
the rest.

### 3. The API is documented by the binary

`GET /api` serves a self-contained Swagger UI page that reads the OpenAPI
document, so every endpoint is browsable with its method, path, auth
requirement and one-line purpose. A client that sends
`Accept: application/json` gets the same rows as JSON instead.
`GET /api/openapi.json` serves an OpenAPI 3.1 document. All of it is
generated from one Go table, so the page and the spec cannot disagree. A
test-time dump writes `docs/api/openapi.json`, and CI fails if the
committed file differs from what the table produces.

### 4. The repo is a template

- `template.json` is the manifest: placeholders and an explicit list of
  files a rename may touch. The explicit list is the safety mechanism.
- `scripts/init-template.sh NEW_NAME [MODULE_PATH]` rewrites exactly
  those files, refuses a dirty tree and a malformed name, supports
  `--dry-run`, and must never touch `.credentials/`, `kb/raw/`,
  `tests/fixtures/` or `.git/`.
- `docs/TEMPLATE.md` is the five-minute cloner path.
- **The live deployment is not renamed.** Existing names remain the
  defaults; only the script renames.

## Non-goals

- No breaking change to the existing MCP tool names or the A2UI payload
  shape. Hosts in production depend on them.
- No new authentication scheme. `app/authn.go` and the OAuth 2.1 server
  stay as they are; the CLI reuses bearer tokens.
- No second HTTP framework. PocketBase's router serves everything.

## Success criteria

| ID | Criterion | Verify |
|----|-----------|--------|
| AC-CLI-001 | An unknown command exits 2 with a usage message | `_Verify: app/cli_test.go::TestUnknownCommandExitsUsage` |
| AC-CLI-002 | A runtime failure exits 1 and an auth failure exits 3 | `_Verify: app/cli_test.go::TestExitCodeMapping` |
| AC-CLI-003 | `--json` emits one object with `ok`, `data`, `error` | `_Verify: app/cli_test.go::TestJSONEnvelope` |
| AC-CLI-004 | `--plain` emits tab-separated output with no ANSI | `_Verify: app/cli_test.go::TestPlainOutput` |
| AC-CLI-005 | `--dry-run` performs no HTTP request | `_Verify: app/cli_test.go::TestDryRunMakesNoRequest` |
| AC-CLI-006 | `capabilities --json` parses and lists every subcommand | `_Verify: app/cli_test.go::TestCapabilitiesJSON` |
| AC-CLI-007 | `test --json` emits one record per tier, with failures | `_Verify: app/cli_test.go::TestTierRecords` |
| AC-CLI-008 | `genui healthcheck` exits 0 against a live server | `_Verify: tests/e2e/cli_e2e.py::ac_cli_101` |
| AC-API-001 | Every registered route appears in the API table | `_Verify: app/apidoc_test.go::TestTableCoversRoutes` |
| AC-API-002 | The embedded spec parses as OpenAPI 3.1 | `_Verify: app/apidoc_test.go::TestSpecParses` |
| AC-API-003 | The committed spec matches the table | `_Verify: app/apidoc_test.go::TestSpecMatchesCommitted` |
| AC-API-004 | `GET /api` and `/api/openapi.json` answer over HTTP | `_Verify: tests/e2e/apidoc_e2e.py::ac_api_101` |
| AC-TPL-001 | `template.json` parses and lists a non-empty file set | `_Verify: tests/unit/test_template_manifest.py::test_manifest` |
| AC-TPL-002 | The script refuses a dirty tree and a bad name | `_Verify: tests/unit/test_init_template.py::test_refusals` |
| AC-TPL-003 | `--dry-run` reports replacements and writes nothing | `_Verify: tests/unit/test_init_template.py::test_dry_run` |
| AC-TPL-004 | A dry run never lists a protected path | `_Verify: tests/unit/test_init_template.py::test_protected_paths` |

Tier note: the `00x` ids run in the unit tier — Go tests via
`go test ./...`, Python tests via `pytest tests/unit`. The `_10x` ids run
against a live binary in the e2e tier.

## Constraints

- `spf13/cobra` v1.10.2 is already in the module cache and `go.sum` as an
  indirect dependency. Promoting it to direct must not require network
  access or `go mod tidy`.
- Only the integrator edits `app/main.go`, so parallel work on surfaces
  cannot collide.
- Every new file obeys the 80-column and 20 KB caps.

## Assumptions

- `[ASSUMPTION]` Bearer-token auth is sufficient for the CLI's read
  commands, and `GENUI_TOKEN` is an acceptable carrier for it.
- `[ASSUMPTION]` A template consumer is willing to run one bash script
  rather than install a templating tool.

## Version history

| Version | Date | Change |
|---------|------|--------|
| 0.1.0 | 2026-12-12 | Initial: CLI contract, test CLI, API discovery, template manifest. |
| 0.1.1 | 2026-12-13 | `/api` serves Swagger UI over the OpenAPI document; JSON rows stay on `Accept: application/json`. |
