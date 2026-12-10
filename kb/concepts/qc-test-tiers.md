---
title: QC Test Tiers
created: 2026-10-14
updated: 2026-12-10
type: concept
tags: [ops, data-model]
sources: []
confidence: high
---

# QC Test Tiers

The repo's own verified test architecture: `tests/run.sh`,
`.github/workflows/ci.yml` and `PRD.md` § *Global Test Suite Structure*. Three
tiers, and the test-ID hundreds digit names the tier — unit `AC-GEN-0NN`,
e2e `AC-GEN-1NN`, integration `AC-GEN-2NN`. Every PRD success criterion carries
an inline `_Verify:` annotation pointing at the file plus its ID.

## The three tiers

| Tier | Where | Runner | CI job |
|------|-------|--------|--------|
| Unit | `tests/unit/`, `app/*_test.go` | pytest + `go test ./...` | `unit` |
| E2E | `tests/e2e/` | Python drivers | `e2e` |
| Integration | `tests/integration/` | pytest | `integration` |

- **Unit** covers pure logic with no transport: the PRD/`AGENTS.md` asserts,
  the three audit scripts, config and markdown parsing, request signing, and
  the handler tests that sit beside the Go code. `go test ./...` runs the whole
  `app` module on purpose, so the Slack signing tests are not skipped.
- **Integration** covers cross-process and persistence behaviour. Its tenant
  harness starts a stock PocketBase binary; the tier is hermetic, so
  `INTEGRATION_NEEDS_OPT_IN=0` and a routine run cannot touch live state.
- **E2E** is three Python drivers — `genui_e2e.py`, `identity_e2e.py`,
  `admin_e2e.py` — run against the built image or a locally started binary on
  `:18090`. They speak real JSON-RPC, run the OAuth 2.1 flows
  ([[mcp-authorization-server]]), assert role denials, and post signed Slack
  requests ([[genui-multi-host-delivery]]). There are no bats scripts.

`bash tests/run.sh` runs unit + Go + integration; `--with-e2e` adds the drivers.
E2E runs directly, never under `act`.

## Aggregate gate (unchanged)

The chain `unit → integration → e2e` via `needs:` has a gate-design
consequence: a failed upstream job *skips* downstream jobs, and GitHub
required-check semantics treat `skipped` as passing. A red unit tier therefore
shows green downstream checks. The fix is the `qc-gate` job — `if: always()`,
five `needs:` (unit, integration, e2e, secret-scan, doctrine), failing unless
every result is `success`; it alone carries the required check.

## Skips are visible, not silent

A green run is not proof every tier ran. Read the SKIPPED lines:

- No Go toolchain and no Docker: the Go tier prints SKIPPED and the runner
  still exits 0.
- The CI integration runner installs neither Go nor a stock PocketBase binary,
  so the tenant tests **skip** rather than pass there.
- E2E splits by need: `admin_e2e.py` needs only Go; the two container drivers
  need Docker.

This is the same trap class as `skipped` = passing: an unrunnable check reads
as a passing one unless the report names it.

Related: [[quality-controls]], [[github-merge-gates]],
[[genui-multi-host-delivery]], [[mcp-authorization-server]]
