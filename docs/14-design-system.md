# 14 — Design System

## What

One generated theme applied to every surface of the binary: the five
server-rendered pages, the admin console, the browser app shell, the card
gallery and the A2UI card, with light and dark resolved automatically.

## Why

Six surfaces had six appearances. `app/pages.go` carried one `pageStyle`
constant built on `system-ui` and `#a00`, and the browser UI inherited the
renderer's defaults, so nothing signalled that the surfaces belonged to
one product. The repository is an exemplar of the "one GenUI, every host"
claim, and its own appearance contradicted that claim.

A single generated token file also makes rebranding a template concern:
edit `theme/tokens.json`, regenerate, and every surface follows.

## How

### Single source

| Path | Role |
|------|------|
| `theme/tokens.json` | The only hand-edited theme input |
| `scripts/gen-theme.py` | Generates both artifacts, supports `--check` |
| `app/theme/tokens.css` | Served at `GET /theme.css` |
| `ui/src/tokens.generated.ts` | Inlined into the single-file bundle |

The generator emits three blocks into each artifact: `:root` for light
values, `.dark` for dark values, and a
`@media (prefers-color-scheme: dark)` block scoped to
`:root:not([data-theme="light"])` so the operating system's preference
applies when nobody has chosen.

### Two artifacts, one run

The browser artifact exists because an MCP App iframe cannot load a
sibling stylesheet. The bundle is built by `vite-plugin-singlefile`, so
the tokens must travel inside the HTML. The generator writes the same CSS
into a TypeScript template literal, and a test asserts the two files stay
within ten percent of each other.

### Applying a choice

The server layout sets the theme before first paint with a short inline
script in `head`, then a toggle cycles `system`, `light` and `dark`.

Both `data-theme` and the `dark` class are written, because the generated
sheet keys dark two ways: the `.dark` block and the media query. Setting
the attribute alone leaves a light-preference machine unchanged.

```javascript
document.documentElement.dataset.theme = mode;
document.documentElement.classList.toggle('dark', mode === 'dark');
```

The browser UI applies the same rule in `ui/src/theme.ts`, and every
`localStorage` access there is wrapped in try/catch because a host sandbox
can be opaque-origin and throw.

### Token vocabulary

Components use only `--background`, `--foreground`, `--card`,
`--card-foreground`, `--primary`, `--primary-foreground`, `--secondary`,
`--muted`, `--muted-foreground`, `--accent`, `--accent-foreground`,
`--destructive`, `--border`, `--input`, `--ring`, `--radius`,
`--font-sans`, `--font-mono` and `--shadow-sm`. No Go file contains a hex,
`rgb()` or `oklch()` literal.

## Verification

```bash
python3 scripts/gen-theme.py --check          # exit 0 = no drift
python3 scripts/gen-theme.py --check          # after a manual edit: exit 1
cd app && go test ./theme/... -v              # generator and CSS shape
python3 -m pytest tests/unit/test_gen_theme.py -v
grep -rnE '#[0-9a-fA-F]{3,6}|oklch\(|rgb\(' app/*.go   # no output
```

Against a running binary:

```bash
curl -s -o /dev/null -w '%{http_code} %{content_type}\n' \
  http://127.0.0.1:18111/theme.css      # 200 text/css; charset=utf-8
curl -s http://127.0.0.1:18111/login | grep -c 'href="/theme.css"'   # 1
cd ui && npm run build
grep -c -- '--primary' ui/dist/index.html                            # 12
```

## What Works

- The drift guard is real: appending one byte to `tokens.css` makes
  `--check` exit 1, and regenerating restores the identical hash.
- The generator is idempotent: two runs produce byte-identical output.
- Values round-trip: parsing the generated CSS back yields 58 light,
  52 dark and 52 media-query declarations matching the JSON.
- Every server page renders the stylesheet link, the header, the nav and
  the toggle.
- `GET /theme.css` serves 7882 bytes of CSS with a five-minute cache.
- The built bundle contains twelve `--primary` references, so the tokens
  survive inlining rather than being dropped by the bundler.
- Dark mode follows the operating system with no stored choice, and an
  explicit choice overrides it and survives a reload.

## What Fails

- **Local `go build` has no bundle.** `app/web/index.html` is a tracked
  placeholder, so `/` serves a "UI bundle not built" page and no theme
  until the Docker build copies the Vite output over it.
- **Fonts are not bundled.** The theme names Inter and JetBrains Mono; a
  host without them falls back to the declared generic family.
- **The attribute alone is not enough.** Writing `data-theme="dark"`
  without the `dark` class leaves a light-preference machine unchanged.
- **Shadow tokens are unwrapped.** Ten shadow values exceed 80 columns in
  `theme/tokens.json` because JSON strings cannot wrap without changing
  the value.

## Resolution

- Build through the image (`docker compose up -d --build`), or copy
  `ui/dist/index.html` over `app/web/index.html` in a scratch copy when
  testing locally. Never commit that artifact: it is 941 KB against a
  20 KB per-file cap.
- Accept the fallback, or add a webfont to the bundle and pay the size.
- Always set the attribute and the class together; `ui/src/theme.ts` and
  the layout script both do.
- The column audit measures `docs/**/*.md`, `README.md` and `AGENTS.md`
  only, so the JSON is outside its scope by design and its long strings
  are not a gate failure.

## Verdict

Works end to end: one token source drives every surface, the drift gate
fires, and both artifacts stay in step; the only real limitation is that
a bare `go build` ships the placeholder page rather than the built UI.
