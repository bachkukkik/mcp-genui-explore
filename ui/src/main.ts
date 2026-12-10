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

const hosted = window.parent !== window;
let app: App | undefined;
let surface: {id: string} | undefined;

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
    try {
      if (app) {
        const result = await app.callServerTool(call);
        if (result?.isError) {
          setStatusError(errorText(result, 'action failed'));
          return;
        }
        clearStatusError();
        await ingest(result);
        return;
      }
      const res = await fetch('/api/genui/action', {
        method: 'POST',
        credentials: 'same-origin',
        headers: {'content-type': 'application/json'},
        body: JSON.stringify({name: action.name, context: action.context ?? {}}),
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
      const payload = await res.json();
      if (payload?.isError) {
        setStatusError(errorText(payload, 'action failed'));
        return;
      }
      clearStatusError();
      await ingest(payload);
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
  if (created.id !== SURFACE_ID) return;
  surface = created;
  paint();
});

async function loadFromHttp() {
  const res = await fetch('/api/genui/card', {credentials: 'same-origin'});
  if (res.status === 401) {
    showLogin('Sign-in required.');
    return;
  }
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
      // no base to resolve against, so `loadFromHttp` is standalone-only and
      // the host owns data delivery once the handshake succeeds.
      return;
    } catch (err) {
      console.warn('[genui] MCP handshake failed:', err);
      app = undefined;
      setStatus('MCP host handshake failed');
      return;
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
