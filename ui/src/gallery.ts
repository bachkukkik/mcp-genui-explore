// Card gallery: one card per registered app kind.
//
// The list comes from GET /api/genui/apps ({apps: [{slug, title, actions}]}),
// so a kind this build has never heard of still gets a card. Creating one is
// POST /api/genui/instances {kind}, then the page follows the instance — the
// same contract `main.ts` uses for its toolbar buttons. Server text never
// reaches the DOM as markup: it goes in with textContent, failures included.
// Styles live in the shell's stylesheet (shell.ts), which draws the section.

/** One row of GET /api/genui/apps. */
interface GalleryApp {
  kind: string;
  title: string;
  actions: string[];
}

function element<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className: string,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  node.className = className;
  return node;
}

/** An element of `className` holding `value` as text, never as markup. */
function text<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className: string,
  value: string,
): HTMLElementTagNameMap[K] {
  const node = element(tag, className);
  node.textContent = value;
  return node;
}

/** Text of an error body, or a fallback — never markup. */
function failureText(body: unknown, fallback: string): string {
  const record = body && typeof body === 'object'
    ? body as Record<string, unknown>
    : {};
  const error = typeof record.error === 'string' ? record.error.trim() : '';
  return error || fallback;
}

/** The rows the API returned, keeping only what the gallery can draw. */
function rowsFrom(payload: unknown): GalleryApp[] {
  const record = payload && typeof payload === 'object'
    ? payload as Record<string, unknown>
    : {};
  const apps = Array.isArray(record.apps) ? record.apps : [];
  const rows: GalleryApp[] = [];
  for (const entry of apps) {
    if (!entry || typeof entry !== 'object') continue;
    const app = entry as Record<string, unknown>;
    if (typeof app.slug !== 'string' || !app.slug) continue;
    const actions = Array.isArray(app.actions)
      ? app.actions.filter((a): a is string => typeof a === 'string')
      : [];
    const title = typeof app.title === 'string' ? app.title : '';
    rows.push({kind: app.slug, title: title || app.slug, actions});
  }
  return rows;
}

function describe(app: GalleryApp): string {
  return app.actions.includes('act')
    ? 'Interactive: open it and act on the card.'
    : 'Read-only: open it to see the card.';
}

/** GET /api/genui/apps, then one card per kind. */
export function mountGallery(host: HTMLElement): void {
  host.replaceChildren();
  const head = element('div', 'genui-gallery-head');
  head.append(
    text('h2', 'genui-gallery-title', 'Card gallery'),
    text('p', 'genui-gallery-hint', 'Every card kind this account can open.'),
  );
  const pending = text('p', 'genui-pending', 'Loading cards…');
  const cards = element('div', 'genui-cards');
  host.append(head, pending);

  const fail = (message: string): void => {
    pending.remove();
    cards.replaceChildren();
    host.querySelector('.genui-card-error')?.remove();
    const error = text('p', 'genui-card-error', message);
    error.setAttribute('role', 'alert');
    host.append(error);
  };

  const create = async (kind: string, button: HTMLButtonElement) => {
    button.disabled = true;
    button.textContent = 'Creating…';
    try {
      const res = await fetch('/api/genui/instances', {
        method: 'POST',
        credentials: 'same-origin',
        headers: {'content-type': 'application/json'},
        body: JSON.stringify({kind}),
      });
      if (res.status === 401) {
        fail('Sign-in required: reload the page and sign in.');
        return;
      }
      const payload = res.ok ? await res.json().catch(() => undefined) : undefined;
      if (!res.ok) {
        fail(failureText(payload, `cannot create card: HTTP ${res.status}`));
        return;
      }
      const body = payload && typeof payload === 'object'
        ? payload as Record<string, unknown>
        : {};
      const id = typeof body.instance === 'string' ? body.instance : '';
      if (!id) {
        fail('cannot create card: the server returned no instance');
        return;
      }
      window.location.assign(`/?instance=${encodeURIComponent(id)}`);
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      fail(`cannot create card: ${message}`);
    } finally {
      button.disabled = false;
      button.textContent = 'Open card';
    }
  };

  void (async () => {
    try {
      const res = await fetch('/api/genui/apps', {
        credentials: 'same-origin',
        headers: {accept: 'application/json'},
      });
      const payload = await res.json().catch(() => undefined);
      if (res.status === 401) {
        fail('Sign-in required: reload the page and sign in.');
        return;
      }
      if (!res.ok) {
        fail(failureText(payload, `cannot list cards: HTTP ${res.status}`));
        return;
      }
      const rows = rowsFrom(payload);
      pending.remove();
      if (rows.length === 0) {
        fail('No card kinds are visible to this account.');
        return;
      }
      for (const app of rows) {
        const open = text('button', 'genui-card-open', 'Open card');
        open.type = 'button';
        open.setAttribute('aria-label', `Create a ${app.kind} card`);
        open.addEventListener('click', () => void create(app.kind, open));
        const card = element('article', 'genui-card');
        card.append(
          text('h3', 'genui-card-name', app.title),
          text('span', 'genui-card-kind', app.kind),
          text('p', 'genui-card-copy', describe(app)),
          open,
        );
        cards.append(card);
      }
      host.append(cards);
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      fail(`cannot list cards: ${message}`);
    }
  })();
}