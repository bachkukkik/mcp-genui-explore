// One renderer, two mounting modes:
//   * inside an MCP host  — the HTML is served as `ui://genui/card` and
//     (text/html;profile=mcp-app); the MCP Apps `App` handshake delivers the
//     tool result and button actions go back out as `tools/call`.
//   * standalone at `/`   — no host parent, so the card is an INSTANCE read
//     from `GET /api/genui/instances/{id}`, actions POST to .../action, and
//     `GET .../events` pushes a change made in another tab.
import {html, render} from 'lit';
import {A2uiSurface} from '@a2ui/lit';
import {MessageProcessor} from '@a2ui/web_core';
import {registerUniversalElement} from '@a2ui/web_core/universal';
import {basicCatalog, setMarkdownRenderer} from '@a2ui/web_core/catalogs/basic/v1';
import {renderMarkdown} from '@a2ui/markdown-it';
import {App, PostMessageTransport} from '@modelcontextprotocol/ext-apps';
import {renderShell} from './shell';
import {mountGallery} from './gallery';

const A2UI_MIME = 'application/a2ui+json';
// Both card kinds have their own surface id; the same bundle draws either.
const SURFACE_IDS = new Set(['genui_card', 'genui_mindlink']);
const HANDSHAKE_TIMEOUT_MS = 3000;
// Standalone only: the instance this page is attached to, remembered across a
// reload. Session storage is a try/catch surface because a host sandbox can be
// opaque-origin.
const INSTANCE_KEY = 'genui.instance';
const KIND_KEY = 'genui.kind';
const MIND_LINK_HINT = 'open this page in another tab with the same ?instance= '
  + 'to link them; in chat ask for show_genui_card or show_mindlink_card with '
  + 'that instance; in Slack use /genui show <instance>.';

setMarkdownRenderer(renderMarkdown);

// Neither package registers its custom elements on import: the surface tag
// stays an inert unknown element (and renders nothing) until both happen.
if (!customElements.get('a2ui-surface')) {
  customElements.define('a2ui-surface', A2uiSurface);
}
for (const component of basicCatalog.components.values()) {
  registerUniversalElement(component as never);
}

// The frame goes up before anything queries a mount point: renderShell adopts
// the static nodes from index.html into its content slot and hands that slot
// back, so each selector below still resolves to the same node, already in the
// page. The hosted/standalone split is decided first because the shell leaves
// out the nav (and the gallery) inside an opaque-origin host frame.
const hosted = window.parent !== window;
const appRoot = document.querySelector<HTMLElement>('#app-root')!;
const shellContent = renderShell(appRoot, {hosted});

const root = shellContent.querySelector<HTMLElement>('#surface-root')!;
const statusEl = shellContent.querySelector<HTMLElement>('#status')!;
const toolbarEl = shellContent.querySelector<HTMLElement>('#standalone-toolbar')!;
const metaEl = shellContent.querySelector<HTMLElement>('#instance-meta')!;

let app: App | undefined;
let surface: {id: string} | undefined;
let instance = '';
let stream: EventSource | undefined;

function setStatus(text: string) {
  statusEl.classList.remove('status-error');
  statusEl.textContent = text;
}

// Action denials render here: the host's tool error / HTTP error body is shown
// as plain text, never markup, and no A2UI payload from that result is applied.
function setStatusError(text: string) {
  statusEl.classList.add('status-error');
  statusEl.textContent = text;
}

function clearStatusError() {
  if (statusEl.classList.contains('status-error')) setStatus('');
}

function remember(key: string, value: string) {
  try {
    sessionStorage.setItem(key, value);
  } catch {
    // Opaque-origin sandbox: the URL query is the only memory this page has.
  }
}

function recall(key: string): string {
  try {
    return sessionStorage.getItem(key) ?? '';
  } catch {
    return '';
  }
}

function forget(key: string) {
  try {
    sessionStorage.removeItem(key);
  } catch {
    // Nothing to forget when storage is unavailable.
  }
}

/** First text item of a CallToolResult, or a JSON error body, as one line. */
function errorText(payload: any, fallback: string): string {
  for (const item of payload?.content ?? []) {
    if (item?.type === 'text' && typeof item.text === 'string' && item.text.trim()) {
      return item.text.trim();
    }
  }
  if (typeof payload?.error === 'string' && payload.error.trim()) {
    let text = payload.error.trim();
    if (typeof payload.app === 'string' && typeof payload.action === 'string') {
      text += `: ${payload.app}.${payload.action}`;
    }
    if (typeof payload.required_role === 'string' && payload.required_role) {
      text += ` needs role ${payload.required_role}`;
    }
    return text;
  }
  return fallback;
}

// No token in this mode: the browser holds the PocketBase session in an
// HttpOnly cookie, so a same-origin fetch carries it. A 401 means the cookie
// is absent or expired, and the only useful control is /login.
function showLogin(message: string) {
  setStatus(`${message} `);
  const link = document.createElement('a');
  link.href = '/login?next=/';
  link.textContent = 'Sign in';
  statusEl.append(link);
}

