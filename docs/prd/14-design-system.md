# PRD 14 — Design System (one brand, adaptive light and dark)

> Status: Draft
> Date: 2026-12-12
> Grounding: `kb/raw/tweakcn-itadori-yuji.md` (stage 2 source)
> Funnel: stage 4 (intent)

## Problem

The repo delivers six surfaces (MCP tools, A2UI surfaces, HTTP API, web
UI, admin console, Slack) and each was styled independently or not at
all. `app/pages.go` carries a single `pageStyle` constant built on
`system-ui` and `#a00`; `ui/src/main.ts` inherits the renderer's own
defaults. Nothing links them. A reader of this repository cannot tell it
is one product, and a cloner has no starting point for branding.

The doctrine claim this repo exists to demonstrate — "one GenUI, every
host" — is contradicted by its own appearance.

## Intent

One brand, defined once, applied everywhere, adaptive to the viewer's
light or dark preference.

1. **One token source.** A single file, `theme/tokens.json`, holds the
   theme. Everything else is generated from it or reads it at runtime.
   No component may define a colour literal of its own.
2. **Two generated artifacts, one run.** `scripts/gen-theme.py` emits
   `app/theme/tokens.css` for the Go-rendered pages and
   `ui/src/tokens.generated.ts` for the browser bundle. The second exists
   because an MCP App iframe cannot load sibling assets, so the tokens
   must be inlined into the single-file bundle.
3. **Adaptive by default, overridable on request.** With no stored
   choice, the OS preference decides via
   `@media (prefers-color-scheme: dark)`. A viewer may force light or
   dark; the choice persists in `localStorage` under `genui-theme` and is
   applied as `data-theme` on `<html>`.
4. **Same tokens in every surface.** Login, consent, link confirmation,
   the message page, the admin console, the web app shell, the card
   gallery and the A2UI card all resolve their colours, radius, fonts and
   shadows from the same custom properties.
5. **The theme is template data, not code.** Changing the brand is
   editing `theme/tokens.json` and re-running the generator.

## Non-goals

- No CSS framework, no Tailwind, no build-time CSS-in-JS.
- No component library. The repo stays dependency-light on purpose.
- No per-surface theme overrides. One brand means one palette.

## Constraints

- The generated CSS must stay under the repo's 20 KB per-file cap and
  the generated TS must stay within 10 percent of it, proving both came
  from one run.
- The generator must be deterministic and idempotent, and support a
  `--check` mode that fails when a committed artifact drifts. CI runs it.
- `GET /` must keep serving an element matching `a2ui-surface`;
  `tests/e2e/genui_e2e.py` asserts it (AC-GEN-101).

## Success criteria

| ID | Criterion | Verify |
|----|-----------|--------|
| AC-DS-001 | Running the generator twice produces byte-identical output | `_Verify: app/theme/theme_test.go::TestGeneratorIdempotent` |
| AC-DS-002 | `--check` exits non-zero when an artifact is stale | `_Verify: app/theme/theme_test.go::TestCheckDetectsDrift` |
| AC-DS-003 | The generated CSS declares `--primary` in `:root` and `.dark` | `_Verify: app/theme/theme_test.go::TestTokensCSSShape` |
| AC-DS-004 | A dark-mode fallback exists for viewers with no stored choice | `_Verify: app/theme/theme_test.go::TestPrefersColorSchemeFallback` |
| AC-DS-005 | The browser bundle's token copy is within 10 percent of the CSS | `_Verify: app/theme/theme_test.go::TestGeneratedArtifactsMatch` |
| AC-DS-006 | Every server-rendered page links `/theme.css` and carries the nav | `_Verify: app/layout_test.go::TestEveryPageUsesLayout` |
| AC-DS-007 | No page template retains the old inline `pageStyle` constant | `_Verify: app/layout_test.go::TestNoLegacyInlineStyle` |
| AC-DS-008 | `GET /theme.css` returns CSS, and `GET /` still has the surface | `_Verify: tests/e2e/theme_e2e.py::ac_ds_101` |
| AC-DS-009 | The generated CSS stays under the 20 KB per-file cap | `_Verify: scripts/audit-size.py` |

Tier note: `005`-range ids run in the Go unit tier (`go test ./...`), and
`_101` runs in the e2e tier against the built binary.

## Theme reference

Adopted: tweakcn "Itadori Yuji" (`cmmhf5f5t000604l10lbj1ml0`). Crimson
primary, indigo secondary, near-white and near-black neutrals, 0.75rem
radius, Inter with JetBrains Mono. Token values are tabulated in
`kb/raw/tweakcn-itadori-yuji.md`; the machine-readable copy is
`theme/tokens.json`.

## CI gate

`python3 scripts/gen-theme.py --check` runs in the `unit` job. A drift
between `theme/tokens.json` and either generated artifact fails the build.

## Assumptions

- `[ASSUMPTION]` The renderer inherits CSS custom properties through
  shadow DOM boundaries, so tokens defined on `:root` reach lit
  components without per-component plumbing. Lit does propagate
  custom properties; this is expected to hold, and AC-DS-008 checks the
  rendered page rather than trusting it.
- `[ASSUMPTION]` Inter and JetBrains Mono are not bundled. The theme
  names them; a host that lacks them falls back to the declared generic
  family. Bundling webfonts would break the single-file budget.

## Version history

| Version | Date | Change |
|---------|------|--------|
| 0.1.0 | 2026-12-12 | Initial: one token source, two generated artifacts, adaptive light and dark. |
