# PRD 01 — Build Philosophy

> Funnel stage 4 (intent). Grounded in the stage-2 source
> `kb/raw/articles/2026-12-10-mcp-genui-hosting-evidence.md`. No layer-2 `kb/`
> page exists yet — the `llm-wiki` synthesis pass has not run — so facts cite
> the raw file inline, and anything it does not state is `[ASSUMPTION]`-marked
> (funnel rule 2).

## Context

`mcp-genui-explorer` explores generative UI: interface a model composes at
request time, instead of interface a developer compiles ahead of time. The
exploration renders the same generated UI for real in four places — Open WebUI,
claude.ai, Slack, and our own web UI — so the claim "this format travels" is
tested against hosts that exist, not against a diagram.

Constraints that shape every decision below:

- **Solo operator.** One person builds, deploys and pays. No on-call rota and
  no managed-platform budget.
- **Near-zero idle cost.** The project may sit idle for weeks. Idle must cost
  about nothing, not "$25 because the host requires a running instance".
- **Real hosts, no mocks.** A surface counts as proven only when a human sees
  the UI in the real host.
- **One artifact.** Every extra runtime (Node, Postgres, Redis) is one more
  thing to pay for, patch and fail.

## Decision rule

Every choice is judged on three numbers, in this order: dollars per month at
idle, dollars per month with one active tenant, and count of moving processes.
A tie on cost goes to the option with fewer processes. A tie on processes goes
to the option the raw source already grounds.

## Principles

**P1 — Cheapest first.**
Every choice is judged by $/month at idle and at one tenant; idle should cost
~nothing.
_Why:_ the project is an exploration with no revenue, so a stack that costs
money while nobody uses it dies. Fly's stopped-machine billing ($0.15/GB/month
of rootfs only) and its $5 Free plan put "idle is nearly free" within reach.

**P2 — One binary, one file.**
The product is one Go binary that embeds PocketBase; data is SQLite in
`pb_data`; no Postgres, no Redis, no Node sidecar; web assets are embedded with
`go:embed`.
_Why:_ one process and one file are what make P1 true and P6 possible. Every
external service adds a monthly line item and a failure mode. PocketBase is
designed to be extended in Go, so this is the sanctioned shape, not a hack.

**P3 — Clear split.**
PocketBase owns auth and data, plus realtime and file storage. The app owns A2UI
generation and protocol adapters. App data lives only in PocketBase
collections.
_Why:_ one owner per concern means no second source of truth for identity or
records. It also keeps business data out of the app's own tables, so the data
layer can move to a hosted PocketBase (P6) without a migration.

**P4 — One UI format.**
A2UI v1.0 is the single authoring format. Adapters translate it per surface:
an MCP App for claude.ai and Open WebUI (a `ui://` HTML resource with the A2UI
renderer bundled inside), Slack Block Kit for Slack [ASSUMPTION: Slack cannot
host MCP App iframes — to verify], and the same renderer for our own web UI.
Degrade path when a surface cannot draw A2UI: Markdown plus Mermaid or
Vega-Lite.
_Why:_ authoring once and translating outward is the only way to compare
surfaces meaningfully. With one authoring path per surface, a difference in
output cannot be attributed to the host.

**P5 — Portable core.**
A2UI generation and mapping is a pure JSON-in/JSON-out transform, pinned by
language-neutral JSON fixture tests, so it could be ported to PocketBase
`pb_hooks` JavaScript later.
_Why:_ PocketHost runs `pb_hooks` and nothing else, so a portable core keeps
that hosting option open. JSON fixtures survive the port; a Go test that asserts
on Go structs does not.

**P6 — Same artifact everywhere.**
One container image runs on Dokploy and Fly. PocketHost runs stock PocketBase as
a tenant data layer; the app reaches it over the PocketBase REST API (remote
data mode, verified locally against two stock tenants).
_Why:_ "works on my host" is not a deployment story. One image removes the
per-host Dockerfile drift that eats a solo operator's time. PocketHost cannot
run custom binaries, so it is used only where its contract allows — as data.

