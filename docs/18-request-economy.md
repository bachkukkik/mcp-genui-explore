# 18 — Request Economy

## What

Records two changes to what one action costs: a counter's rapid clicks leave
as one `genui_action` per 150 ms window whose `step` is the number of clicks,
and the role gate answers from an app catalogue loaded once at boot instead
of a database read per call.

## Why

- A burst cost one full round trip per click. Ten rapid clicks were ten MCP
  calls, each carrying the whole host path.
- The second an operator reported in `claude.ai` is not the handler: `docs/17`
  records 54 ms median for `tools/call genui_action` while the handler runs in
  a quarter of a millisecond here. The server cannot shorten the host, so the
  levers left are fewer calls and a thinner call.
- Every authenticated tool call read the `apps` row again to learn the
  required role, and that row is written only by the boot seed.
- Neither change moves the wire contract: the tool names, the A2UI payload
  and `step`'s `1..100` bound stay as they are.

## How

### Where this was verified

| Item | Value |
|---|---|
| Source | working branch, four files uncommitted when recorded |
| Go | 1.27, `go test ./...` in `app/` |
| Binaries | one process each, `GOMAXPROCS=1`, loopback only |
| Load | 800 actions over 40 instances |
| Renderer | headless Chromium, the built bundle, served by the binary |
| Date | 2026-12-14 |

Nothing here is committed or deployed: the change sits in the worktree, and
"before" is `HEAD`, which is the deployed commit.

### A burst of clicks becomes one call

`ui/src/optimistic.ts` gained four exports beside `predict` and `restore`.
They are arithmetic only — no DOM, no A2UI processor, no network.

| Export | Rule |
|---|---|
| `MAX_STEP` | 100: the tool schema's `maximum` and the bound `genui.CountFromContext` clamps to |
| `coalesceStep(context)` | the step one click contributes; `increment` yields its clamped step, every other op yields 0 |
| `addStep(total, context)` | one more click added to a window |
| `takeBatch(total)` | `{step, rest}`: at most 100 per call, the remainder opens the next window |

`ui/src/main.ts` keeps one window per instance, keyed by the click's
`instance`:

| Rule | Effect |
|---|---|
| paint on click | the predicted `updateDataModel` patch lands on the click frame, unchanged from `docs/17` |
| one window per instance | the first counter click arms a 150 ms timer; later clicks add steps to that window and paint, they do not extend it |
| one call per window | when the timer fires, `takeBatch` splits the accumulated steps and one call carries the first part |
| remainder re-arms | a total above 100 sends 100 and opens the next window immediately with the rest |
| one transport at a time | the call is queued behind the previous one, so answers still apply in click order |
| refusal rolls back | a refused batch repaints the last confirmed values, drops that instance's unsent steps and shows the error |
| `bump` is excluded | a bump sets both halves to one past their maximum, so two bumps are not one bump of two; each keeps its own call |
| 401 still signs in | on the standalone page a 401 repaints, then shows the login |

`WINDOW_MS = 150` is the only tunable. It closes 150 ms after the window
opened, however many clicks land in it, so a fast burst cannot hold the
window open indefinitely.

### Measured, by counting requests in the page

The probe is a Node Playwright script kept outside the repo. It hooks the
page's requests, clicks, waits longer than one window and prints the action
POSTs. Counter numbers are the card's own count after the final answer.

| Click shape | Calls | Call body | Screen | Stored count |
|---|---|---|---|---|
| 10 rapid increments | 1 | `{"instance":"…","op":"increment","step":10}` | 0 → 10 | 10 |
| 10 increments, 260 ms apart | 10 | `step` 1 each | 10 → 20 | 20 |
| 250 rapid increments | 3 | 100, then 100, then 50 | 0 → 250 | 250 |
| 10 rapid bumps | 10 | one per click, no `step` | both halves advanced ten times | halves equal |