function paint() {
  render(html`<a2ui-surface .surface=${surface}></a2ui-surface>`, root);
}

// claude.ai flattens an EmbeddedResource into a text item: the payload arrives
// as "[Resource from <server> at <uri>] <json>" with the resource item removed.
const RESOURCE_PREFIX = /^\[Resource from .*? at a2ui:\/\/[^\]\s]*\]\s*/;

function parseJsonArray(text: unknown): any[] {
  if (typeof text !== 'string') return [];
  try {
    const parsed = JSON.parse(text);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

function looksLikeA2UI(messages: any[]): boolean {
  return (
    messages.length > 0 &&
    messages.every((message) => message && typeof message === 'object' && 'version' in message)
  );
}

/** Pull A2UI messages out of a CallToolResult or our HTTP envelope. */
function messagesFrom(payload: any): any[] {
  if (!payload) return [];
  if (Array.isArray(payload)) return payload;
  if (Array.isArray(payload.a2ui)) return payload.a2ui;
  if (Array.isArray(payload.messages)) return payload.messages;
  // structuredContent is the only shape claude.ai forwards unflattened.
  if (Array.isArray(payload.structuredContent?.a2ui)) {
    return payload.structuredContent.a2ui;
  }
  // An intact resource item: Open WebUI forwards it as-is.
  for (const item of payload.content ?? []) {
    if (item?.type === 'resource' && item?.resource?.mimeType === A2UI_MIME) {
      const messages = parseJsonArray(item.resource.text);
      if (messages.length > 0) return messages;
    }
  }
  // The flattened text item: strip the host's prefix, then parse.
  for (const item of payload.content ?? []) {
    if (item?.type !== 'text' || typeof item.text !== 'string') continue;
    const messages = parseJsonArray(item.text.replace(RESOURCE_PREFIX, ''));
    if (looksLikeA2UI(messages)) return messages;
  }
  return [];
}

async function applyMessages(messages: any[]) {
  if (messages.length === 0) return;
  await processor.processMessages(messages);
  setStatus(`${messages.length} A2UI message(s) applied`);
}

async function ingest(payload: any) {
  await applyMessages(messagesFrom(payload));
}

/** The instance an action belongs to: the one its context names, else ours. */
function actionInstance(context: any): string {
  return typeof context?.instance === 'string' && context.instance ? context.instance : instance;
}

const processor = new MessageProcessor(
  [basicCatalog],
  async (action) => {
    const context = action.context ?? {};
    const target = actionInstance(context);
    try {
      if (app) {
        const result = await app.callServerTool({name: action.name, arguments: context});
        if (result?.isError) {
          setStatusError(errorText(result, 'action failed'));
          return;
        }
        clearStatusError();
        await ingest(result);
        return;
      }
      if (!target) {
        setStatusError('this card is not attached to an instance');
        return;
      }
      const res = await fetch(`/api/genui/instances/${encodeURIComponent(target)}/action`, {
        method: 'POST',
        credentials: 'same-origin',
        headers: {'content-type': 'application/json'},
        body: JSON.stringify(context),
      });
      if (res.status === 401) {
        showLogin('Sign-in required.');
        return;
      }
      if (!res.ok) {
        let body: any;
        try {
          body = await res.json();
        } catch {
          body = undefined;
        }
        setStatusError(errorText(body, `action failed: HTTP ${res.status}`));
        return;
      }
      clearStatusError();
      await ingest(await res.json());
    } catch (err: any) {
      setStatusError(`action failed: ${err?.message ?? String(err)}`);
    }
  },
  {
    version: '1.0',
    errorHandler: (e: any) => {
      console.error('[a2ui]', e);
      setStatus(`renderer error: ${e?.message ?? JSON.stringify(e)}`);
    },
  },
);

processor.onSurfaceCreated((created: {id: string}) => {
  if (!SURFACE_IDS.has(created.id)) return;
  surface = created;
  paint();
});

/** Show which card this page is attached to, and how to link another tab. */
function showInstanceLine() {
  if (hosted) return;
  metaEl.textContent = '';
  if (!instance) {
    metaEl.hidden = true;
    return;
  }
  const id = document.createElement('code');
  id.textContent = instance;
  const hint = document.createElement('span');
  hint.textContent = MIND_LINK_HINT;
  metaEl.append('Instance ', id, ' — ', hint);
  metaEl.hidden = false;
}

/** Adopt an instance id and kind: URL query, memory and storage agree. */
function adoptInstance(id: string, kind: string) {
  instance = id;
  remember(INSTANCE_KEY, id);
  remember(KIND_KEY, kind);
  const url = new URL(window.location.href);
  url.searchParams.set('instance', id);
  url.searchParams.set('kind', kind);
  window.history.replaceState(null, '', url);
  showInstanceLine();
}

async function readJson(res: Response): Promise<any> {
  try {
    return await res.json();
  } catch {
    return undefined;
  }
}

/** Create a card of `kind` and switch this page to it. */
async function createInstance(kind: string) {
  const res = await fetch('/api/genui/instances', {
    method: 'POST',
    credentials: 'same-origin',
    headers: {'content-type': 'application/json'},
    body: JSON.stringify({kind}),
  });
  if (res.status === 401) {
    showLogin('Sign-in required.');
    return;
  }
  if (!res.ok) {
    const body = await readJson(res);
    setStatusError(errorText(body, `cannot create card: HTTP ${res.status}`));
    return;
  }
  const payload = await readJson(res);
  const id = typeof payload?.instance === 'string' ? payload.instance : '';
  if (!id) {
    setStatusError('cannot create card: the server returned no instance');
    return;
  }
  clearStatusError();
  adoptInstance(id, typeof payload?.kind === 'string' ? payload.kind : kind);
  await applyMessages(messagesFrom(payload));
  openStream();
}

/** Read the card this page is attached to, or start a new one. */
async function loadInstance() {
  const res = await fetch(`/api/genui/instances/${encodeURIComponent(instance)}`, {
    credentials: 'same-origin',
  });
  if (res.status === 401) {
    showLogin('Sign-in required.');
    return;
  }
  if (res.status === 404) {
    // A stale id from another deployment: start clean rather than render
    // nothing.
    forget(INSTANCE_KEY);
    forget(KIND_KEY);
    instance = '';
    showInstanceLine();
    await createInstance('counter');
    return;
  }
  if (!res.ok) throw new Error(`card fetch failed: HTTP ${res.status}`);
  const payload = await readJson(res);
  if (typeof payload?.kind === 'string') remember(KIND_KEY, payload.kind);
  showInstanceLine();
  await applyMessages(messagesFrom(payload));
  openStream();
}

/** Follow this instance's server-pushed changes (another tab, another click). */
function openStream() {
  if (hosted || !instance) return;
  stream?.close();
  const url = `/api/genui/instances/${encodeURIComponent(instance)}/events`;
  const source = new EventSource(url);
  source.addEventListener('a2ui', (event) => {
    const messages = parseJsonArray((event as MessageEvent).data);
    if (messages.length > 0) void applyMessages(messages);
  });
  stream = source;
}

function addToolbarButton(label: string, kind: string) {
  const button = document.createElement('button');
  button.type = 'button';
  button.textContent = label;
  button.addEventListener('click', () => void createInstance(kind));
  toolbarEl.append(button);
}

function startStandalone() {
  const params = new URLSearchParams(window.location.search);
  const fromUrl = (params.get('instance') ?? '').trim();
  const kindFromUrl = (params.get('kind') ?? '').trim();
  // The gallery is a picker over kinds the server reports; it paints its own
  // pending state and fills in asynchronously, so the card never waits on it.
  const gallery = shellContent.querySelector<HTMLElement>('#gallery');
  if (gallery) mountGallery(gallery);
  if (fromUrl) {
    instance = fromUrl;
    adoptInstance(fromUrl, kindFromUrl || recall(KIND_KEY) || 'counter');
  } else if (kindFromUrl) {
    instance = '';
  } else {
    instance = recall(INSTANCE_KEY);
    if (instance) adoptInstance(instance, recall(KIND_KEY) || 'counter');
  }
  toolbarEl.hidden = false;
  addToolbarButton('New counter card', 'counter');
  addToolbarButton('New mind-link card', 'mindlink');
  showInstanceLine();
  if (instance) {
    void loadInstance().catch((err: any) => setStatus(`cannot load card: ${err.message}`));
    return;
  }
  void createInstance(kindFromUrl || 'counter');
}

function withTimeout<T>(promise: Promise<T>, ms: number): Promise<T> {
  return Promise.race([
    promise,
    new Promise<T>((_, reject) =>
      setTimeout(() => reject(new Error(`timeout after ${ms}ms`)), ms),
    ),
  ]);
}

async function start() {
  if (hosted) {
    app = new App(
      {name: 'genui-explorer-app', version: '0.1.0'},
      // Actions leave the frame as tools/call; without the declared tools
      // capability the client library refuses to send them.
      {tools: {}},
      {autoResize: true},
    );
    app.ontoolresult = (result: any) => void ingest(result);
    try {
      await withTimeout(
        app.connect(new PostMessageTransport(window.parent, window.parent)),
        HANDSHAKE_TIMEOUT_MS,
      );
      setStatus('connected to MCP host');
      // Hosted frames are opaque-origin srcdoc documents: a relative URL has
      // no base to resolve against, so HTTP and EventSource are
      // standalone-only and the host owns data delivery.
      return;
    } catch (err) {
      console.warn('[genui] MCP handshake failed:', err);
      app = undefined;
      setStatus('MCP host handshake failed');
      return;
    }
  }
  try {
    startStandalone();
  } catch (err: any) {
    setStatus(`cannot load card: ${err.message}`);
  }
}

// Small debug handle: the renderer owns the DOM, so a browser console needs a
// way in when a surface silently stays empty.
(window as any).__genui = {processor, ingest, getSurface: () => surface, getInstance: () => instance};

void start();
