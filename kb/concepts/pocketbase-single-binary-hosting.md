---
title: PocketBase single-binary hosting
created: 2026-12-10
updated: 2026-12-10
type: concept
tags: [hosting, cost, architecture, decision]
sources: [raw/articles/2026-12-10-mcp-genui-hosting-evidence.md, raw/articles/2026-12-10-pockethost-pricing.md]
confidence: high
---

# PocketBase single-binary hosting

The deployment shape is one static binary: PocketBase compiled in as a Go
module, the app mounted on it, assets embedded. That shape is what lets the same
artifact run on four targets with no build matrix — and it is what rules one
target out.

## Why a framework, not a sidecar

PocketBase "can be used as a framework, extended in Go or JavaScript", and its
JS VM mirrors the Go APIs, so a JS → Go migration can be gradual. The Go path is
the sanctioned extension route; the alternatives are weighed in
[[pocketbase-extension-options]].

## Hosting matrix

| Target | What runs | Idle cost | Constraint |
|---|---|---|---|
| T1 local | one image via compose, `pb_data` in a volume | $0 | — |
| T2 self-host | same image under Dokploy on a VPS | VPS only | — |
| T3 Fly.io | same image, `shared-cpu-1x` 256 MB, auto-stop, 1 GB volume | $2.19 + $0.15/GB volume; inside the $5 Free allowance | 3 machines on the Free plan |
| T4 PocketHost | stock PocketBase tenant over REST; the app never runs there | per tenant, see [[pockethost]] | no custom binaries |

Fly prices as published 2026-12-10: $2.19/month for a started 256 MB
`shared-cpu-1x` machine, $3.69 at 512 MB, $0.15/GB/month for a stopped
machine's rootfs and for a volume; shared IPv4 + IPv6 and the first 10
single-hostname certs are free; egress $0.02/GB in NA/EU.
^[raw/articles/2026-12-10-mcp-genui-hosting-evidence.md]

## The cost rule that shapes the code

Idle is the default state of a personal GenUI server, so every target is chosen
to bill near zero when nobody is talking to it: auto-stop with
`min_machines_running = 0`, one machine, one volume, no managed database. The
corollary is the data tier's asymmetry — [[pockethost]] bills per instance, so
cost grows with tenants, while one self-hosted PocketBase process per tenant on
a box already paid for costs $0 extra.
^[raw/articles/2026-12-10-pockethost-pricing.md]

## Data mode follows from hosting

Two implementations behind one small interface: **embedded** (T1–T3, in-process
`pb_data`) and **remote** (T4, a PocketBase REST client pointed at a tenant).
The adapter is chosen by configuration, not by build tag, so moving a tenant off
PocketHost is a config change ([[pocketbase]]). Tenant isolation is keyed on
identity, never on client-supplied input — see [[mcp-authorization-server]].

## What stays unverified

- PocketHost documents PocketBase "0.23+"; this app embeds 0.40.6, so
  compatibility above the documented floor is untested by the source.
- No published fair-use ceiling backs PocketHost's "unmetered" bandwidth/CPU.

Related: [[pocketbase]], [[pockethost]], [[pocketbase-extension-options]],
[[mcp-authorization-server]]
