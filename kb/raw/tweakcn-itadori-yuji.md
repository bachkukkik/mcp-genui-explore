---
source_url: https://tweakcn.com/r/themes/cmmhf5f5t000604l10lbj1ml0
retrieved: 2026-12-12
kind: upstream-asset
ingested: 2026-12-12
sha256: 8528627660927893762417561d45cb40741b2588319b0999f42f3a69df3519c9
---

# tweakcn theme "Itadori Yuji" — source snapshot

The visual identity this repo adopts. Retrieved from the tweakcn registry
endpoint above, which returns a shadcn `registry:style` item whose
`cssVars` block holds three groups: `theme` (typography, radius,
tracking, shadows), `light`, and `dark`.

Public page:
https://tweakcn.com/themes/cmmhf5f5t000604l10lbj1ml0

The machine-readable copy is the repo's single theme input,
`theme/tokens.json`. `scripts/gen-theme.py` derives the served CSS and the
browser-inlined tokens from it, so this page is corroboration, not a
second source of truth.

## Why this theme

It ships plain CSS custom properties rather than a framework dependency,
so one token file can style the Go-rendered pages, the lit A2UI renderer
and the admin console at once. That is what makes "one brand across every
component" a single-file change.

## Semantic tokens — light

| Token | Value |
|-------|-------|
| background | oklch(0.9911 0 0) |
| foreground | oklch(0.1763 0.0140 258.3572) |
| card | oklch(1.0000 0 0) |
| card-foreground | oklch(0.1763 0.0140 258.3572) |
| popover | oklch(1.0000 0 0) |
| popover-foreground | oklch(0.1763 0.0140 258.3572) |
| primary | oklch(0.5882 0.2309 28.2936) |
| primary-foreground | oklch(1.0000 0 0) |
| secondary | oklch(0.3303 0.0753 267.1046) |
| secondary-foreground | oklch(1.0000 0 0) |
| muted | oklch(0.9674 0.0013 286.3752) |
| muted-foreground | oklch(0.5517 0.0138 285.9385) |
| accent | oklch(0.8342 0.0950 7.8239) |
| accent-foreground | oklch(0.3155 0.1064 18.1157) |
| destructive | oklch(0.3999 0.1641 29.2339) |
| destructive-foreground | oklch(1.0000 0 0) |
| border | oklch(0.9197 0.0040 286.3202) |
| input | oklch(0.9197 0.0040 286.3202) |
| ring | oklch(0.5882 0.2309 28.2936) |
| chart-1 | oklch(0.5882 0.2309 28.2936) |
| chart-2 | oklch(0.3303 0.0753 267.1046) |
| chart-3 | oklch(0.8342 0.0950 7.8239) |
| chart-4 | oklch(0.8948 0.0509 64.2066) |
| chart-5 | oklch(0.7118 0.0129 286.0665) |
| sidebar | oklch(1.0000 0 0) |
| sidebar-foreground | oklch(0.3703 0.0119 285.8054) |

## Semantic tokens — dark

| Token | Value |
|-------|-------|
| background | oklch(0.1645 0.0086 274.3354) |
| foreground | oklch(0.9911 0 0) |
| card | oklch(0.2145 0.0184 270.4182) |
| card-foreground | oklch(0.9911 0 0) |
| popover | oklch(0.2145 0.0184 270.4182) |
| popover-foreground | oklch(0.9911 0 0) |
| primary | oklch(0.6453 0.2404 27.3106) |
| primary-foreground | oklch(1.0000 0 0) |
| secondary | oklch(0.2604 0.0471 267.4902) |
| secondary-foreground | oklch(1.0000 0 0) |
| muted | oklch(0.2739 0.0055 286.0326) |
| muted-foreground | oklch(0.7118 0.0129 286.0665) |
| accent | oklch(0.6986 0.1954 14.1660) |
| accent-foreground | oklch(1.0000 0 0) |
| destructive | oklch(0.3958 0.1331 25.7230) |
| destructive-foreground | oklch(1.0000 0 0) |
| border | oklch(0.2739 0.0055 286.0326) |
| input | oklch(0.2739 0.0055 286.0326) |
| ring | oklch(0.6453 0.2404 27.3106) |
| chart-1 | oklch(0.6453 0.2404 27.3106) |
| chart-2 | oklch(0.3986 0.0946 266.8132) |
| chart-3 | oklch(0.7570 0.1485 11.9623) |
| chart-4 | oklch(0.7824 0.0829 60.0948) |
| chart-5 | oklch(0.4419 0.0146 285.7864) |
| sidebar | oklch(0.1645 0.0086 274.3354) |
| sidebar-foreground | oklch(0.7118 0.0129 286.0665) |

## Typography, radius, tracking

| Token | Value |
|-------|-------|
| font-sans | 'Inter', sans-serif |
| font-serif | 'Georgia', serif |
| font-mono | 'JetBrains Mono', monospace |
| radius | 0.75rem |
| spacing | 0.25rem |
| tracking-normal | -0.01em |
| letter-spacing (light) | -0.02em |
| letter-spacing (dark) | -0.01em |

Derived tracking steps, from `cssVars.theme`:

| Token | Value |
|-------|-------|
| tracking-tighter | calc(var(--tracking-normal) - 0.05em) |
| tracking-tight | calc(var(--tracking-normal) - 0.025em) |
| tracking-wide | calc(var(--tracking-normal) + 0.025em) |
| tracking-wider | calc(var(--tracking-normal) + 0.05em) |
| tracking-widest | calc(var(--tracking-normal) + 0.1em) |

## Shadows

Each shadow token is a comma-separated two-part shadow, too long to table
here at 80 columns; the exact strings are in `theme/tokens.json` under
`cssVars.light.shadow*` and `cssVars.dark.shadow*`. Light shadows are
built on `hsl(0 0% 0% / 0.10)` at `0.1` opacity, dark on the same colour
at `0.40`.
