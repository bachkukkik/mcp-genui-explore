---
source_url: https://pockethost.io/pricing
ingested: 2026-12-10
sha256: d38b18b01406c47a4d5847fb4e35d8d74f288fd734f511fdc56684ff53637360
---

## Scope

PocketHost's published prices for a hosted PocketBase instance, read
2026-12-10 from <https://pockethost.io/pricing>. PRD 02 uses these figures for
the phase-2 data tier (T4). The app binary never runs there: PocketHost runs
stock PocketBase plus `pb_hooks` only, as
`raw/articles/2026-12-10-mcp-genui-hosting-evidence.md` records.

## Prices

| Plan | Price | Terms |
|---|---|---|
| Monthly | $9.99 per instance per month | each paid instance adds 10 GB of shared storage |
| Annual | $59.99 per instance per year | about $5.00 per instance per month, billed yearly |
| Lifetime | $149.99 per instance, one time | no recurring charge |
| Loyalty bonus | up to 5 extra instances | no storage of their own; count only while a paid instance exists |
| Bandwidth and CPU | unmetered | fair use |

## What this settles

- One tenant on the data tier costs $9.99 per month, $59.99 per year (about
  $5.00 per month), or $149.99 once for a lifetime instance.
- A paid instance carries 10 GB of shared storage; a bonus instance adds none.
- Five bonus instances take one paid instance to six, so the effective rate
  falls to about $1.67 per instance per month at that ceiling.
- The plan is priced per instance, so cost scales with tenant count. A
  self-hosted alternative is one PocketBase process per tenant on the same
  box, at $0 marginal cost.
- Unmetered bandwidth and CPU hold under fair use only; no ceiling is
  published on this page.

## Provenance notes

Figures are the published USD prices on 2026-12-10; the page carried no
separate quote beyond the plan terms above. The effective $1.67 figure holds
at one paid instance plus five bonus instances, and a bonus instance stops
counting when no paid instance exists.
