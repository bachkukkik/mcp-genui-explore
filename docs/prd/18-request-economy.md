# PRD 18 — Request Economy: Local State, Coalesced Clicks, Boot Catalogue

> Status: Draft
> Date: 2026-12-14
> Funnel: stage 4 (intent)
> Reality: [docs/18-request-economy.md](../18-request-economy.md)
> Numbering: 16 is htmx in both layers, so this topic's intent shares the
> number of its stage-6 record.

## Problem

Three costs were unexamined, and the doctrine had no rule about where an
action may run.

- **One call per click.** A burst of counter clicks left as one MCP call per
  click, each paying the host round trip that dominates the perceived delay.
- **One catalogue read per call.** Every authenticated tool call re-read the
  `apps` row to learn the required role, from a collection nothing writes at
  runtime.
- **No stated boundary.** Nothing said which action state may live in the
  renderer. Without that rule the next card either paints optimistically and
  wrongly, or round-trips a toggle.

The handler itself is not the problem: it answers in a quarter of a
millisecond, and the operator's second is the host.

## Intent

### 1. Where an action may execute

An action's state belongs to someone. That owner decides where it executes.

| The state belongs to | Runs in | Because |
|---|---|---|
| one viewer, no durable trace | the renderer | nothing else can observe it and no rule gates it |
| several placements, tabs or people | the server | instances are shared identifiers, not client widgets |
| a role | the server | a client cannot be trusted to enforce its own gate |
| another surface that must agree | the server | Slack and the browser must show one value |
| a trace that outlives the tab | the server | the renderer has no store |

The operator is that "state" as well: a value the server computes must come
from the server, or two viewers disagree.

**Client-owned state with periodic sync is rejected.** It would break
instance sharing across placements, Slack parity, the role gate and
durability — four of the five things this repo exists to demonstrate — to
save a call the coalescing window already collapses.

### 2. Coalescing rule

A burst of counter clicks must cost one call per window, not one per click.

| Rule | Value |
|---|---|
| Window | 150 ms, opened by the first `increment` click on an instance, closing 150 ms after it opened however many clicks land |
| Unit | one click's `step`, clamped 1..100 as the server clamps it |
| Per call | at most 100; a larger total sends 100 and re-arms the remainder |
| Excluded | `bump` — it sets both halves to one past their maximum, so two bumps are not one bump of two |
| Ordering | one transport in flight per instance, answers applied in click order |
| Refusal | repaint the last confirmed values, drop that instance's unsent steps, show the error |
| Unauthenticated | a standalone 401 repaints, then shows the login |

Each click still paints its predicted patch immediately. Coalescing changes
the request count, not the first paint.

### 3. Catalogue reload on boot

- The gated app catalogue is read once at boot and immutable after it.
- `authorize` is a map lookup plus the existing decision; an unknown slug
  denies.
- Roles stay live: they are read from the user record on every request.
- An app row's required roles edited outside the boot seed take effect on
  the next boot. The console's own list still reads rows, so it may show an
  edit the gate is not yet acting on.
- A runtime writer of `apps` rows, if one is ever added, must reload or
  invalidate the catalogue in the same change.

### 4. Target this is meant to serve

The product promise is near-zero idle cost on a host whose round trip the
server cannot shorten. The economy measures are therefore stated against one
rig, not against an absolute ideal:

- per action at `GOMAXPROCS=1` over loopback, 40 instances, 800 actions:
  p95 at or below 0.45 ms and throughput at or above 4,500 req/s;
- a burst of *n* rapid clicks costs `ceil(n/100)` calls, and ten rapid clicks
  cost exactly one.

## Requirements and success criteria

Requirements are stated testably; no acceptance-criterion ids are minted.
`README.md` fixes the test domain at `GEN`, and this topic has no tier of its
own — the renderer rule has no committed runner, and the catalogue rule is
covered by an existing id. Inventing `AC-REQ-*` would name a tier that does
not exist.

| # | Requirement | Testable form | Evidence |
|---|---|---|---|
| R1 | A burst of ten rapid counter clicks makes one call with `step: 10` | count action POSTs in a browser session; the one body carries `"step":10` | browser probe, `docs/18` |
| R2 | Ten clicks 260 ms apart make ten calls | same probe, spaced clicks, count 10 | browser probe, `docs/18` |
| R3 | 250 rapid clicks make three calls of 100, 100, 50, ending on 250 | probe plus the card's stored count | browser probe, `docs/18` |
| R4 | `bump` is never coalesced: ten rapid bumps make ten calls | mind-link page, probe counts 10 | browser probe, `docs/18` |
| R5 | A refused batch repaints the last confirmed values and resends nothing | the shown value returns to the last confirmed one and no later call carries the dropped steps | `ui/src/main.ts` (`rollback`, `dropWindow`); the 403 repaint is measured in `docs/17` |
| R6 | `authorize` decides from the boot catalogue with no query | the whole allow/deny table passes, and a store with a nil app still decides | `app/identity_test.go::TestAuthorizeMatrix` (AC-GEN-036) |
| R7 | Roles remain live: a promotion after boot is honoured on the next call | promote a viewer to operator, assert the next `authorize` allows | `app/identity_test.go::TestAuthorizeRolesStayLive` (AC-GEN-036) |
| R8 | The tool contract is unchanged | `genui_action` keeps its name, and `step` stays clamped to `1..100` | `app/mcp.go`, `app/store_test.go` |

## Non-goals

- No client-owned counter with periodic sync.
- No change to `genui_action`'s names, `op` enum or `step` bounds.
- No removal of the second card read inside `Apply`; measured at about
  0.05 ms and left.
- No coalescing of `bump`, or of any op whose clicks do not compose.
- No cache-invalidation hook for console edits — a boot is the reload.
- No raising of `maxStreams`, and no persistent connection for a stateless
  MCP host.

## Constraints

- Both layers of this topic obey the 20 KB and 80-column gates.
- No new runtime or dev dependency: the renderer helpers stay dependency-free
  arithmetic in `ui/src/optimistic.ts`, and `ui/package.json` gains no runner
  as part of this change.
- The window is keyed by instance, so two cards on one page keep two windows.
- Nothing here may reorder clicks: the queue is the ordering guarantee, and
  the monotonic guard in `main.ts` still speaks only for unresolved work.

## Assumptions

- `[ASSUMPTION]` 150 ms is below the interval at which a click feels slow and
  above the interval at which two clicks are separate intentions.
- `[ASSUMPTION]` No host re-sends a click autonomously, so coalescing cannot
  swallow a retry.
- `[ASSUMPTION]` No runtime writer of `apps` rows appears, which is what makes
  boot-only loading sufficient.

## Version history

| Version | Date | Change |
|---------|------|--------|
| 0.1.0 | 2026-12-14 | Initial: local-vs-shared policy, 150 ms window with a 100-step cap, `bump` excluded, boot catalogue, scale target. |
