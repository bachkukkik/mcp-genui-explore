---
title: tweakcn
created: 2026-12-12
updated: 2026-12-12
type: entity
tags: [integration, theming]
sources: [raw/tweakcn-itadori-yuji.md]
confidence: high
---

# tweakcn

A theme generator that exports a shadcn `registry:style` item as plain CSS
custom properties. This repo adopts its "Itadori Yuji" theme.

## What it produces

A registry item whose `cssVars` block carries three groups — `theme` for
typography, radius, tracking and shadows, and `light` and `dark` for the
colour roles. Because the output is custom properties rather than a
framework dependency, one token file can style Go-rendered pages and a
bundled TypeScript UI at once, which is what makes a single-source theme
possible. The pipeline that consumes it is [[design-token-pipeline]].

## The adopted theme

| Property | Value |
|----------|-------|
| Primary | `oklch(0.5882 0.2309 28.2936)` light |
| Primary | `oklch(0.6453 0.2404 27.3106)` dark |
| Secondary | indigo, `oklch(0.3303 0.0753 267.1046)` light |
| Radius | `0.75rem` |
| Sans / mono | Inter / JetBrains Mono |
| Light bg / fg | `oklch(0.9911 0 0)` / `oklch(0.1763 0.0140 258.3572)` |

Full values, both palettes, are tabulated in `raw/tweakcn-itadori-yuji.md`;
the machine-readable copy is `theme/tokens.json`.

## Constraints it imposes

- Values are single unbreakable strings, so a column-length audit must
  exclude the token file rather than wrap them.
- Fonts are named, not shipped. A host without Inter renders the declared
  fallback, which is acceptable for this repo's size budget.
- Adopting a different tweakcn theme is editing one JSON file and
  re-running the generator, with `--check` proving no artifact is stale.

## Related

- [[design-token-pipeline]] — the generator and gates around these tokens
- [[genui-multi-host-delivery]] — the surfaces the theme reaches
