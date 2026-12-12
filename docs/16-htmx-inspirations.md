# 16 — htmx Inspirations

## What

Two hypermedia interaction patterns borrowed from the htmx UI catalog and
implemented natively in the admin console: active search and inline role
edit, both answering fragment requests on the `HX-Request` header.

## Why

htmx is recorded in this repository as an inspiration ledger, not an
adopted framework. Its catalog is the reference set for what a
server-rendered console should be able to do, and the console had two
real gaps: the user list could only be scanned, and changing one user's
roles meant submitting an entire page of forms.

Keeping the wire contract identical to htmx's means the real library is a
drop-in later, while the repository keeps its own weight budget.

## How

### What was adopted, and what was only recorded

| Pattern | Status | Where |
|---------|--------|-------|
| Active Search | Implemented | `GET /admin/users?q=` |
| Click To Edit | Implemented | `GET /admin/users/{id}/roles/edit` |
| Click To Load | Recorded | Instance list will paginate eventually |
| Bulk Update | Recorded | Multi-user role changes are a real request |
| Delete Row | Recorded | Instance deletion already exists as a form post |
| Infinite Scroll | Rejected | Wrong for an admin table; paging is safer |
| Value Select | Rejected | No dependent selects in this domain |

`docs/prd/16-htmx-inspirations.md` carries the full reasoning per pattern,
and `kb/raw/htmx-patterns.md` carries the upstream catalog verbatim.

### The library is not vendored

The htmx bundle is about 48 KB. `scripts/audit-size.py` exempts nothing
outside `.git` and `__pycache__`, so tracking it fails the 20 KB per-file
cap, and a CDN reference is impossible inside an MCP App iframe or an
air-gapped deployment.

The two patterns are therefore about sixty lines of vanilla `fetch` in
`app/live.js`, embedded and served at `GET /vendor/genui-live.js`
(2775 bytes) as `application/javascript`. What it keeps is htmx's
contract, not its code:

```text
request:  HX-Request: true
response: an HTML fragment, not a document
```

That is the whole interface. Swapping in real htmx later changes the
client file and nothing on the server.

### Both render paths, one handler

Each endpoint serves a fragment to a scripted request and a full page
otherwise, so the feature degrades rather than disappearing. Search
debounces at 250 ms and ignores keystrokes that do not change the value.

Authorisation is unchanged from the plain console: `guard` for a read,
`formActor` for a write, which checks the CSRF token before it checks the
admin role. A fragment response does not skip either.

## Verification

```bash
cd app && go test ./... -run 'Layout|Search|Inline|Fragment' -v
cd app && go test ./... -run TestLegacy -v   # TestNoLegacyInlineStyle
python3 scripts/audit-size.py                # admin.go now 14215 B
```

Against a running binary, as an admin session:

```bash
curl -s -H 'HX-Request: true' 'http://127.0.0.1:18111/admin/users?q=ada'
curl -s -H 'HX-Request: true' \
  http://127.0.0.1:18111/admin/users/<id>/roles/edit
curl -s -o /dev/null -w '%{http_code}\n' \
  http://127.0.0.1:18111/vendor/genui-live.js      # 200
```

## What Works

- A fragment request returns the table body alone; the same URL without
  the header returns the whole console, filtered.
- A viewer without the admin role is refused on both new routes, and the
  write path rejects a missing CSRF token before it reads the form.
- Saves answer with the read-only row, so the inline form is replaced by
  the state it edited rather than nesting another wrapper.
- Without JavaScript the edit link simply navigates to a page carrying the
  same form, so the pattern degrades instead of breaking.
- `app/admin.go` dropped from 19.2 KB to 14.2 KB by moving the view into
  `app/admin_view.go`, relieving a file that sat at the size cap.

## What Fails

- **The library is not present.** A reader looking for htmx in the
  dependency tree will not find it; the behaviours are reimplemented.
- **Only two of twelve catalog patterns exist.** The rest are recorded
  as inspiration, not implemented.
- **Active search is a full table swap.** It replaces the entire body on
  each keystroke, which is correct but not incremental.
- **Escaping is server-side only.** The client inserts returned markup as
  HTML, so the fragment must stay template-escaped, which it is.

## Resolution

- Read `docs/prd/16-htmx-inspirations.md` for the recorded patterns and
  the reason each was adopted or rejected before adding a third.
- Re-open the vendoring question only if a third or fourth pattern is
  adopted; the native client is deliberately small.
- Paginate the instance list with Click To Load before adding more rows to
  the admin table.
- Keep every fragment built through `html/template`; never build markup by
  string concatenation on the client.

## Verdict

Works: two patterns are real, gated, degradable and marked as inspiration,
and the vendor decision is documented with its size reasoning rather than
hidden.
