# 19 — Render Contract: one envelope, many modalities

**Domain:** A versioned wire contract (`genui/1`) that lets any MCP server
deliver HTML, an image, video or audio, a 3D scene preview, Markdown or an
A2UI surface to any MCP Apps host (claude.ai, Open WebUI, this repo's own web
UI) through one `ui://` app and one tool-result shape.
**Canonical tests:** `app/render_test.go` (AC-GEN-301–AC-GEN-305),
`tests/e2e/render_cases_e2e.py` (AC-GEN-306–AC-GEN-308),
`tests/unit/test_render_contract.py` (AC-GEN-309)
**KB grounding:** `kb/raw/articles/2026-12-30-render-contract-evidence.md`,
`kb/concepts/genui-multi-host-delivery.md`
**Source history:** new domain (2026-12-30, `feat/render-contract`)
**Architecture docs:** [docs/19](../19-render-contract.md),
[docs/11](../11-genui-host-delivery.md)

## 1. Summary

The template is not about one modality. Its reusable part is the contract
between a server and the viewer app: a server names a `kind` and carries
`data`; the app draws it. This domain fixes that contract, ships the
reference viewer adapter set, and records it as a schema other repositories
validate against.

## 2. Background & Context

- **Owner decision (2026-12-30).** This repository becomes a template other
  repositories stand on. It must not be geared to one modality.
- **Why a contract and not a shared bundle.** The bundle is one 945 KB HTML
  file; a consumer repo with a 20 KB per-file cap cannot vendor it. Two
  implementations can share one wire contract. Grounding:
  `kb/raw/articles/2026-12-30-render-contract-evidence.md`
- **Why `structuredContent` leads.** claude.ai flattens an embedded resource
  into text and drops the resource item (`docs/11`). A host may deliver the
  payload in any of three carriers, so the app reads them in one fixed order.
- **One bundle.** The viewer is the same HTML as the card app, under a second
  `ui://` URI. No second build, no second handshake.

## 3. The contract

### 3.1 Envelope

A tool bound to the viewer returns, in `structuredContent`:

```json
{"genui": 1, "kind": "html", "title": "optional", "data": {}}
```

- `genui` is the integer `1`. Any other value is unknown, not an error to
  interpret.
- `kind` is one of `a2ui`, `html`, `image`, `media`, `model`, `markdown`.
- `title` is optional, a string of at most 200 characters.
- `data` is an object whose shape depends on `kind` (3.2).

Reading order in the app: `structuredContent`; else a `content` item of type
`resource` whose `resource.text` parses as an envelope; else a `content` item
of type `text` whose `text` parses as an envelope. A payload that is none of
these is treated as today's card payload (an `a2ui` value), so the existing
card tools keep working unchanged.

### 3.2 Kinds

| Kind | `data` | Drawn as |
|---|---|---|
| `a2ui` | the object the card tools send today (`a2ui`, optional `patch`) | the A2UI surface |
| `html` | `html` (string) or `src` (URL); optional `height` 60–2000, default 420 | a sandboxed iframe (`allow-scripts` only), `srcdoc` or `src` |
| `image` | `src` (URL or `data:image/…`); optional `alt`, `fit` (`contain` or `cover`) | an `img` |
| `media` | `src`, `type` (`video` or `audio`); optional `poster` | a `video` or `audio` element, controls on, no autoplay |
| `model` | `previews` (1–12 of `{src, label?}`); optional `download` (`{href, label?, bytes?}`), `facts` (string to string, number or boolean) | a labelled gallery, a facts table, a download link |
| `markdown` | `markdown` (string, at most 100,000 characters) | rendered Markdown; raw HTML in it is shown as text |

### 3.3 URL policy

Every `src`, `poster` and `href` must be an `https:` URL, a `data:image/…`
URL, or `http:` on `localhost`. Anything else is invalid data. A server that
serves its own files declares its public host in the resource's
`_meta.ui.csp` (`connectDomains`, `resourceDomains`, `frameDomains`).

### 3.4 Failure display

An unknown `genui`, an unknown `kind` or invalid `data` draws an inline error
card that names the field. The app never draws a blank frame for a payload it
received.

## 4. Success Criteria

