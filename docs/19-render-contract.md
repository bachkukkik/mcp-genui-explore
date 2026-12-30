# 19 — Render Contract

## What

`genui/1` is a versioned wire contract: a tool names a `kind` and carries
`data`, and one viewer app draws it. The same bundle draws six kinds for
claude.ai, Open WebUI and the repo's own web UI. Intent:
[PRD 19](prd/19-render-contract.md).

## Why

- The repo is a template; its reusable part is the contract, not one
  modality.
- The bundle is one 955 KB HTML file. A consumer with a 20 KB per-file cap
  cannot vendor it, so consumers implement the contract in their own stack.
- claude.ai flattens an embedded resource into text
  ([docs/11](11-genui-host-delivery.md)), so the app reads three carriers in
  one fixed order.

## How

### Envelope

A tool bound to the viewer returns
`{"genui": 1, "kind": "...", "title": "...", "data": {...}}` in
`structuredContent`. The app reads `structuredContent`, else a resource item
whose text parses as an envelope, else a text item that does, else treats
the payload as a card payload.

| Kind | `data` | Drawn as |
|---|---|---|
| `a2ui` | today's card object | A2UI surface |
| `html` | `html` or `src`, `height` 60–2000 | iframe, `sandbox="allow-scripts"` |
| `image` | `src`, `alt`, `fit` | `img` |
| `media` | `src`, `type`, `poster` | `video` or `audio`, controls, no autoplay |
| `model` | `previews`, `download`, `facts` | labelled gallery, facts table, link |
| `markdown` | `markdown`, at most 100,000 characters | Markdown, raw HTML shown as text |

### URL policy

`https:`, `data:image/…`, or `http:` on `localhost`. `data:image/svg+xml` is
allowed only in `image.src` and `model` previews, where it lands in an
`img`; it is refused for `html.src`, `media.src`, `media.poster` and a
download `href`.

### Server

| Piece | Place | Detail |
|---|---|---|
| Schema | `docs/api/render-contract.schema.json` | draft 2020-12, 4.5 KB |
| Embedded copy | `app/genui/render_contract.schema.json` | byte-identical, asserted by AC-GEN-301 |
| Helpers | `app/genui/render.go` | `Envelope`, `ValidateEnvelope`, `ViewerResult`, `ParseEnvelope` |
| Tool | `app/render.go` | `show_render(kind, data, title?)`, viewer role, fail closed |
| Resource | `ui://genui/viewer` | same HTML bytes as the card app; `text/html;profile=mcp-app` |
| Adapters | `ui/src/render/*.ts` | one file per kind, registry in `index.ts` |

The tool refuses a URL whose origin is not the server's **configured**
public origin (`PUBLIC_BASE_URL`). With none configured it refuses every
URL field and still serves inline `html` and `markdown`. Origins compare by
lower-cased scheme, host and effective port (443 for `https`, 80 for `http`).
The resource's `_meta.ui.csp` names the public host only when one is set.

### Adding a kind

[docs/TEMPLATE.md](TEMPLATE.md) section 8 lists the four touch points: the
schema, the Go `RenderKinds` list, the adapter file with its registry rows,
and a valid plus an invalid case under `tests/fixtures/render-cases/`.

## Verification

```bash
(cd app && go vet ./... && go test -count=1 ./...)   # AC-GEN-301..305
(cd ui && npm run typecheck && npm run build)        # writes ui/dist/index.html
python3 tests/e2e/render_cases_e2e.py                # AC-GEN-306..308
python3 -m pytest tests/unit -q                      # AC-GEN-309
python3 scripts/audit-size.py
python3 scripts/audit-chars.py
```

`render_cases_e2e.py` loads the built bundle in headless Chromium and feeds
every case through the host-bridge message path. It prints one `SKIPPED`
line and exits 0 when the bundle or a browser is missing. It defaults to
`/opt/camoufox/venv/bin/python` and `/usr/bin/chromium`; override with
`GENUI_E2E_PYTHON` and `GENUI_E2E_CHROMIUM`. The over-long Markdown case is
generated in a temporary directory, because it cannot pass the size cap.

Measured 2026-12-30 on commit `770ea07`: Go tests pass in three packages
(five render tests); the bundle test passes 29 checks with six valid and ten
invalid tracked cases; `tests/unit` passes 65; the audits pass, the largest
tracked file being `ui/src/main.ts` at 20,442 bytes.

## What Works

- All six kinds draw in the built bundle, from each of the three carriers.
- A legacy card payload still draws the A2UI card; the card tools' wire
  behaviour is unchanged.
- The iframe carries `sandbox="allow-scripts"` and nothing else; a
  `javascript:` or `data:text/html` URL draws the error card; Markdown raw
  HTML is shown as text; media has controls and no autoplay.
- `show_render` fails closed without a viewer role and refuses a foreign
  origin, a `Host` header trick, and URLs altogether without a configured
  base.
- No npm dependency was added; `jsonschema-go` moved from indirect to direct
  in `go.mod`.

## What Fails

- **No host measurement:** `html.src`, `media` and `model` were not run on
  claude.ai or Open WebUI; only headless Chromium proves the bundle.
- **`ui/dist/index.html` is not tracked.** It is built in the Docker build;
  a clean clone has no bundle until `npm run build`.
- **`ui/src/main.ts` is 38 bytes under the cap.** The next addition must move
  code out or split the file.
- **No interactive 3D:** `model` is a gallery of stills, by decision.

## Resolution

- Record a host run in a consumer's `docs/`, or here once a deployment
  carries the viewer.
- Run `npm run build` before the bundle test; CI skips visibly without it.
- Add new behaviour in `ui/src/render/`, not in `main.ts`.
- Open an issue when a consumer needs a WebGL adapter.

## Verdict

works — the contract, the schema, the tool, the shared viewer and the
adapters pass Go, pytest and headless-Chromium checks; live host delivery of
the URL-bearing kinds is unmeasured.