The second row is the control: spaced past the window, the same ten clicks
cost ten calls. The fourth is the exclusions test: coalescing is not a
general batching of card traffic, only of `increment`.

### The catalogue loads once at boot

`app/identity_store.go` now loads the `apps` collection into a map after
`seedApps`:

| Change | Detail |
|---|---|
| `loadCatalogue` | one `FindAllRecords(appsCollection)` at boot, keyed by `slug` |
| `identityStore.catalogue` | read-only after boot, so concurrent readers need no lock |
| `authorize` | a map lookup at once, then the same `decide()`; an unknown slug denies exactly as a failed query did |
| transaction stores | `redeemCode`'s throwaway store carries the same map, so a code redeemed in a transaction still decides |
| roles | still read live from the user record on every request |

The behaviour change, stated plainly: **a gated app row's required roles
edited in the PocketBase console now take effect on the next boot.** Nothing
in the codebase writes that collection at runtime — only the boot seed does —
so there was no freshness to preserve. The console's own app list still reads
rows, so it shows the edit immediately while the gate keeps the boot value
until restart. That divergence is real and is recorded, not hidden.

### Measured, before and after

Same rig, same load, one process per binary:

| Metric | Before (`HEAD`) | After |
|---|---|---|
| p50 | 0.278 ms | 0.250 ms |
| p95 | 0.480 ms | 0.428 ms |
| Throughput | 2,987 req/s | 4,586 req/s |

The gain is throughput, not latency: one read removed from a handler already
under a millisecond moves the median by 28 µs and the tail by 52 µs, and the
serialisation that read was doing is what the request rate gains.

### What one action still costs

Four operations, in order, every time:

1. one token-validation read;
2. one card read for the role gate;
3. one card read inside `Apply`, needed to obtain the record `Save` writes;
4. one write.

Reads 2 and 3 are the same row. Removing the double read was measured at
about 0.05 ms and deliberately left — it would restructure `Apply`'s
signature for a fifth of a millisecond.

### Policy: local state may stay local only when nothing else shares it

The rule this round adopts, and the reason the counter is not renderer-only:

| The action's state belongs to… | Example | Executes in |
|---|---|---|
| one viewer, no durable trace | a toggle, a filter, a stepper nothing else reads | the renderer |
| several placements, tabs or people | this counter, the mind-link | the server |
| a role gate | any gated op | the server |
| another surface that must agree | Slack | the server |
| a trace that must outlive the tab | anything | the server |

Client-owned state with periodic sync was considered and rejected. It breaks
instance sharing across placements, Slack parity, the role gate and
durability — four of the five products this repo exists to demonstrate — to
save a call that the coalescing window already collapses.

### Ceilings this round did not move

- MCP is stateless JSON (`Stateless: true`, `JSONResponse: true` in
  `app/main.go`), so no host holds a persistent connection and there is
  nothing to multiplex.
- The only long-lived connections are the standalone page's server-sent
  events, capped at `maxStreams = 64` per process in `app/webapi.go`. A
  sixty-fifth concurrent tab is refused. That is a ceiling, not a fix.

## Verification

```bash
export PATH=$HOME/.local/go/bin:$PATH
cd app && go test -count=1 -run \
  'TestAuthorizeMatrix|TestAuthorizeRolesStayLive' ./
cd .. && python3 scripts/audit-size.py && python3 scripts/audit-chars.py
```

The request count, out of tree. Sign the browser context in as an operator
first — an unauthorized click is refused and proves nothing — then let the
probe click and count:

```js
// node coalesce_probe.mjs 'http://127.0.0.1:8090/?instance=ID&kind=counter' 10
import {chromium} from 'playwright';
const [url, clicks] = process.argv.slice(2);
const browser = await chromium.launch();
const page = await (await browser.newContext({storageState: 'state.json'}))
  .newPage();
const posts = [];
page.on('request', (r) => {
  if (r.method() === 'POST' && r.url().includes('/action')) {
    posts.push(r.postData());
  }
});
await page.goto(url);
const button = page.getByText('Increase counter');
for (let i = 0; i < Number(clicks); i++) await button.click();
await page.waitForTimeout(600);
console.log(posts.length, posts);
await browser.close();
```