- **SC-render-1** — `docs/api/render-contract.schema.json` is one JSON Schema
  (draft 2020-12) for the envelope and every kind's `data`, the title bound
  and the URL policy. Every file in `tests/fixtures/render-cases/valid/`
  validates; every file in `invalid/` fails. _Verify:_ `AC-GEN-301` in
  `app/render_test.go`.
- **SC-render-2** — `genui.Envelope(kind, data)` returns the envelope map and
  rejects an unknown kind and nil data; `genui.ViewerResult` returns a tool
  result carrying the envelope in `structuredContent` and
  `_meta.ui.resourceUri = "ui://genui/viewer"`. _Verify:_ `AC-GEN-302`.
- **SC-render-3** — `show_render(kind, data, title?)` is listed, requires the
  viewer role, binds `ui://genui/viewer`, enumerates the six kinds in its
  input schema, and refuses an `html.src`, `image.src`, `media.src` or
  `model` URL whose origin is not this server's public origin. _Verify:_
  `AC-GEN-303`.
- **SC-render-4** — `resources/list` includes `ui://genui/viewer` with mime
  `text/html;profile=mcp-app`, and its bytes equal the card app's.
  _Verify:_ `AC-GEN-304`.
- **SC-render-5** — Given an envelope in each of the three carriers, the app
  draws the same DOM; given today's card payload, it draws the card. An
  unknown kind or invalid `data` draws an error card naming the field.
  _Verify:_ `AC-GEN-305` (Go, helper) and `AC-GEN-306` (bundle, headless
  Chromium through the host-bridge message path).
- **SC-render-6** — Safety: the html iframe has `sandbox` with
  `allow-scripts` and without `allow-same-origin` and
  `allow-top-navigation`; a `javascript:` or `data:text/html` URL draws the
  error card; Markdown HTML is shown as text; media never autoplays.
  _Verify:_ `AC-GEN-307`.
- **SC-render-7** — Each kind has at least one valid and one invalid case in
  `tests/fixtures/render-cases/`, and the fixtures are the single input of
  AC-GEN-301 and AC-GEN-306. _Verify:_ `AC-GEN-308`.
- **SC-render-8** — `docs/TEMPLATE.md` gains an *Add a modality* section that
  names the two places a new kind touches (the schema and one adapter file)
  and the command that re-runs the cases. _Verify:_ `AC-GEN-309`.

## 5. Test Mapping

| Expected behavior | Test file | Test id(s) |
|---|---|---|
| Schema validates the cases | `app/render_test.go` | AC-GEN-301 |
| Go helpers | `app/render_test.go` | AC-GEN-302 |
| `show_render` | `app/render_test.go` | AC-GEN-303 |
| Viewer resource | `app/render_test.go` | AC-GEN-304 |
| Envelope helpers, legacy payload | `app/render_test.go` | AC-GEN-305 |
| Bundle draws each kind | `tests/e2e/render_cases_e2e.py` | AC-GEN-306, AC-GEN-307 |
| Case inventory | `tests/e2e/render_cases_e2e.py` | AC-GEN-308 |
| Template documentation | `tests/unit/test_render_contract.py` | AC-GEN-309 |

**AC id allocation:** this PRD owns **AC-GEN-301–AC-GEN-309**.

## CI/CD Gate

Tier: **unit** (`ci.yml`): Go tests and `tests/unit`. `render_cases_e2e.py`
runs in the container driver tier and is skipped when no built bundle is
present.

## 6. Scope & Exclusions

- **Not in this version:** an interactive 3D adapter (drag and zoom a GLB);
  it needs a WebGL library in the bundle and waits for a consumer. A chart
  kind: A2UI's basic catalog already draws text, lists and tables.
- **No new npm dependency.** The adapters use the packages the bundle already
  imports.
- **Not a vendorable library.** A consumer implements the contract; it does
  not import this bundle
  (`kb/raw/articles/2026-12-30-render-contract-evidence.md`).
- **Live host proof of `html.src`, `media` and `model` on claude.ai** is a
  consumer's measurement, recorded there; this repo proves the bundle in
  headless Chromium.

## 7. Changelog (traceability)

- **2026-12-30** — New domain. Grounded in
  `kb/raw/articles/2026-12-30-render-contract-evidence.md`; the divergence is
  [gap 19](../gaps/19-render-contract.md).
