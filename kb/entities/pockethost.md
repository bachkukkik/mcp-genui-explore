---
title: PocketHost
created: 2026-12-10
updated: 2026-12-10
type: entity
tags: [hosting, cost, integration]
sources: [raw/articles/2026-12-10-mcp-genui-hosting-evidence.md, raw/articles/2026-12-10-pockethost-pricing.md]
confidence: high
---

# PocketHost

Managed PocketBase hosting (pockethost.io) — this project's phase-2 **data tier
(T4)**, and deliberately not an app host.

## What it will and will not run

- Custom PocketBase binaries: **not supported**, "due to security concerns".
- Custom backend code: `pb_hooks` only; custom binaries and custom Node.js
  backends were "in development" as of 2026-12-10.
- Runtime: PocketBase "0.23+" is supported.

So a Go binary that *is* a PocketBase extension cannot be deployed there. What
PocketHost offers this repo is a stock tenant reached over its REST API, with
the app staying on the [[pocketbase-single-binary-hosting]] targets T2/T3.
^[raw/articles/2026-12-10-mcp-genui-hosting-evidence.md]

## Prices (2026-12-10)

| Plan | Price | Terms |
|---|---|---|
| Monthly | $9.99 per instance / month | +10 GB shared storage per paid instance |
| Annual | $59.99 per instance / year | about $5.00 per instance / month |
| Lifetime | $149.99 per instance, once | no recurring charge |
| Loyalty bonus | up to 5 extra instances | no storage of their own; count only while a paid instance exists |
| Bandwidth / CPU | unmetered | fair use, no published ceiling |

^[raw/articles/2026-12-10-pockethost-pricing.md]

The arithmetic that matters: one paid instance plus five bonus instances is six
tenants for $9.99/month, about **$1.67 per instance** — but a bonus instance
stops counting the moment the paid one lapses, so the discount is not a plan.

## Shape of the decision

Per-instance pricing means cost scales linearly with tenants, while the
self-hosted alternative is one PocketBase process per tenant on a box already
paid for ([[pocketbase]]). PocketHost therefore buys *operations* — backups,
upgrades, process supervision — not capacity. At one or two tenants that trade
is cheap; at six it is still about $1.67 per tenant, which is hard to beat with
labour.

## Open questions

- Whether 0.40.6 — this app's embedded version ([[pocketbase]]) — is compatible
  with the tenant's own build; the FAQ documents only a 0.23+ floor.
- No source states a fair-use limit for the "unmetered" CPU/bandwidth claim.

Related: [[pocketbase-single-binary-hosting]], [[pocketbase]],
[[pocketbase-extension-options]]
