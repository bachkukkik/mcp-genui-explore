# docs/ — Empirical Status Index

> Funnel stage 6 catalog (see *Document Funnel* in `AGENTS.md`). One row per
> `docs/NN-slug.md`. **Maintained via the `coding-agents-docs-guideline` skill** —
> the same skill invocation that writes or updates a doc updates its row here.
>
> Scope: this file indexes the **empirical layer only**.
> - Intent (`docs/prd/`) is indexed by [PRD.md](../PRD.md#quick-reference) — do
>   not duplicate it here.
> - Gaps (`docs/gaps/`) are transient and self-listing — see
>   [docs/gaps/README.md](gaps/README.md).
> - Knowledge (`kb/`) has its own llm-wiki catalog — see
>   [kb/index.md](../kb/index.md).

## Status Docs

| # | Topic | Verdict | Updated | Covers | PRD | Gaps |
|---|-------|---------|---------|--------|-----|------|
| 01 | [Service Architecture](01-service-architecture.md) | works | 2026-12-10 | `app/` (Go + PocketBase), `ui/`, `Dockerfile`, `docker-compose.yml`, `fly.toml`, `tests/{unit,integration,e2e}`, `.github/workflows/ci.yml` | [01-build-philosophy](prd/01-build-philosophy.md), [02-build-spec](prd/02-build-spec.md) | — |
| 02 | [AGENTS.md Context Budget](02-agents-md-context-budget.md) | works | 2026-12-10 | `AGENTS.md`, `tests/unit/test_agents_md_{budget,lifecycle}.py`, harness entry-point symlinks | — | — |
| 03 | [Output-Medium Doctrine](03-output-medium-doctrine.md) | works | 2026-12-10 | `AGENTS.md` §7, `docs/prd/03-output-medium-doctrine.md`, `kb/{raw/articles,concepts}/`, `tests/unit/test_output_medium_doctrine.py` | [03-output-medium-doctrine](prd/03-output-medium-doctrine.md) | — |
| 04 | [gen-env Script](04-gen-env-script.md) | works | 2026-10-03 | `scripts/gen-env.py`, `tests/unit/test_gen_env.py`, `.env.example` | [04-gen-env-script](prd/04-gen-env-script.md) | — |
| 06 | [Quality Controls](06-quality-controls.md) | works | 2026-10-14 | `.github/workflows/{ci,sources-readonly}.yml`, `tests/unit/test_quality_controls.py`, `.github/{pull_request_template.md,dependabot.yml,CODEOWNERS}`, `SECURITY.md`, main-branch ruleset | [06-quality-controls](prd/06-quality-controls.md) | [06-quality-controls](gaps/06-quality-controls.md) |
| 07 | [PR-Agent Live Run](08-pr-agent-live-run.md) | works | 2026-11-04 | `.github/workflows/pr-agent.yml`, `.pr_agent.toml`, `tests/unit/test_pr_agent_workflow.py`, GitHub vars/secrets `PR_AGENT_*`/`OPENAI_*`, Cloudflare zone bachkukkik.com | [07-pr-agent-optional](prd/07-pr-agent-optional.md) | — |
| 09 | [Char-per-Line Audit](09-char-per-line-audit.md) | works | 2026-11-16 | `scripts/audit-chars.py`, `tests/unit/test_audit_chars.py`, `docs/**/*.md`, `README.md`, `AGENTS.md` | [09-char-per-line-audit](prd/09-char-per-line-audit.md) | — |
| 10 | [File-Size Audit](10-file-size-audit.md) | works | 2026-11-16 | `scripts/audit-size.py`, `tests/unit/test_audit_size.py`, `git ls-files` scope | [10-file-size-audit](prd/10-file-size-audit.md) | — |
| 11 | [GenUI Host Delivery](11-genui-host-delivery.md) | stale | 2026-12-10 | `app/main.go`, `app/slack.go`, `ui/src/main.ts`, `tests/e2e/genui_e2e.py`, Dokploy stack `genui` | [02-build-spec](prd/02-build-spec.md) | — |
| 12 | [Identity Across Hosts](12-identity-hosts.md) | partial | 2026-12-12 | `app/{oauth,identity,identity_guard,identity_store,link_store,login,slack,admin}.go`, `tests/e2e/{identity_e2e.py,rbac_checks.py,admin_e2e.py}`, `tests/integration/test_tenant_isolation.py`, Dokploy stack `genui`, Fly app `mcp-genui-explorer` (torn down 2026-12-12) | [08-identity-rbac](prd/08-identity-rbac.md), [02-build-spec](prd/02-build-spec.md) | — |
| 13 | [Card Instances](13-card-instances.md) | works | 2026-12-12 | `app/{data,store,webapi,events,mcp,slack}.go`, `app/genui/`, `ui/src/main.ts`, `tests/e2e/instances_e2e.py`, `tests/integration/test_state_upgrade.py`, Dokploy stack `genui` | [02-build-spec](prd/02-build-spec.md) | — |
| 14 | [Design System](14-design-system.md) | works | 2026-12-12 | `theme/tokens.json`, `scripts/gen-theme.py`, `app/theme/{theme.go,tokens.css}`, `ui/src/{tokens.generated.ts,theme.ts}`, `app/layout.go`, `tests/unit/test_gen_theme.py` | [14-design-system](prd/14-design-system.md) | — |
| 15 | [Surfaces and CLI](15-surfaces-and-cli.md) | works | 2026-12-12 | `app/cli*.go`, `app/apidoc.go`, `docs/api/openapi.json`, `app/main.go`, `template.json`, `scripts/init-template.sh`, `docs/TEMPLATE.md`, `tests/unit/test_{template_manifest,init_template}.py` | [15-surfaces-and-cli](prd/15-surfaces-and-cli.md) | — |
| 16 | [htmx Inspirations](16-htmx-inspirations.md) | works | 2026-12-12 | `app/{live.js,admin_live.go,admin_search.go,admin_view.go}`, `app/layout.go`, `kb/raw/htmx-patterns.md`, `app/{layout_test.go,admin_search_test.go}` | [16-htmx-inspirations](prd/16-htmx-inspirations.md) | — |
| 17 | [Auth and API Surfaces](17-auth-and-api-surfaces.md) | works | 2026-12-13 | `app/{identity_store,identity_test,apidoc,apidoc_test,swaggerui}.go`, `app/swaggerui.html`, `ui/src/{main.ts,optimistic.ts}`, `ui/swagger.mjs`, `ui/package.json`, `Dockerfile`, `docs/api/openapi.json` | [11-role-admin](prd/11-role-admin.md), [15-surfaces-and-cli](prd/15-surfaces-and-cli.md) | — |
| 18 | [Request Economy](18-request-economy.md) | works | 2026-12-14 | `ui/src/{main.ts,optimistic.ts}`, `app/{identity_store,identity_test}.go`, `app/{mcp,store,webapi,main}.go`, `app/genui/blockkit.go` | [18-request-economy](prd/18-request-economy.md) | — |
| 19 | [Render Contract](19-render-contract.md) | works | 2026-12-30 | `docs/api/render-contract.schema.json`, `app/genui/render.go`, `app/render.go`, `ui/src/render/*.ts`, `ui/src/main.ts`, `tests/fixtures/render-cases/`, `tests/e2e/render_cases_e2e.py`, `app/render_test.go`, `tests/unit/test_render_contract.py` | [19-render-contract](prd/19-render-contract.md) | — |

**Verdict vocabulary** — copy the net verdict from the doc's own *Verdict*
section:

| Verdict | Meaning |
|---------|---------|
| `works` | Verified end to end; no known failures |
| `partial` | Some paths verified, some fail — *What Fails* section is non-empty |
| `broken` | Primary path fails; do not build on it until resolved |
| `stale` | Last verification predates a change to the code it covers — re-verify before citing |

## Rules

1. **Every `docs/NN-*.md` has exactly one row.** A doc with no row is invisible
   to the next agent; a row with no doc is a lie. Both are defects.
2. **`NN` is unique and shared across the funnel.** `docs/NN-slug.md`,
   `docs/prd/NN-*.md`, and `docs/gaps/NN-*.md` reuse the same number for the same
   topic, so an agent can walk intent → gap → reality by number alone.
3. **`Updated` is the last *verification* date**, not the last text edit.
   Editing prose does not refresh it; re-running the verification commands does.
4. **A `stale` or `broken` verdict is a required read** before touching the code it
   covers — that is the point of this file.
