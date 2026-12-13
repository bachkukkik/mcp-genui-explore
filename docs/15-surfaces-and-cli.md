# 15 — Surfaces and CLI

## What

Four first-class surfaces over one binary: MCP tools, A2UI card surfaces,
a documented HTTP API, a command-line interface built for agents, and a
template manifest that turns the repository into a starting point.

## Why

Two of the four surfaces were undelivered. Eleven HTTP endpoints existed
with no documentation, so a caller had to read Go source. The binary had
exactly one subcommand, `healthcheck`, added so the scratch image needs
no shell for a container probe. The project name was hardcoded across the
module path, image tag, Fly app, compose service and every document, with
no documented path from clone to a renamed project.

An exemplar that cannot be driven from a terminal and cannot describe
itself is not an exemplar.

## How

### The CLI contract

`app/cli.go` holds the cobra tree and `app/cli_output.go` holds the
output rules. Both are designed for machine callers.

| Rule | Behaviour |
|------|-----------|
| Streams | stdout is data; logs and diagnostics go to stderr |
| `--json` | one object: `ok`, `data`, `error{code,message}` |
| `--plain` | tab-separated, no header, no ANSI |
| Colour | off for `NO_COLOR` or a non-TTY stdout |
| Exit codes | 0 ok, 1 runtime, 2 usage, 3 auth |
| Mutation | `--dry-run` prints the intent and calls nothing |
| Interaction | never prompts; accepts `--yes` |
| Discovery | `capabilities --json` describes the tree |

### The entry point

PocketBase parses `os.Args` itself, so the CLI hands it argv through
`pocketbaseArgv`, which names `serve` when cobra has already eaten the
subcommand. The PocketBase commands the CLI does not reimplement —
`superuser` and `migrate`, which the test harness and deploy playbook call
directly — pass through untouched.

```go
serveApp = runServer
os.Exit(runCLI(os.Args[1:]))
```

### The API documenting itself

`app/apidoc.go` holds one table of 38 operations over 31 paths, grouped
`genui`, `admin`, `auth` and `ops`, each with an auth class. Both outputs
render from that table:

| Route | Output |
|-------|--------|
| `GET /api` | Swagger UI page reading the OpenAPI document, or JSON on `Accept: application/json` |
| `GET /api/openapi.json` | OpenAPI 3.1, 16424 bytes |

A test-time dump writes `docs/api/openapi.json`, and a drift test fails
when the committed file differs from what the table produces.

### The template

| Path | Role |
|------|------|
| `template.json` | Placeholders plus an explicit 25-path file list |
| `scripts/init-template.sh` | Renames exactly those paths |
| `docs/TEMPLATE.md` | The five-minute cloner path |

The explicit file list is the safety mechanism. The script refuses a
dirty tree, rejects a name outside `[a-z0-9-]{3,40}` with exit 2, and
refuses any manifest entry under `.credentials/`, `kb/raw/`,
`tests/fixtures/` or `.git/` with exit 3.

## Verification

```bash
cd app && go build -o /tmp/genui .
/tmp/genui capabilities --json | python3 -m json.tool | head
/tmp/genui bogus; echo "exit=$?"                      # 2
cd app && go test ./... -run 'APIDoc|Table|Spec' -v
python3 scripts/gen-theme.py --check
bash tests/run.sh
```

Live probes, with the server on `127.0.0.1:18111`:

```bash
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:18111/health    # 200
curl -s -o /dev/null -w '%{http_code} %{size_download}\n' \
  http://127.0.0.1:18111/api/openapi.json                                # 200 16424
GENUI_HEALTH_URL=http://127.0.0.1:18111/health /tmp/genui healthcheck
echo "exit=$?"                                                           # 0
/tmp/genui doctor --json --base-url http://127.0.0.1:18111               # ok true
```

## What Works

- All nine subcommands appear in `capabilities --json`, and an unknown
  command exits 2.
- `healthcheck` keeps the container contract: exit 0 against a healthy
  server, 1 against a dead port, and the Dockerfile form works on 8090.
- A bare `genui --http=... --dir=...` still starts the server through the
  argv shim, and `superuser upsert` still runs, which is what the
  integration tier depends on.
- `GET /api` negotiates: JSON on the accept header, the Swagger UI page
  otherwise.
- The OpenAPI document validates against the redocly linter with zero
  errors, and the drift gate fires when the committed file is edited.
- The rename script reports 25 files and 44 replacements in a dry run and
  writes nothing; a full run in a scratch copy produces a project that
  builds and vets.

## What Fails

- **`card list` lists apps, not instances.** There is no list-instances
  route, so inventing one in the CLI would have been dishonest.
- **`api` exits 0 on any HTTP response.** The status code is the data, so
  a 404 is a successful call that reports a 404.
- **`doctor` reads `--base-url` only.** It ignores `GENUI_HEALTH_URL`, so
  pointing it at the probe URL silently checks the default port instead.
- **A bare `go build` serves the placeholder UI.** The `a2ui-surface`
  element appears only with the Docker-built bundle.

## Resolution

- Add a list-instances route to the API before extending `card list`, and
  document it in the same table so the drift gate covers it.
- Parse the status line when scripting `api`; the stderr line carries it,
  and exit 0 deliberately means "the call completed".
- Pass `--base-url` to `doctor` explicitly rather than relying on the
  environment variable the health probe uses.
- Build through the image for a realistic `/`, as the Dockerfile does.

## Verdict

Works: the CLI is machine-first and honest about failure modes, the API
documents itself from one table that a test keeps truthful, and the
template renames a working project rather than a stub.
