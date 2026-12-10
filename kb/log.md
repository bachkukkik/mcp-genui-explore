# KB Action Log

> Append-only. Maintained by the `llm-wiki` skill — one line per ingest, page
> create/update, query filing, or archive action. Rotate past 500 entries.
> Format: `YYYY-MM-DD | <action> | <path(s)> | <note>`

| Date | Action | Path(s) | Note |
|------|--------|---------|------|
| 2026-09-16 | ingest | raw/articles/codegraph-mcp-code-intelligence.md | CodeGraph v1.6.0 evidence: MCP surface, per-harness wiring, telemetry, .codegraph/ policy, alternatives |
| 2026-09-16 | create | entities/codegraph.md, concepts/agent-code-graph-search.md, comparisons/codegraph-vs-graphify.md | Layer-2 pages for the codegraph-as-primary-graph-search adoption; coexistence verdict vs graphify |
| 2026-09-16 | archive | raw/articles/codegraph-mcp-code-intelligence.md → _archive/raw/articles/codegraph-mcp-code-intelligence.md | v1 misstated the default MCP surface as 8 listed tools; superseded |
| 2026-09-16 | ingest | raw/articles/codegraph-mcp-code-intelligence.md | Corrected v2: one-tool-by-default MCP surface + CODEGRAPH_MCP_TOOLS (verified via live tools/list handshake) |
| 2026-09-16 | update | entities/codegraph.md, comparisons/codegraph-vs-graphify.md | Fix "8 MCP tools" claim per live verification |
| 2026-10-03 | ingest | raw/articles/karpathy-output-medium-escalation.md | Karpathy output-medium escalation: ladder prose → ASD-STE100 → diagram → HTML → explainer video; meta-thesis large/custom/discardable artifacts; body sha256 verified 21961aa8… |
| 2026-10-03 | create | concepts/output-medium-escalation.md | Layer-2 concept: ladder, meta-thesis, code-first render→parse constraint, six principles and how escalation extends the first four |
| 2026-10-03 | ingest | raw/articles/karpathy-guidelines-skill.md | Vendored karpathy-guidelines skill (four principles) ingested as the primary source; body sha256 6e22cc54… round-trip verified |
| 2026-10-03 | create | concepts/karpathy-coding-guidelines.md | Layer-2 concept: the four guidelines, their relation to output-medium-escalation, repo bindings (funnel stage-5 writer, Standing Order §1); upgrades the six-principles claim from [ASSUMPTION] to grounded |
| 2026-10-14 | ingest | raw/articles/quality-controls-audit-dossier.md | QC audit dossier: verified current-state inventory + 3 control-track research summaries + 14-repo MIT/Apache peer survey (first-hand gh api, all read-only); body sha256 85b5289d… |
| 2026-10-14 | create | concepts/quality-controls.md, concepts/github-merge-gates.md, concepts/actions-hardening.md, concepts/scanning-without-advanced-security.md, concepts/qc-test-tiers.md | Layer-2 pages: codification doctrine (80/20 rule-based), solo-enforceable merge gates, 4 workflow-hygiene rules, free scanning layering, test-tier architecture + skipped-checks trap |
| 2026-12-10 | ingest | raw/articles/2026-12-10-mcp-identity-evidence.md | Identity + auth evidence for per-surface login: claude.ai connector auth modes (DCR, CIMD, static headers), 401-first sign-in, redirect URIs, query-token prohibition, MCP 2025-06-18 resource-server requirements (PRM, AS metadata, DCR, audience), Open WebUI OAuth 2.1 per-user tokens, Slack team/user id carrying and account binding; body sha256 e325ae4d… |
| 2026-12-10 | ingest | raw/articles/2026-12-10-mcp-genui-hosting-evidence.md | Hosting + UI-surface evidence for mcp-genui-explorer: PocketHost binary policy and pb_hooks-only extension, PocketBase Go framework, Fly.io prices, Go MCP SDK, MCP Apps delivery, Open WebUI 0.13 / claude.ai hosts, A2UI v1.0, unofficial Rust SDK; body sha256 d4a90cbe… |
| 2026-12-10 | ingest | raw/articles/2026-12-10-pockethost-pricing.md | PocketHost per-instance prices for the PRD 02 data tier: $9.99/mo, $59.99/yr, $149.99 lifetime, 10 GB shared storage per paid instance, up to 5 storage-less bonus instances, unmetered bandwidth/CPU at fair use; body sha256 d38b18b0… |
