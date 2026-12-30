# 19 — The bundle draws two card kinds; no contract lets another repository render its own modality

**Kind:** `kb ↔ prd` and `prd ↔ code`
**Status:** resolved
**Opened:** 2026-12-30
**PRD:** [docs/prd/19-render-contract.md](../prd/19-render-contract.md)
**Grounding:** `kb/raw/articles/2026-12-30-render-contract-evidence.md`

## Observed divergence

| Side | Source | Claim |
|------|--------|-------|
| A (owner, kb) | `kb/raw/articles/2026-12-30-render-contract-evidence.md` | The repo is a template for other repositories and must not be geared to one modality; the driving case needs rendered HTML, images and 3D scene renders on claude.ai |
| B (code) | `ui/src/main.ts` | `const SURFACE_IDS = new Set(['genui_card', 'genui_mindlink']);` — two fixed A2UI kinds |
| C (code) | `app/mcp.go` | Every UI tool binds `genui.AppURI`; no tool returns a payload for another modality |
| D (prd) | `docs/prd/02-build-spec.md` | Specifies the two cards; no requirement names a viewer contract |

## Evidence

Measured 2026-12-30; quotes and sizes are in the grounding file.

- `ui/dist/index.html` is 945,653 bytes. `vanilla-open-design` caps a
  tracked file at 20 KB (`scripts/audit-size.py`), so that consumer cannot
  vendor the bundle.
- `vanilla-open-design`'s connector SDK (`mcp` 2.3.0) already ships
  `mcp.server.apps`, so a consumer can implement the same wire contract with
  no build step.
- `docs/11-genui-host-delivery.md` records that claude.ai delivers a tool
  result as flattened text and drops the resource item; the app therefore
  needs one reading order for three carriers.

## Impact

Every consumer of the template either re-implements a viewer with no shared
shape, or is limited to the two A2UI cards. A chat app cannot show a
consumer's rendered HTML, media or 3D previews through this design.

## Resolution

PRD edit + code change with test: `docs/prd/19-render-contract.md` fixes the
envelope `genui/1` and six kinds; the code adds the schema, the Go helpers,
the `show_render` tool, the viewer resource and the adapters
(AC-GEN-301–AC-GEN-309).
