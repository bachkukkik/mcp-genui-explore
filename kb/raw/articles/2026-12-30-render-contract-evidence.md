---
---
source_url: https://github.com/bachkukkik/mcp-genui-explore/blob/main/docs/11-genui-host-delivery.md
ingested: 2026-12-30
sha256: dd459f959443e886eea91846a0055e0ebf28db9906dd3b1a1b43e914d95a14dc
---
---

# Render contract evidence: one envelope, many modalities (2026-12-30)

**Captured:** 2026-12-30. Owner request plus measurements taken on the
`mcp-genui-explore` checkout and on the sibling repositories it must serve.

## Owner request (verbatim intent)

The owner wants this repository to become a template other repositories can
stand on. It must not be geared to one modality; it must support many usage
forms. The driving use case: a person commands an agent harness from
claude.ai, the harness produces work, and claude.ai can view the rendered
HTML, image data and 3D scene renders the harness produces.

## Measurements

| Fact | Evidence |
|---|---|
| The bundle is one HTML file | `ui/dist/index.html` is 945,653 bytes; `ui/src/main.ts` is 20,303 bytes and imports `@modelcontextprotocol/ext-apps` 2.0.4, `@a2ui/lit` 0.17.0, `lit` 3.3.3 |
| The bundle draws two fixed card kinds | `ui/src/main.ts`: `const SURFACE_IDS = new Set(['genui_card', 'genui_mindlink']);` |
| Tools bind one app resource | `app/mcp.go`: `cardResourceURI = "a2ui://genui/card"`, `Meta: appMeta(genui.AppURI, "model")` |
| claude.ai flattens an embedded resource | `docs/11-genui-host-delivery.md`: "claude.ai flattens the `EmbeddedResource` into one text item ... and drops the resource item itself" |
| The fix was a second carrier | same doc: "Commit `26767fb` makes the server also send `structuredContent {a2ui: [...]}`" |
| claude.ai renders MCP Apps inline | same doc: "claude.ai renders apps in a sandbox at `<hash>.claudemcpcontent.com` with an inner frame", display modes `inline` and `fullscreen` |
| Open WebUI mounts the same app | same doc: "Open WebUI mounts the `ui://` app in a `srcdoc` iframe with `sandbox=\"allow-scripts\"`" |
| A sibling repo cannot vendor this bundle | `vanilla-open-design/scripts/audit-size.py`: "a per-file 20 KB cap, ratcheted by a size baseline" |
| A sibling repo already carries MCP Apps | `/app/venv` holds `mcp` 2.3.0 with `mcp/server/apps.py`: `EXTENSION_ID = "io.modelcontextprotocol/ui"`, `APP_MIME_TYPE = "text/html;profile=mcp-app"` |
| The sibling connector is text and images only | `vanilla-open-design/docs/146-chat-app-connector.md`: `workspace_read` "returns text or an image"; PRD 60 scope: "Not in this version: ... interactive in-chat UI" |

## What this settles

- Two repositories need the same viewer behaviour and cannot share one
  bundle: a 945 KB Vite build cannot pass a 20 KB per-file cap.
- The shareable part is therefore the wire contract, not the bytes: one
  versioned envelope that names a `kind` and carries `data`, read in one
  documented order from the three carriers a host may deliver.
- This repository stays the reference implementation (Go server, Vite bundle,
  A2UI adapter); a consumer may implement the same contract with no build step.

## What this leaves open

- Whether claude.ai accepts an iframe `src` on the connector's own origin under
  the app's declared `frameDomains`. Not tested here.
- Whether tool-result video and audio play inline on claude.ai. Not tested here.
- An interactive 3D adapter (drag and zoom a GLB). Needs a WebGL library in the
  bundle; deferred until a consumer asks for it.
