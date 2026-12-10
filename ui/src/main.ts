// One renderer, two mounting modes:
//   * inside an MCP host  — the HTML is served as `ui://genui/card`
//     (text/html;profile=mcp-app); the MCP Apps `App` handshake delivers the
//     tool result and button actions go back out as `tools/call`.
//   * standalone at `/`   — no host parent, so the card is fetched from
//     `GET /api/genui/card` and actions POST to `/api/genui/action`.
import {html, render} from 'lit';
import {A2uiSurface} from '@a2ui/lit';
import {MessageProcessor} from '@a2ui/web_core';
import {registerUniversalElement} from '@a2ui/web_core/universal';
import {basicCatalog, setMarkdownRenderer} from '@a2ui/web_core/catalogs/basic/v1';
import {renderMarkdown} from '@a2ui/markdown-it';
import {App, PostMessageTransport} from '@modelcontextprotocol/ext-apps';

const A2UI_MIME = 'application/a2ui+json';
const SURFACE_ID = 'genui_card';
const HANDSHAKE_TIMEOUT_MS = 3000;

setMarkdownRenderer(renderMarkdown);

// Neither package registers its custom elements on import: the surface tag
// stays an inert unknown element (and renders nothing) until both happen.
if (!customElements.get('a2ui-surface')) {
  customElements.define('a2ui-surface', A2uiSurface);
}
for (const component of basicCatalog.components.values()) {
  registerUniversalElement(component as never);
}

const root = document.querySelector<HTMLElement>('#surface-root')!;
const statusEl = document.querySelector<HTMLElement>('#status')!;

const params = new URLSearchParams(location.search);
const token = params.get('token') ?? localStorage.getItem('genui_token') ?? '';
if (token) localStorage.setItem('genui_token', token);

const hosted = window.parent !== window;
let app: App | undefined;
let surface: {id: string} | undefined;

function setStatus(text: string) {
  statusEl.textContent = text;
}

function paint() {
  render(html`<a2ui-surface .surface=${surface}></a2ui-surface>`, root);
}

/** Pull A2UI messages out of a CallToolResult or our HTTP envelope. */
function messagesFrom(payload: any): any[] {
  if (!payload) return [];
  if (Array.isArray(payload)) return payload;
  if (Array.isArray(payload.messages)) return payload.messages;
  const out: any[] = [];
  for (const item of payload.content ?? []) {
    if (item?.type === 'resource' && item?.resource?.mimeType === A2UI_MIME) {
      out.push(...JSON.parse(item.resource.text));
    }
  }
  if (Array.isArray(payload.structuredContent?.a2ui)) {
    out.push(...payload.structuredContent.a2ui);
  }
  return out;
}

async function ingest(payload: any) {
  const messages = messagesFrom(payload);
  if (messages.length === 0) return;
  await processor.processMessages(messages);
  setStatus(`${messages.length} A2UI message(s) applied`);
}

const processor = new MessageProcessor(
  [basicCatalog],
  async (action) => {
    const call = {name: action.name, arguments: action.context ?? {}};
    if (app) {
      await ingest(await app.callServerTool(call));
      return;
    }
    const res = await fetch('/api/genui/action', {
      method: 'POST',
      headers: {
        'content-type': 'application/json',
        ...(token ? {authorization: `Bearer ${token}`} : {}),
      },
      body: JSON.stringify({name: action.name, context: action.context ?? {}}),
    });
    if (!res.ok) throw new Error(`action failed: HTTP ${res.status}`);
    await ingest(await res.json());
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
  if (created.id !== SURFACE_ID) return;
  surface = created;
  paint();
});

async function loadFromHttp() {
  const res = await fetch('/api/genui/card', {
    headers: token ? {authorization: `Bearer ${token}`} : {},
  });
  if (!res.ok) throw new Error(`card fetch failed: HTTP ${res.status}`);
  await ingest(await res.json());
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
      {},
      {autoResize: true},
    );
    app.ontoolresult = (result: any) => void ingest(result);
    try {
      await withTimeout(
        app.connect(new PostMessageTransport(window.parent, window.parent)),
        HANDSHAKE_TIMEOUT_MS,
      );
      setStatus('connected to MCP host');
      // A host that never delivers a tool result leaves the surface empty.
      setTimeout(() => {
        if (!surface) void loadFromHttp().catch(() => {});
      }, HANDSHAKE_TIMEOUT_MS);
      return;
    } catch (err) {
      console.warn('[genui] MCP handshake failed, falling back to HTTP:', err);
      app = undefined;
    }
  }
  try {
    await loadFromHttp();
  } catch (err: any) {
    setStatus(`cannot load card: ${err.message}`);
  }
}

// Small debug handle: the renderer owns the DOM, so a browser console needs a
// way in when a surface silently stays empty.
(window as any).__genui = {processor, ingest, getSurface: () => surface};

void start();
