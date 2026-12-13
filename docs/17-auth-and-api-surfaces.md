# 17 — Bootstrap Credentials, Swagger UI and Snappy Cards

## What

Records three changes to one binary: the `GENUI_BOOTSTRAP_ADMIN_*` pair is
authoritative on every boot for both the `users` and `_superusers`
collections, `/api` serves a self-contained Swagger UI page, and a card
click paints its expected value before the round trip finishes.

## Why

- The deployment's env pair lost authority the first time someone used the
  app's own password reset, and no `_superusers` record ever existed, so
  PocketBase's `/_` dashboard answered 400 to the deployment's admin
  credentials.
- `/api` answered an HTML table while `/api/openapi.json` held the full
  contract, so the page a person reads showed less than the document a
  machine reads.
- An operator reported about one second between a card click and the count
  moving. The server answers `tools/call genui_action` in 54 ms median, so
  the delay is the host round trip, and only a local prediction hides it.

## How

### Where this was verified

| Item | Value |
|---|---|
| Source | working branch, uncommitted when recorded |
| Go | 1.27, `go test ./...` in `app/` |
| Auth volume | one persisted `--dir`, booted twice |
| Auth host | local binary, no container in the path |
| Page build | Dockerfile `ui` stage, `npm run swagger` |
| Browser | headless Chromium against that build |

Nothing recorded here is deployed: the changes sit on an uncommitted branch.

### Bootstrap credentials reconcile on every boot

`seedBootstrapAdmin` became `reconcileBootstrapAdmin`
(`app/identity_store.go`). With both env values set, every boot enforces
two records:

| Target | What one boot enforces |
|---|---|
| `users` | the env password when the stored one no longer validates, `verified`, and the `admin` role; any other role the record holds survives |
| `_superusers` | an upsert of the same email and password, so PocketBase's own dashboard at `/_` accepts them |

The update is narrow: the password is written only when it no longer
validates, so a steady boot saves nothing, and the roles list keeps every
value it already had. The value is never logged.

Measured takeover, one data volume, two boots:

| Boot | Env password | `users` probe | `_superusers` probe |
|---|---|---|---|
| first | A | 200 with A | 200 with A |
| second | B | 200 with B, 400 with A | 200 with B, 400 with A |

The behaviour change, stated plainly: **an in-app password change is
reverted on the next restart.** The console and
`PUT /api/admin/users/{id}/password` still work, and they hold until the
process restarts. A boot that does take over the password rotates that
record's token key, so the account's live sessions end with it; a boot that
finds the env password already stored saves nothing.

Why it failed before: the old helper returned early whenever the email
already existed. The app's own reset then permanently orphaned the values
the operator deployed, and nothing ever created a `_superusers` record, so
`POST /api/collections/_superusers/auth-with-password` answered 400 on the
live host.

### `/api` is Swagger UI

`apiDiscovery` keeps its negotiation and changes its HTML branch. An
`Accept` header that ranks JSON above HTML still gets the endpoint table;
anything else gets one embedded page that reads `/api/openapi.json`.

| Route | Output |
|---|---|
| `GET /api` | Swagger UI, 2012687 bytes as built |
| `GET /api` with `Accept: application/json` | the endpoint table, unchanged |
| `GET /api/openapi.json` | OpenAPI 3.1, 16424 bytes, untouched by this change |

The assets are neither committed nor fetched from a CDN: `ui/swagger.mjs`
folds swagger-ui-dist 5.36.0's stylesheet and bundle into one HTML
document, the Dockerfile's `ui` stage runs `npm run swagger` and copies
`dist/swagger.html` over the `go:embed` target `app/swaggerui.html`, the
same pattern `app/web/index.html` already follows. The tracked 646-byte
placeholder is what a bare `go build` serves.

### A card click paints first

`ui/src/optimistic.ts` is arithmetic only — `foldValues`, `predict`,
`monotonic`, `restore`, `batchSurfaceId` — with no DOM, no A2UI processor
and no network, so the ordering rules are testable outside a browser.
`ui/src/main.ts` holds the three maps (`shown`, `confirmed`, `pending`) and
one promise chain.

| Rule | Effect |
|---|---|
| paint on click | the expected `updateDataModel` patch lands on the click frame |
| one transport at a time | answers apply in click order, so a slow first answer cannot overwrite a later click |
| hold back older truth | an authoritative value behind what a waiting click shows is not painted; it arrives again in the next answer |
| roll back on refusal | a refused click repaints the last confirmed values and shows the error |

Measured: server `tools/call genui_action` median 54 ms (create 67 ms,
`tools/list` 57 ms). With the action route delayed 1000 ms in a real
browser the count repainted in 5 ms; a three-click burst ended on the
correct final value with no backwards step; a 403 click rolled the count
back to its previous value and showed `not authorized`.

### `/_` is reachable, and that is a tradeoff

The superuser upsert is deliberate. It puts PocketBase's full database admin
UI on the public origin, behind the deployment's admin password — the whole
database, not just the app's own rows. It is enabled because the operator
asked for it.