Expected, `clicks=10`: `1` and one body with `"step":10`. Re-run with 260 ms
between clicks and it prints `10`. Repeat with a `kind=mindlink` page and the
bump button for `10`.

Two readings need care. The clicks in the first case must land inside one
150 ms window, so a slow driver splits the burst into two calls — the probe's
own click interval is part of what that row measures. And a refusal is
exercised as a 403 click, the route `docs/17` measured; dropping the unsent
steps afterwards is a code path, not a second measurement.

## What Works

- Ten rapid counter clicks leave one call carrying `step: 10`; the screen and
  the stored count both end on 10.
- Ten clicks 260 ms apart leave ten calls — the window is the mechanism, not
  a rate limit.
- 250 rapid clicks leave three calls of 100, 100 and 50, and the count ends
  on 250 with no lost step.
- Ten rapid bumps leave ten calls: `bump` keeps its own call by construction.
- A refused batch repaints the last confirmed values, shows the error and
  drops that instance's unsent steps; a standalone 401 still shows the login.
- `TestAuthorizeMatrix` runs the whole allow/deny table against the boot
  catalogue and asserts the seeded slugs are present and that a store with no
  `core.App` still decides.
- `TestAuthorizeRolesStayLive` proves the cache is the app rows only: a role
  change made after boot is honoured on the next call.
- The same 800-action load goes from 2,987 to 4,586 req/s with p95 down from
  0.480 ms to 0.428 ms.

## What Fails

- **The second card read is still there.** `Apply` reads the row again to
  obtain the record it saves: about 0.05 ms, deliberately left.
- **A burst waits behind the previous flush.** One transport is in flight per
  instance, so clicks made while a call is outstanding are painted but not
  sent until it settles. The paint hides the wait; the request does not
  disappear.
- **64 streams per process.** A sixty-fifth concurrent SSE tab is refused;
  nothing here raises that.
- **A catalogue edit needs a reboot.** A gated app row edited in the console
  is shown by the console list and ignored by the gate until restart.
- **250 clicks still cost three calls.** `step` caps at 100, so a very long
  burst is three round trips, not one.
- **`bump` is never coalesced.** Ten rapid bumps are ten calls by design.
- **No committed tier covers the renderer rule.** The helpers are pure and
  testable from node — `ui/package.json` has no test runner, so the measured
  request counts come from a browser probe, not from CI.
- **A prediction can still be wrong on screen briefly.** Coalescing changes
  the request count, not the accuracy of the first paint (`docs/17`).

## Resolution

- Left as measured cost, not as an oversight: fold the two reads only when
  `Apply` is restructured for another reason.
- Accept the queue as the ordering guarantee; widen the window only if a
  burst still feels slow, and re-measure the request count afterwards.
- Treat 64 as the fan-out budget for one process; scale by process, not by a
  larger cap, until a real load demands otherwise.
- Edit a gated app row, then restart. Do not expect a live change; if a
  runtime writer ever appears, it must reload the catalogue.
- Send more than 100 in one gesture only if the schema is raised — three
  calls are the honest cost of a 100-step ceiling.
- Keep `bump` out of the window; extend `coalesceStep` only for an op whose
  clicks genuinely compose.
- Add a node test runner and port the four assertions above before the
  coalescing rule is treated as CI-guarded.
- Nothing to fix: a wrong prediction is corrected by the next authoritative
  answer, and a refusal repaints from the last confirmed values (`docs/17`).

## Verdict

Works: a click burst now costs one call per window instead of one per click,
the role gate no longer queries per call, and the measured tail and
throughput both improved; the second card read, the 64-stream cap, the
one-flush-per-instance queue and a boot to reload the catalogue remain and
are recorded as costs this round chose not to pay.
