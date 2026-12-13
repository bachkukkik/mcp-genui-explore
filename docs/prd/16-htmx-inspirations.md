# PRD 16 — htmx: which patterns this repo borrows, marked as inspiration

> Status: Draft
> Date: 2026-12-12
> Grounding: `kb/raw/htmx-patterns.md` (stage 2 source)
> Funnel: stage 4 (intent)

## Position: inspiration, not dependency-by-default

htmx is recorded here as an **inspiration ledger**, not as an adopted
framework. The repo already has a hypermedia-shaped surface — the admin
console is server-rendered HTML with forms and no client framework — so
the htmx pattern catalog is the natural reference set for what that
surface should be able to do.

The distinction matters and is stated plainly in the README: the patterns
are borrowed, the library is vendored only where it earns its place, and
everything borrowed stays **progressively enhanced** — a form must still
work with JavaScript disabled.

## Why borrow at all

Two capabilities the console genuinely lacks, both of which htmx solves
with server-rendered fragments and no new client state:

1. **Finding a user.** The console lists every user. Past a few dozen,
   scanning is the only way to find one. An active-search box is the
   documented fix.
2. **Editing roles.** Changing one user's roles means submitting the
   whole page's forms. Inline edit is the documented fix.

Both are server-side operations the console already performs. Neither
needs a client framework; both need a second render path on the same
handler, gated on the `HX-Request` header.

## Patterns adopted (implemented here)

| Pattern | Where | Why this one |
|---------|-------|--------------|
| Active Search | `GET /admin/users?q=` | Filters the user list server-side as the admin types |
| Click To Edit | `GET /admin/users/{id}/roles/edit` | Roles become an inline form, saved in place |

Both are marked in code with a comment naming the upstream pattern, so a
reader can trace the implementation to `kb/raw/htmx-patterns.md`.

## Patterns recorded but not implemented

Listed so the next agent inherits the reasoning rather than redoing it.

| Pattern | Fit for this repo | Reason |
|---------|-------------------|--------|
| Click To Load | Good | The instance list will paginate eventually |
| Infinite Scroll | Poor | Wrong for an admin table; explicit paging is safer |
| Bulk Update | Good | Role changes across many users is a real request |
| Delete Row | Good | Instance deletion already exists as a form post |
| Lazy Loading | Fair | Card previews could defer rendering |
| Inline Validation | Good | Password strength on the admin create form |
| Progress Bar | Fair | `genui test` already streams tiers to a TTY |
| Value Select | Poor | No dependent selects in this domain |
| Dialogs (custom) | Fair | Destructive confirms only; `confirm()` is enough today |
| Tabs (HATEOAS) | Fair | Would replace the shell's nav on the admin page |
| File Upload | Poor | No file inputs in this product |
| Keyboard Shortcuts | Fair | Nice for the console, low value for a demo |

## Constraints

- Progressive enhancement is mandatory: every borrowed pattern keeps a
  working non-JavaScript path. The server checks `HX-Request` and returns
  a fragment; without it, the full page renders as it does today.
- **The library is not vendored.** htmx's minified bundle is about 48 KB
  and `scripts/audit-size.py` exempts nothing outside `.git` and
  `__pycache__`, so tracking it would fail the 20 KB gate — and a CDN
  reference is not an option, because an MCP App iframe and an air-gapped
  deployment both forbid it. The two patterns are therefore implemented
  natively in roughly sixty lines of vanilla `fetch`, keeping htmx's
  exact wire contract: an `HX-Request: true` header in, an HTML fragment
  out. Swapping in real htmx later is a drop-in change, not a rewrite.
- Both new routes are admin-authenticated and CSRF-protected exactly like
  the existing admin forms. A fragment response is not a reason to skip
  the guard.
- `app/admin.go` is 19.2 KB, already at the size cap. Templates move to
  `app/admin_view.go` as part of this work.

## Success criteria

| ID | Criterion | Verify |
|----|-----------|--------|
| AC-HTM-001 | The admin page loads the fragment-swap script | `_Verify: app/layout_test.go::TestAdminLoadsHTMX` |
| AC-HTM-002 | An `HX-Request` search returns a fragment, not a page | `_Verify: app/admin_search_test.go::TestSearchFragment` |
| AC-HTM-003 | A plain search request returns the whole page | `_Verify: app/admin_search_test.go::TestSearchFullPage` |
| AC-HTM-004 | Search is admin-gated; a viewer is refused | `_Verify: app/admin_search_test.go::TestSearchRequiresAdmin` |
| AC-HTM-005 | The inline edit form round-trips and saves roles | `_Verify: app/admin_search_test.go::TestInlineRoleEdit` |
| AC-HTM-006 | A fragment request carries the CSRF check | `_Verify: app/admin_search_test.go::TestFragmentCSRF` |
| AC-HTM-007 | Both patterns work over real HTTP | `_Verify: tests/e2e/htmx_e2e.py::ac_htm_101` |

## Assumptions

- `[ASSUMPTION]` Sixty lines of vanilla `fetch` reproduce the two adopted
  patterns faithfully enough to demonstrate them; if a third pattern is
  ever adopted, re-open the vendoring question rather than growing the
  script.
- `[ASSUMPTION]` Admin pages are rendered server-side often enough that
  fragment rendering is a real win, not a micro-optimisation.

## Version history

| Version | Date | Change |
|---------|------|--------|
| 0.1.0 | 2026-12-12 | Initial: two patterns adopted, the rest recorded as inspiration. |
