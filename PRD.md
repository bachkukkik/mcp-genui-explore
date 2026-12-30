# mcp-genui-explore — Product Requirements Document

> Version: 0.7.1
> Date: 2026-12-14
> Status: **Draft** — exploration charter, not a shipping contract
> Knowledge Base: `kb/`

---

## Repo Identity

This repository is the **real deployment repository** — the codebase the engineering team builds, tests, and ships to production.

**Brand:** mcp-genui-explore. Tagline: One GenUI, every host, near-zero
idle cost.

## Funnel Position

This PRD set is **stage 4** of the Document Funnel defined in `AGENTS.md`. It is
grounded in `kb/` (stage 3) and compared against the codebase in `docs/gaps/`
(stage 5). Any claim here with no `kb/` page behind it carries `[ASSUMPTION]` or is
dropped. Verified behaviour is never recorded here — it goes to `docs/NN-slug.md`.

## Source-of-Truth Doctrine

Three sources feed this PRD set. When they conflict, this doctrine resolves:

1. **KB wins on semantics and behaviour.** When the KB (`kb/`) and any PRD disagree on *what* something means or *how* a flow behaves, the KB is authoritative.
2. **Repo artifacts win on literal values.** For *literal* values — config values, port numbers, version strings — the repo's own files are the source of truth.
3. **Top-level PRD > detail PRD.** When this file and a `docs/prd/*.md` disagree, this file wins.

## Quick Reference

| # | Topic | Document | Status |
|---|-------|----------|--------|
| 01 | Build Philosophy | [docs/prd/01-build-philosophy.md](docs/prd/01-build-philosophy.md) | Draft |
| 02 | Build Spec | [docs/prd/02-build-spec.md](docs/prd/02-build-spec.md) | Draft |
| 08 | Identity & RBAC | [docs/prd/08-identity-rbac.md](docs/prd/08-identity-rbac.md) | Draft |
| 03 | Output-Medium Doctrine | [docs/prd/03-output-medium-doctrine.md](docs/prd/03-output-medium-doctrine.md) | Accepted |
| 04 | Gen-Env Script | [docs/prd/04-gen-env-script.md](docs/prd/04-gen-env-script.md) | Accepted |
| 05 | STE Audit | [docs/prd/05-ste-audit.md](docs/prd/05-ste-audit.md) | Accepted |
| 06 | Quality Controls | [docs/prd/06-quality-controls.md](docs/prd/06-quality-controls.md) | Accepted |
| 07 | PR-Agent (optional) | [docs/prd/07-pr-agent-optional.md](docs/prd/07-pr-agent-optional.md) | Accepted |
| 09 | Char-Per-Line Audit | [docs/prd/09-char-per-line-audit.md](docs/prd/09-char-per-line-audit.md) | Accepted |
| 10 | File-Size Audit | [docs/prd/10-file-size-audit.md](docs/prd/10-file-size-audit.md) | Accepted |
| 11 | Role Administration | [docs/prd/11-role-admin.md](docs/prd/11-role-admin.md) | Draft |
| 14 | Design System | [docs/prd/14-design-system.md](docs/prd/14-design-system.md) | Draft |
| 15 | Surfaces & CLI | [docs/prd/15-surfaces-and-cli.md](docs/prd/15-surfaces-and-cli.md) | Draft |
| 16 | htmx Inspirations | [docs/prd/16-htmx-inspirations.md](docs/prd/16-htmx-inspirations.md) | Draft |
| 18 | Request Economy | [docs/prd/18-request-economy.md](docs/prd/18-request-economy.md) | Draft |
| 19 | Render Contract | [docs/prd/19-render-contract.md](docs/prd/19-render-contract.md) | Draft |

## Verification Policy

Every PRD topic must satisfy:

1. **Context** — clear problem statement, target users, constraints.
2. **Success criteria** — SMART metrics.
3. **Test mapping** — every SC carries an inline `_Verify:` annotation pointing to the test file + test ID.
4. **CI/CD gate** — no PR merges with a red test.
5. **Source attribution** — links to KB concept pages.
6. **Assumption flagging** — `[ASSUMPTION]` markers for unverified claims.
7. **Confidence rating** — high, medium, or low.

### Global Test Suite Structure

| Tier | Directory | Runner | CI Job | ID range | Covers |
|------|-----------|--------|--------|----------|--------|
| Unit + Component | `tests/unit/`, `app/*_test.go` | pytest + `go test` | `unit` | `AC-GEN-0NN` | Pure logic, no transport |
| E2E | `tests/e2e/` | `python3` drivers | `e2e` | `AC-GEN-1NN` | Full flows against the built image or binary |
| Integration | `tests/integration/` | pytest | `integration` | `AC-GEN-2NN` | Cross-process / persistence |

**Test ID convention:** `AC-<DOMAIN>-NNN` (e.g., `AC-GEN-001`). The hundreds digit
encodes the tier, per the table above.

**CI gate:** All CI jobs must pass before merge. No PR merges with a red test.

## Version History

| Version | Date | Changes |
|---------|------|---------|
| 0.1.0 | 2026-01-01 | Template created. |
| 0.2.0 | 2026-09-02 | Test tiers made executable; ID ranges encode the tier. |
| 0.2.1 | 2026-12-10 | Project identity set to mcp-genui-explorer; PRD 01 (build philosophy) and PRD 02 (build spec) replace the example topic. |
| 0.3.0 | 2026-12-10 | PRD 08 (identity & RBAC): per-surface identity, the built-in OAuth 2.1 authorization server for MCP hosts, one `authorize()` gate, Slack account binding, and removal of the `?key=` token fallback. |
| 0.4.0 | 2026-12-10 | PRD 11 (role administration): an admin-only `/admin` console, `/api/admin` JSON API and `set_user_roles` MCP tool, all writing roles through one guarded path. |
| 0.5.0 | 2026-12-10 | Template conversion: the Python demo service is removed; the test tiers name the Go binary, the Vite UI and the Python e2e drivers; PRD 02 literals (port, test files) match the code. |
| 0.5.1 | 2026-12-12 | Repository renamed to mcp-genui-explore (module path, image tag, docs). Live hostnames and the Fly app name keep the old name. |
| 0.5.2 | 2026-12-12 | Fly app torn down; fly.toml now targets the mcp-genui-explore app (undeployed); docs mark the Fly host as historical. |
| 0.6.0 | 2026-12-12 | Per-card instances replace the single shared counter: each shown card keeps its own state, a card can attach to an existing instance, a mind-link card moves both halves in one update, and the own web page follows its card over a live stream (PRD 02 AC-GEN-060..064, 160..166; docs/13). |
| 0.6.1 | 2026-12-12 | Admin console and API can set a user password (PRD 11 AC-GEN-054, 154): setting another user's password signs that user out; an admin keeps their own session unless they ask to sign out. |
| 0.7.0 | 2026-12-12 | Doctrine showcase: PRD 14 (one design system, adaptive light and dark, generated from a single token source), PRD 15 (CLI, API discovery and template as first-class surfaces), PRD 16 (htmx patterns recorded as inspiration, two adopted). |
| 0.7.1 | 2026-12-14 | PRD 18 (request economy): local-vs-shared action policy, a 150 ms coalescing window capped at 100 steps, `bump` excluded, and the gated-app catalogue loaded once at boot. |