**P7 — Real builds over paper.**
Each surface is proven in the real host, and the result is recorded in a
`docs/NN-*.md` verdict doc.
_Why:_ the premise of the project is "does GenUI actually render here?". A
result from a real host is evidence; a paragraph about a host is not.

## Rejected alternatives

| Alternative | Why rejected |
|---|---|
| `pb_hooks`-only (JS inside PocketBase) | Runs on PocketHost, but the runtime is weak: goja, no npm, no long-running server. Kept as a phase-2 port target (P5), not as the build. |
| Stock PocketBase + Rust sidecar | Two processes, an extra network hop, and only an unofficial Rust REST SDK. Contradicts P1 and P2. |

## Success criteria

- **SC-phil-1** — Every principle (P1–P7) states a rule plus a `_Why:_` line,
  and the rejected-alternatives table names both the `pb_hooks`-only and the
  Rust-sidecar option with a reason.
  _Verify:_ `tests/unit/test_genui_docs.py` (AC-GEN-001), planned — not yet
  written.

- **SC-phil-2** — Every fact this document relies on is carried by the stage-2
  source `kb/raw/articles/2026-12-10-mcp-genui-hosting-evidence.md`, whose body
  sha256 matches its frontmatter.
  _Verify:_ `tests/unit/test_genui_docs.py` (AC-GEN-002), planned.

- **SC-phil-3** — Claims the raw source does not state carry `[ASSUMPTION]`,
  and the document cites no ephemeral scratch path as evidence.
  _Verify:_ `tests/unit/test_genui_docs.py` (AC-GEN-003), planned.

## Test Mapping

| Expected behavior | Test file | Test IDs |
|---|---|---|
| P1–P7 each carry a rule and a why; rejected table names both options | `tests/unit/test_genui_docs.py` | AC-GEN-001 |
| Raw source present in `kb/raw/`, body sha256 matches frontmatter | `tests/unit/test_genui_docs.py` | AC-GEN-002 |
| Unstated claims flagged; no ephemeral path cited | `tests/unit/test_genui_docs.py` | AC-GEN-003 |

The tests above are **planned, not yet written**, so PRD 01's Success Criteria
remain unverified and this topic stays Draft. Until they exist, the document
audits named under *CI/CD Gate* guard this file.

## Assumptions

- [ASSUMPTION] Slack cannot host MCP App iframes, so Slack needs a Block Kit
  translator (P4). No source in the raw file states Slack's MCP Apps support
  either way; verify against Slack's platform docs before building S4.
- [ASSUMPTION] A JSON fixture suite is enough to pin the A2UI transform for a
  later JavaScript port (P5). Fixture coverage, not language, is the risk.
- [ASSUMPTION] "Idle costs about nothing" holds only when the Fly machine is
  stopped. An always-on 256 MB machine is $2.19/month — inside the Free plan,
  but not zero.

## Confidence

**Medium** — the hosting constraints (PocketHost binaries, PocketBase Go
extension, Fly prices) are grounded in the raw source. The principle set is this
repo's synthesis of those constraints; P4's Slack path and P5's portability are
inference.

## Source Attribution

- Raw source — `kb/raw/articles/2026-12-10-mcp-genui-hosting-evidence.md`
  (`source_url: https://pockethost.io/docs/custom-binaries`, ingested
  2026-12-10). One table row per claim, each row carrying its own URL.
- Layer-2 page — none yet. The `llm-wiki` pass over `./kb/` is pending, so this
  topic cites stage 2 directly and is `[ASSUMPTION]`-marked where that is thin.

## CI/CD Gate

The three ACs join the **unit** job once written (`.github/workflows/ci.yml`,
`python3 -m pytest tests/unit -v`). Until then the document audits gate this
file: `scripts/audit-chars.py`, `scripts/audit-size.py`, and the `doctrine` and
`secret-scan` jobs. No PR merges with a red check.
