# Using this repository as a template

One binary, one image, one deployment. This page is the cloner path: from
"Use this template" to a running copy under your own name.

`template.json` is the manifest. It holds the placeholder values and the
exact list of files a rename may rewrite. Nothing outside that list is
touched.

## 1. Create your copy

- GitHub: press **Use this template**, then **Create a new repository**.
- CLI:

```bash
gh repo create my-app --template bachkukkik/mcp-genui-explore
```

Then clone your copy and enter it:

```bash
git clone <your-url> && cd my-app
```

## 2. Delete the project history

The repo records one real deployment. Drop that record before you rename:

- `docs/12-identity-hosts.md`
- `docs/13-card-instances.md`

Both describe what worked and what failed on the original host. They are
free to delete. Keep `docs/01` to `docs/11`: they describe the system, not
the deployment.

Leave `kb/` and `docs/prd/` alone unless you know why you edit them.
`kb/raw/` is add-only by design.

## 3. Rename the placeholders

```bash
scripts/init-template.sh my-app --dry-run    # the plan, no writes
scripts/init-template.sh my-app github.com/you/my-app
```

The second command asks for a y/N answer. Add `--yes` to skip the prompt.
The module path argument is optional and defaults to `example.com/my-app`.

| Placeholder | Default | Becomes |
|---|---|---|
| `MODULE_PATH` | the origin module path | your module path |
| `PROJECT_NAME` | `mcp-genui-explore` | `NEW_NAME` |
| `IMAGE_NAME` | `genui-explorer` | `NEW_NAME` |
| `FLY_APP` | `mcp-genui-explore` | `NEW_NAME` |

Rules the script enforces:

- `NEW_NAME` matches `[a-z0-9-]+` and is 3 to 40 characters long.
- The working tree must be clean, or you pass `--force`.
- `.credentials/`, `kb/raw/`, `tests/fixtures/` and `.git/` are never
  rewritten. The script fails if the manifest ever lists one.
- A second run refuses. The manifest keeps the old defaults on purpose,
  and the first run leaves the tree dirty. Commit the rename before you
  run again.
- A listed file that you deleted is skipped with a note.

The script does not rename `AGENTS.md` or `kb/`. Those pages describe the
doctrine and the origin project, so they keep their wording.

## 4. Change the theme

`theme/tokens.json` is the only place a colour or a font lives.

```bash
python3 scripts/gen-theme.py          # writes the two derived files
python3 scripts/gen-theme.py --check  # CI gate: fails on drift
```

Do not edit `app/theme/tokens.css` or `ui/src/tokens.generated.ts` by
hand. The script owns them, and `--check` fails when they drift.

## 5. Regenerate the API spec

The route table under `app/` is the source of truth for the HTTP API.
When this version ships the spec, a test-time dump writes
`docs/api/openapi.json`, and CI fails when the committed file differs from
a fresh dump. Never hand-edit that JSON.

```bash
(cd app && go test ./...)
```

If `docs/api/openapi.json` is absent in your checkout, the spec is not in
this version yet. Read `app/` for the routes it serves.

## 6. Verify

```bash
bash -n scripts/init-template.sh
bash tests/run.sh
python3 scripts/audit-chars.py
python3 scripts/audit-size.py
python3 scripts/gen-theme.py --check
```

## 7. Run it

```bash
docker compose up -d --build
docker compose exec genui /genui healthcheck
```

Fly.io uses the same image. Set `PUBLIC_BASE_URL` to the app URL, then:

```bash
fly secrets set MCP_BEARER_TOKEN=...
fly deploy
```

Never commit a secret. Use `fly secrets`, the deployment environment, or
the gitignored `.credentials/` directory.

## 8. Add a modality

Add its `data` shape to `docs/api/render-contract.schema.json` (and the
embedded copy in `app/genui/render_contract.schema.json`), add its kind to
the `RenderKinds` list in `app/genui/render.go`, and add one adapter file
under `ui/src/render/` that exports a render function receiving the
container and data. Register it in `ui/src/render/index.ts` by updating
`KINDS`, `validateData` and `ADAPTERS`.

Re-run the render contract cases:

```bash
python3 tests/e2e/render_cases_e2e.py
(cd app && go test -run 'TestRender|TestShowRender|TestViewer' ./...)
```

Set `GENUI_E2E_PYTHON` or `GENUI_E2E_CHROMIUM` to override the default
interpreter and Chromium paths those cases use.
