---
title: Design token pipeline
created: 2026-12-12
updated: 2026-12-12
type: concept
tags: [theming, architecture, genui]
sources: [raw/tweakcn-itadori-yuji.md]
confidence: high
---

# Design token pipeline

One hand-edited token file generates every theme artifact the product
ships, so six rendering surfaces look like one product and a rebrand is
one file.

## Why it exists

This repo renders through six surfaces — the five server pages, the admin
console, the bundled browser UI, the card gallery and the A2UI card
inside a host iframe. Before this pipeline each carried its own
appearance, and the embedded card could not reach a stylesheet URL at all,
because an MCP App iframe is opaque-origin and cannot load sibling
assets. See [[genui-multi-host-delivery]] for which surface renders what.

## Shape

| Path | Role |
|------|------|
| `theme/tokens.json` | the only hand-edited input |
| `scripts/gen-theme.py` | generates both artifacts, `--check` guard |
| `app/theme/tokens.css` | served at `GET /theme.css` |
| `ui/src/tokens.generated.ts` | inlined into the single-file bundle |

Two artifacts exist for one reason: a URL works on server pages and
vanishes in the bundle. The generator writes the same CSS twice in one
invocation, and a test asserts the two outputs stay within ten percent of
each other so a partial regeneration is caught.

The token set itself is the tweakcn entry described in [[tweakcn]].

## Dark mode is two keys

The generated sheet keys dark twice: a `.dark` block and a
`@media (prefers-color-scheme: dark)` block scoped to
`:root:not([data-theme="light"])`. Setting `data-theme="dark"` alone
therefore no-ops on a light-preference machine; the attribute and the
class are written together, before first paint, from a short inline
script so a stored dark choice does not flash light.

## The gate

`--check` regenerates in memory and diffs the tracked artifacts, exiting
non-zero on any difference. Idempotency is asserted separately, because a
generator that is not idempotent makes `--check` unusable. The failure
this prevents is silent: a stale artifact renders the old brand and looks
perfectly healthy.

## Consequences

Components consume roles — `--background`, `--primary`, `--border`,
`--radius`, `--font-sans` — never values. A grep over Go and TypeScript
source for hex, `oklch(` or `rgb(` returns nothing, so a strict rebrand
cannot ship one panel that ignores it.

Webfonts are named but not shipped: the theme declares Inter and
JetBrains Mono and falls back to the declared generic family, because a
bundled webfont would consume the single-file budget.

## Related

- [[genui-multi-host-delivery]] — the surfaces this pipeline unifies
- [[a2ui]] — the payload rendered inside the iframe
- [[tweakcn]] — the theme this repo adopted
- Empirical record: `docs/14-design-system.md`
