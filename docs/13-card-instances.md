# 13 — Card Instances and the Mind-Link

## What

Records how each shown card keeps its own state: one `genui_state` record per
card, addressed by its instance id, so a card in Slack, Open WebUI, claude.ai
or the own web page keeps its own count. It also records the second card kind,
the mind-link, whose two halves move together in one update payload, and the
instance-scoped web API with its server-sent-event stream.

## Why

The owner reported a live count of 48 that no single person had reached: every
placement pointed at one row, so a click in Slack moved the number a chat card
showed. Two requirements followed — clear separation per placement, and a card
where acting on one component updates another in realtime and back.

Instance separation fixes the first. The mind-link fixes the second without a
second surface: both halves are components of one card, so one data-model patch
reaches both in every host, and no host needs a push channel for it.

## How

### Deployment under test

The verified build is `639dbf0` on `main`, deployed on 2026-12-12 to the
Dokploy host `https://mcp-genui-kmchze-bbfda1.bachkukkik.com`.

| Item | Value |
|---|---|
| Source | `main` at `639dbf0`, deployed 2026-12-12 |
| Re-run | `main` at `af01e64`, same host and stack, 2026-12-12 |
| Go | 1.27, `go test ./...` in `app/` |
| Hosts exercised | MCP, Slack, Open WebUI 0.14, claude.ai, own page |
| Host limits | Slack has no bot token; no push into an MCP App iframe |

### Host results, 2026-12-12

| Host | Action | Result |
|---|---|---|
| MCP | two `show_genui_card` | `47t30ues3zppj6o`, `a4l26pacewlohl2`, at 0 |
| MCP | two increments on the first | 2, while the second stays 0 |
| MCP | `show_mindlink_card` | surface `genui_mindlink`, `s21rnnlprmkrskp` |
| MCP | bump left, then bump right | 1/1, then 2/2 |
| Slack | `/genui` | new card at 0; an old message shows 42 |
| Slack | a click on the new card | that message reads 1 |
| Slack | `/genui link` | 0/0, buttons 'Bump left' and 'Bump right' |
| Slack | 'Bump right' | 1/1 in the same message |
| Slack | `/genui show 47t30ues3zppj6o` | card reads 2; a click makes it 3 |
| Open WebUI | `show_genui_card`, click, confirm | 0 inline, then 1 |
| Open WebUI | `show_mindlink_card`, Bump left | 0/0 side by side, then 1/1 |
| claude.ai | `show_genui_card`, click | 0 inline, then 1, no prompt |
| claude.ai | `show_mindlink_card`, Bump right | 0/0, then 1/1 |
| own page | load `/` | counter `gyyv470gck1h5zc` at 0, `Instance` line |
| own page | second tab on `/?instance=<id>` | a click there moves the first |
| own page | Slack click 2 -> 3 | the already-open tab reads 3, no reload |
| own page | 'New mind-link card', Bump left | `44d2psm7ssmpp1s` 0/0, then 1/1 |
| any | a card shown before `639dbf0` | no instance id; a click is an error |
| any | the whole matrix re-run on `af01e64` | same counts on all five hosts |

The whole matrix ran a second time on `af01e64` (the admin password commit) and
returned the same results: own page new card at 0; Slack `/genui` 0 -> 1 after
a click; Slack `/genui show <id>` on the web page's instance 0 -> 1, with the
open web tab following to 1 and no reload; two web tabs 1 -> 2 with no reload;
web mind-link 0/0 -> 1/1; Slack `/genui link` 0/0 -> 1/1; Open WebUI card
0 -> 1 after its confirm prompt and mind-link 0/0 -> 1/1; claude.ai card
0 -> 1 and mind-link 0/0 -> 1/1.

### The instance

One record of `genui_state` per shown card; its record id is the instance id.
The collection carries `kind` (`counter` or `mindlink`), `count`, `left`,
`right` and `owner`, beside the legacy `surface_id` and `counter` fields, which
stay for the collection's shape and are never read as state again. Both stores
create the collection when it is missing and add the instance fields to one
that predates them, so an existing deployment upgrades in place.

A kind is also its catalogue slug: `counter` and `mindlink` each hold one row in
`apps` (view = viewer, act = operator). Knowing an unguessable instance id is
what lets a principal reach a card; the role gate still runs per kind, on every
action and at stream connect.

Every card names its instance in the button action context —
`{instance, op, step}` for a counter, `{instance, op, side}` for a half — so a
click returns to the card it came from, not to a shared row.

### The mind-link

`MindlinkCard` draws a Row of two Cards inside one surface: a readout bound to
`/left`, a readout bound to `/right`, and a button per half. A bump moves the
named half and sets the other equal, and `MindlinkUpdate` emits two
`updateDataModel` messages in one payload, so both halves change in the same
update. That is the whole realtime mind-link: it needs no server push, and it
works in a host that renders only the card.

### The web API and SSE

The own page talks to instance-scoped routes: `POST /api/genui/instances` (with
`{kind}`) creates a card, `GET /api/genui/instances/{id}` reads one,
`POST .../action` moves one and `GET .../events` holds a stream open on one.
The page reads `?instance=` (or `sessionStorage`) from the URL, follows the
stream, and shows a toolbar with a button per kind plus the line
`Instance <id>` and the hint that links another tab to the same card.

The stream is fed by an in-process hub the embedded store publishes to: one
subscriber set per instance, the same message list an action returns, a
`: ping` comment every 25 s, and a cap of 64 concurrent streams per process. A
subscriber that cannot keep up drops an event rather than blocking a write; the
next event carries absolute values, so it re-syncs.