The cost is real and belongs beside the feature: one password is the only
gate, there is no second factor and no IP allowlist, and a session there can
edit any collection, so a leaked admin password is a full data compromise
rather than an app-level one. The upsert is also not separable — it runs
whenever both env values are set, so leaving the pair unset on a deployment
withholds the dashboard and the app's bootstrap admin together.

## Verification

```bash
export PATH=$HOME/.local/go/bin:$PATH
cd app && go test -count=1 ./...        # incl. TestBootstrapAdminReconcile,
                                        # TestSpecMatchesCommitted
cd .. && python3 scripts/audit-size.py
python3 scripts/audit-chars.py
git diff --stat docs/api/openapi.json   # 1 insertion, 1 deletion
```

Credential probes for the takeover. Each password is a mode-0600 file under
the gitignored `.credentials/` directory; point `A` and `B` at the files
used for the first and second boot, and no command prints a value:

```bash
export GENUI_URL=http://127.0.0.1:18111
ADMIN_EMAIL=${GENUI_ADMIN_EMAIL:?set the admin account address}
A=${A:?set A to the first boot's password file}
B=${B:?set B to the second boot's password file}

probe() {  # $1 collection, $2 password file -> status code
  curl -s -o /dev/null -w '%{http_code}\n' -X POST \
    "$GENUI_URL/api/collections/$1/auth-with-password" \
    -H 'Content-Type: application/json' \
    -d "{\"identity\":\"$ADMIN_EMAIL\",\"password\":\"$(cat "$2")\"}"
}

probe users       "$A"        # first boot: 200
probe _superusers "$A"        # first boot: 200
# stop, set the env pair to B's value, boot the same --dir again
probe users       "$B"        # 200
probe _superusers "$B"        # 200
probe users       "$A"        # 400
probe _superusers "$A"        # 400
```

The page and the card, on the same host:

```bash
curl -s -o /dev/null -w '%{http_code} %{size_download}\n' "$GENUI_URL/api"
# 200 2012687 from the image build; 646 from a bare go build placeholder

curl -s -H 'Accept: application/json' "$GENUI_URL/api" \
  | python3 -m json.tool | head -5

curl -s -o /dev/null -w '%{size_download}\n' \
  "$GENUI_URL/api/openapi.json"                       # 16424
```

Headless Chromium, driver kept outside the repo:

- Load `/api` from the image build: Swagger UI renders 38 operation blocks.
- Load a card page with `POST .../action` delayed by 1000 ms and click: the
  count changes within 5 ms.
- Click three times during one delayed answer: the final value is correct
  and the count never steps back.
- Answer 403: the count returns to its previous value and the status line
  reads `not authorized`.

## What Works

- The env password authenticates on both collections after the first boot
  (200 on `users`, 200 on `_superusers`).
- A second boot with a new env password takes over: 200 for the new value
  and 400 for the old on both collections.
- `TestBootstrapAdminReconcile` boots three times over one test app and
  asserts the takeover, role retention, the superuser record, idempotence,
  and that a `_superusers` token is still refused as an app credential by
  `userFromToken`.
- `/_` authenticates from the deployment's env values, where the live host
  had answered 400 for the same call.
- `/api` serves the built page (2012687 bytes) and Chromium renders 38
  operation blocks from it.
- `Accept: application/json` still returns the endpoint table, and
  `docs/api/openapi.json` is byte-identical to what the table generates
  (16424 bytes).
- With the action route delayed 1000 ms the count repaints in 5 ms; the
  three-click burst and the 403 rollback behave as stated.
- Server medians of 54 ms, 67 ms and 57 ms place the operator's ~1 s in the
  host, not in this binary.

## What Fails

- **An in-app password change is reverted on restart.** The env password
  wins on every boot, so `/admin` is not a durable reset for that account.
- **`/_` exposes the whole database on the public origin.** One password, no
  second factor, no IP allowlist; a session there reaches every collection.
- **The superuser upsert cannot be switched off alone.** It shares the env
  pair with the app's bootstrap admin, so withholding one withholds both.
- **A bare `go build` serves a 646-byte placeholder at `/api`.** Swagger UI
  exists only in the image build.
- **The first paint is a prediction.** It matches the server's arithmetic
  for both card kinds and a refusal rolls it back, but a value the server
  computes differently is briefly wrong on screen.

## Resolution

- Treat the env pair as the source of truth: change the password in the
  deployment secrets and restart, not in `/admin`.
- If `/_` must not be public, put the origin behind the platform's own
  access control — the app adds no second gate — and accept that leaving the
  pair unset also leaves the deployment without a bootstrap admin.
- Build through the image when `/api` matters; the `ui` stage is the only
  producer of the Swagger page.
- Add a card kind by extending `LEAVES` and `predict` in `optimistic.ts`;
  the paint, the queue and the rollback stay in `main.ts`.

## Verdict

Works, with one deliberate behaviour change: the env pair now wins over the
app, so `/_` and the app admin both follow a deployment-secret edit and a
console password change ends at the next restart. The Swagger page and the
optimistic click are additive and measured; the `/_` exposure is a chosen
tradeoff, recorded with its cost.
