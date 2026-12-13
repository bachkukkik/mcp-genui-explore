---
source_url: https://htmx.org/examples/
retrieved: 2026-12-12
kind: upstream-docs
ingested: 2026-12-12
sha256: 3e7d3f4ad8790730e787e9431cb718ce8f597467b98a0f32c198f7f0c152d112
---

# htmx UI pattern catalog — source snapshot

Captured 2026-12-12 from the htmx project's examples index and the two
pattern pages this repo implements. Quoted prose and markup are verbatim
from upstream; line wrapping is the only edit.

Inbound links are recorded here rather than in a scratchpad, so the
snapshot stays citable from `kb/`:

| Page | URL |
|------|-----|
| Examples index | https://htmx.org/examples/ |
| Active Search | https://htmx.org/examples/active-search/ |
| Click To Edit | https://htmx.org/examples/click-to-edit/ |
| Infinite Scroll | https://htmx.org/examples/infinite-scroll/ |

## Framing statement

> Below are a set of UX patterns implemented in htmx with minimal HTML
> and styling.
>
> You can copy and paste them and then adjust them for your needs.

## The catalog

| Pattern | Description |
|---------|-------------|
| Click To Edit | Demonstrates inline editing of a data object |
| Bulk Update | Demonstrates bulk updating of multiple rows of data |
| Click To Load | Demonstrates clicking to load more rows in a table |
| Delete Row | Demonstrates row deletion in a table |
| Edit Row | Demonstrates how to edit rows in a table |
| Lazy Loading | Demonstrates how to lazy load content |
| Inline Validation | Demonstrates how to do inline field validation |
| Infinite Scroll | Demonstrates infinite scrolling of a page |
| Active Search | Demonstrates the active search box pattern |
| Progress Bar | Demonstrates a job-runner like progress bar |
| Value Select | Demonstrates making the values of a select dependent on |
| | another select |
| Animations | Demonstrates various animation techniques |
| File Upload | Demonstrates how to upload a file via ajax with a progress |
| | bar |
| Preserving File Inputs after Form Errors | Keeps file inputs after |
| | a validation error |
| Reset User Input | Demonstrates how to reset form inputs after submission |
| Dialogs - Browser | Demonstrates the prompt and confirm dialogs |
| Dialogs - UIKit | Demonstrates modal dialogs using UIKit |
| Dialogs - Bootstrap | Demonstrates modal dialogs using Bootstrap |
| Dialogs - Custom | Demonstrates modal dialogs from scratch |
| Tabs (Using HATEOAS) | How to display and select tabs using HATEOAS |
| | principles |
| Tabs (Using JavaScript) | How to display and select tabs using JavaScript |
| Keyboard Shortcuts | How to create keyboard shortcuts for htmx elements |

## Active Search — verbatim

Markup, as published:

```html
<input class="form-control" type="search" name="search"
       placeholder="Begin Typing To Search Users..."
       hx-post="/search"
       hx-trigger="input changed delay:500ms, keyup[key=='Enter'], load"
       hx-target="#search-results"
       hx-indicator=".htmx-indicator">
<table class="table">
  <thead>
    <tr><th>First Name</th><th>Last Name</th><th>Email</th></tr>
  </thead>
  <tbody id="search-results">
  </tbody>
</table>
```

Why each attribute is there, quoted:

> We add the `delay:500ms` modifier to the trigger to delay sending the
> query until the user stops typing. Additionally, we add the `changed`
> modifier to the trigger to ensure we don't send new queries when the
> user doesn't change the value of the input (e.g. they hit an arrow
> key, or pasted the same value).

> We can use multiple triggers by separating them with a comma, this way
> we add 2 more triggers: `keyup[key=='Enter']` triggers once enter is
> pressed. We use event filters here to check for the key property in
> the KeyboardEvent object. `load` in order to show all results
> initially on load.

## Click To Edit — verbatim

Read-only state, as published:

```html
<div hx-target="this" hx-swap="outerHTML">
  <div><label>First Name</label>: Joe</div>
  <div><label>Last Name</label>: Blow</div>
  <div><label>Email</label>: joe@blow.com</div>
  <button hx-get="/contact/1/edit" class="btn primary">
    Click To Edit
  </button>
</div>
```

The edit state replaces it:

```html
<form hx-put="/contact/1" hx-target="this" hx-swap="outerHTML">
  <div>
    <label>First Name</label>
    <input type="text" name="firstName" value="Joe">
  </div>
  <div class="form-group">
    <label>Last Name</label>
    <input type="text" name="lastName" value="Blow">
  </div>
  <div class="form-group">
    <label>Email Address</label>
    <input type="email" name="email" value="joe@blow.com">
  </div>
  <button class="btn" type="submit">Submit</button>
  <button class="btn" hx-get="/contact/1">Cancel</button>
</form>
```

> The form issues a `PUT` back to `/contact/1`, following the usual
> REST-ful pattern.

## Progressive enhancement — the constraint that matters here

> A feature of `hx-boost` is that it degrades gracefully if javascript is
> not enabled: the links and forms continue to work, they simply don't
> use ajax requests. This is known as Progressive Enhancement, and it
> allows a wider audience to use your site's functionality.

> You would need to check on the server side for the `HX-Request` header
> to differentiate between an htmx-driven and a regular request, to
> determine exactly what to render to the client.

That header check is the load-bearing detail for this repo: the admin
console already renders whole pages, so a fragment response is a second
render path on the same handler, gated on `HX-Request`.

## Infinite Scroll — verbatim, for reference

```html
<tr hx-get="/contacts/?page=2"
    hx-trigger="revealed"
    hx-swap="afterend">
  <td>Agent Smith</td>
  <td>void29@null.org</td>
  <td>55F49448C0</td>
</tr>
```

> `revealed` - triggered when an element is scrolled into the viewport
> (also useful for lazy-loading). If you are using `overflow` in css
> like `overflow-y: scroll` you should use `intersect once` instead of
> `revealed`.