### Slack

`/genui` makes a new counter card, `/genui link` a new mind-link card and
`/genui show <id>` the card that instance holds. `/genui show` with an empty id
makes a new counter card, by design, so the bare command keeps working. The
Block Kit button value carries the instance, and a click replaces that message
in place, so a mind-link message shows both readouts moving together.

## Verification

Automated:

```bash
export PATH=$HOME/.local/go/bin:$PATH
cd app && go test ./... && cd ..

python3 -m pytest tests/unit tests/integration -q
python3 tests/e2e/instances_e2e.py     # AC-GEN-160..166, builds its own server
python3 tests/e2e/admin_e2e.py         # AC-GEN-150..153, unchanged contract
python3 tests/e2e/genui_e2e.py --skip-rss   # container tier, AC-GEN-012..017
python3 tests/e2e/identity_e2e.py --skip-build   # AC-GEN-130..136
bash tests/run.sh --with-e2e
```

Headless browser (the script lives outside the repo):

- Two standalone pages on one instance: a click in page A moves both, page B
  updates without a reload, through its own stream.
- A mind-link page: bump left, both readouts change together.
- A sandboxed iframe driven by a minimal MCP Apps host: the tool result renders
  `Count: 0`, and a click sends `tools/call genui_action` with the instance in
  its arguments.

Manual, in the real hosts on 2026-12-12 (hand steps, not a script):

1. MCP, service token: call `show_genui_card` twice, then increment the first
   instance twice; expect two ids at 0, then 2 and 0.
2. MCP, service token: call `show_mindlink_card`, bump left, then bump right;
   expect 1/1, then 2/2.
3. Slack: post `/genui` and click Increase counter; expect a new message at 0
   that becomes 1. Post `/genui show <id>` and click; expect stored count plus
   one.
4. Open WebUI 0.14: register the server as an MCP tool server, ask the model
   for `show_genui_card`, click Increase counter and accept the host confirm
   prompt; expect 1.
5. claude.ai: sign in to the custom connector and ask for
   `show_mindlink_card`; expect 0/0, then 1/1 after Bump right.
6. Own page: open `/`, note the `Instance` line, open `/?instance=<id>` in a
   second tab and click in either; expect both tabs in step, no reload.

## What Works

- Two `show_genui_card` calls answer two ids at 0; two increments on one leave
  the other at 0 (AC-GEN-160).
- Attaching to an id reads that card, and the wrong tool answers
  `instance <id> is a mindlink card; use show_mindlink_card to attach to it`
  (AC-GEN-161).
- A mind-link bump reads 1/1 then 2/2, and the payload carries `/left` and
  `/right` (AC-GEN-162).
- An unknown id answers `unknown card instance`, a click with no instance
  answers `instance is required`, and a viewer renders both kinds while
  `genui_action` is denied per kind (AC-GEN-163).
- The web API creates, reads and moves one instance, and answers 404 for an id
  no store holds (AC-GEN-164).
- A remote tenant that still held the single-counter collection gained the
  instance fields on first use, and its old row answered `unknown card
  instance` (`tests/integration/test_state_upgrade.py`).
- A stream opened on one instance received a second client's increment within
  5 s as `event: a2ui` (AC-GEN-165).
- The three Slack forms each address one instance, and a signed click moved the
  message's own mind-link to 1/1 (AC-GEN-166).
- In headless Chromium, two tabs on one instance stayed in step with no
  reload, which is the own page's whole reason for the stream.
- Every host exercised on the 2026-12-12 build handles both kinds: MCP answers
  a fresh instance per call, Slack posts a new card beside an old 42, Open WebUI
  and claude.ai render both, and the own page links two tabs to one card. The
  full matrix re-ran on `af01e64` with the same counts.

## What Fails

- **No server-to-app push inside an MCP App iframe.** claude.ai and Open WebUI
  deliver a card as an iframe that talks to the host over `postMessage`; the
  server has no channel into it, so a change made elsewhere on a linked card
  appears on the next click or the next render, not immediately.
- **Slack cannot update a second message.** Without a bot token the app can
  only replace the message a click came from; another message showing the same
  instance stays as it was until it is clicked.
- **A remote tenant publishes no events.** The stream is fed by the embedded
  store, so with `GENUI_TENANTS` set a second tab updates on its next action or
  reload.
- **Cards shown before per-card instances.** A card rendered before `639dbf0`
  carries no instance id, so a click on it returns the tool error
  `instance is required: pass the card's instance id`.

## Resolution

- The iframe case is a host property, not a defect this app can fix at its
  layer: the card names its instance, so a click always reads that card's own
  state, and the doc states the delay instead of promising push.
- Slack stays token-less by design (PRD 01 P4): one message, replaced in place,
  is the whole surface. A second message catching up would need a bot token,
  which the app deliberately lacks.
- Remote mode is read-through: the embedded store is the stream's only source,
  and a deployment that needs cross-tab push in tenant mode would publish from
  the remote store, which no requirement asks for yet.
- An old card cannot gain an id, so the remedy is a new card: in a chat, call
  `show_genui_card` or `show_mindlink_card` again; in Slack, post `/genui`.

## Verdict

Working. Instance isolation, the mind-link, attach, the web API, the SSE stream,
the Slack forms and both card kinds are green on the `639dbf0` build, in the
automated tiers and in every host exercised on 2026-12-12. Two limits are host
properties and stay as stated: an MCP App iframe has no server-to-app push, and
Slack cannot update a message it was not clicked in.
